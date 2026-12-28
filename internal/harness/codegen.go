package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
	"github.com/devex/harness/internal/proc"
	"github.com/devex/harness/internal/qe"
)

// --- Explorer: Generate code from the spec and the map ---
//
// What Architect wrote (docs/), the blueprint and Map's diagrams (floorplan/)
// and the proposed tests become one prompt: tests first, then the code that
// passes them. Any model returns the files and the hub writes them into one
// folder of the project, never over a file that is there unless asked; or
// the same prompt goes to Claude Code, which writes and runs them itself.
//
//	GET  /api/code/sources    what the prompt will use, and the prompt
//	POST /api/code/generate   {dir, language, overwrite, provider, model}; {dir, fix} to repair
//	POST /api/code/test       {dir}: run the folder's tests (go test, npm test or pytest)

const (
	codeMaxFiles = 40
	codeMaxFile  = 200 << 10
	codeMaxTotal = 1 << 20
)

var codeDirRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]{0,99}$`)

type codeSources struct {
	Docs     []string `json:"docs"`
	Plan     bool     `json:"plan"`
	Diagrams []string `json:"diagrams"`
	Tests    int      `json:"tests"`
}

func (rt *Runtime) codeSources() (codeSources, string) {
	var s codeSources
	var ctx strings.Builder
	for _, f := range rt.listDocs() {
		s.Docs = append(s.Docs, f.Name)
	}
	if d := rt.docsContext(); d != "" {
		ctx.WriteString(clip(d, 40<<10) + "\n\n")
	}
	if plan := readCapped(filepath.Join(rt.floorplanDir(), "plan.json"), 16<<10); plan != "" {
		s.Plan = true
		ctx.WriteString("## The blueprint (floorplan/plan.json): build these components, with these names\n```json\n" + plan + "\n```\n\n")
	}
	// Map's seecode diagrams, when it has drawn them
	for _, k := range [][2]string{{"flow", "process flow"}, {"sequence", "sequence diagram"}} {
		if spec := readCapped(filepath.Join(rt.floorplanDir(), "diagrams", k[0]+".json"), 16<<10); spec != "" {
			s.Diagrams = append(s.Diagrams, k[0])
			ctx.WriteString("## The " + k[1] + " (floorplan/diagrams/" + k[0] + ".json): the code must follow it\n```json\n" + spec + "\n```\n\n")
		}
	}
	if props, err := qe.LoadProposals(rt.root); err == nil && len(props) > 0 {
		s.Tests = len(props)
		ctx.WriteString("## Tests already proposed (write these first)\n")
		for _, p := range props {
			fmt.Fprintf(&ctx, "- %s (%s): %s — protects %s\n", p.ID, p.Kind, p.What, p.Covers)
		}
		ctx.WriteString("\n")
	}
	return s, ctx.String()
}

// codePrompt asks for tests first, then the code, as files under dir.
func codePrompt(context, dir, language string, forAgent bool) string {
	var b strings.Builder
	b.WriteString("Write the code for this project from its specification, blueprint and diagrams below. Work test first: the tests come first and say what each component must do; then write the smallest code that makes them pass.\n\n")
	if language != "" {
		b.WriteString("Language: " + language + ".\n")
	} else {
		b.WriteString("Language: the one the specification names; if it names none, Go.\n")
	}
	fmt.Fprintf(&b, "Put every file under %s/ (paths relative to the project root). Keep to the components and names of the blueprint, follow the process flow and the sequence of calls, and add a README.md in %s/ that says how to run the tests.\n\n", dir, dir)
	b.WriteString(context)
	if forAgent {
		fmt.Fprintf(&b, "Write the files, run the tests, and fix the code until they pass. Do not change files outside %s/.", dir)
	} else {
		b.WriteString(`Reply with ONLY a JSON object, no fences: {"files":[{"path":"` + dir + `/...","content":"..."}],"test":"the command that runs the tests"}. ` +
			fmt.Sprintf("At most %d files. Escape newlines as \\n. Write the object once and stop.", codeMaxFiles))
	}
	return b.String()
}

func (rt *Runtime) handleCodeSources(w http.ResponseWriter, r *http.Request) {
	s, ctx := rt.codeSources()
	dir := r.URL.Query().Get("dir")
	if !codeDirRE.MatchString(dir) {
		dir = "src"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"sources": s, "prompt": codePrompt(ctx, dir, r.URL.Query().Get("language"), true), "root": homeRel(rt.workDir())})
}

// codePath checks one path a model wants to write: inside dir, nothing hidden.
func codePath(root, dir, p string) (string, error) {
	p = filepath.ToSlash(strings.TrimSpace(p))
	if p == "" || strings.HasPrefix(p, "/") || filepath.IsAbs(p) || strings.Contains(p, "\\") {
		return "", errors.New("not a relative path")
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean != strings.TrimSuffix(p, "/") || !strings.HasPrefix(clean, dir+"/") {
		return "", errors.New("outside " + dir + "/")
	}
	for _, seg := range strings.Split(clean, "/") {
		if strings.HasPrefix(seg, ".") || seg == "node_modules" {
			return "", errors.New("a hidden or tool folder")
		}
	}
	return filepath.Join(root, filepath.FromSlash(clean)), nil
}

func (rt *Runtime) handleCodeGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Dir, Language, Level, Provider, Model string
		Overwrite                             bool
		Fix                                   string // test output: change the files so they pass
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	asked := filepath.ToSlash(strings.TrimSpace(req.Dir))
	req.Dir = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(asked)), "/")
	if strings.HasPrefix(asked, "/") || filepath.IsAbs(asked) || !codeDirRE.MatchString(req.Dir) || strings.Contains(req.Dir, "..") || strings.HasPrefix(req.Dir, ".") {
		http.Error(w, "the folder must be a plain relative path inside the project, like src or app/server", http.StatusBadRequest)
		return
	}
	src, ctx := rt.codeSources()
	if len(src.Docs) == 0 && !src.Plan {
		http.Error(w, "there is nothing to build from yet: write the spec in Architect, or a blueprint in Map, first", http.StatusBadRequest)
		return
	}
	if rt.effectiveLLM(req.Provider, req.Model).APIKey == "" {
		http.Error(w, "no API key configured", http.StatusBadRequest)
		return
	}
	prompt := codePrompt(ctx, req.Dir, req.Language, false)
	if req.Fix != "" {
		prompt = fixPrompt(rt.workDir(), req.Dir, req.Fix)
		req.Overwrite = true // a fix changes the files it wrote
	}
	reply, err := rt.chat(r.Context(), "code-generate", req.Provider, req.Model,
		compiler.Request{Mode: "build", Level: req.Level}, []llm.Message{{Role: "user", Content: prompt}})
	if err != nil {
		http.Error(w, "generate failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	var out struct {
		Files []struct{ Path, Content string }
		Test  string
	}
	raw, err := extractJSON(reply)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	if err != nil || len(out.Files) == 0 {
		http.Error(w, fmt.Sprintf("the model's reply (%d characters) has no complete {\"files\": [...]} object, so nothing was written; it may have run out of tokens: try again, or pick another model", len(reply)), http.StatusBadGateway)
		return
	}
	root := rt.workDir()
	written, skipped, refused := []string{}, []string{}, []string{}
	total := 0
	for i, f := range out.Files {
		if i == codeMaxFiles {
			refused = append(refused, fmt.Sprintf("%d more files (over %d)", len(out.Files)-i, codeMaxFiles))
			break
		}
		dst, err := codePath(root, req.Dir, f.Path)
		if err == nil && len(f.Content) > codeMaxFile {
			err = errors.New("over 200 KB")
		}
		if err == nil && total+len(f.Content) > codeMaxTotal {
			err = errors.New("over 1 MB in all")
		}
		if err != nil {
			refused = append(refused, f.Path+" ("+err.Error()+")")
			continue
		}
		rel := filepath.ToSlash(filepath.Clean(f.Path))
		if _, err := os.Stat(dst); err == nil && !req.Overwrite {
			skipped = append(skipped, rel)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
			err = os.WriteFile(dst, []byte(f.Content), 0o644)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		total += len(f.Content)
		written = append(written, rel)
	}
	rt.log.Append(events.Event{Ev: "code-generated", Tool: "explorer", Data: map[string]any{"dir": req.Dir, "written": len(written), "skipped": len(skipped), "refused": len(refused)}})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"written": written, "skipped": skipped, "refused": refused, "test": out.Test, "sources": src})
}

// fixPrompt sends the folder's files and the failing test output back.
func fixPrompt(root, dir, output string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The tests of the code in %s/ fail. Here is their output:\n```\n%s\n```\n\nThe files now:\n", dir, clip(output, 12<<10))
	left := 160 << 10
	_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, d os.DirEntry, err error) error {
		if err != nil || left <= 0 {
			return nil
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil || len(raw) > codeMaxFile || bytes.IndexByte(raw, 0) >= 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(&b, "\n--- %s\n%s\n", filepath.ToSlash(rel), clip(string(raw), left))
		left -= len(raw)
		return nil
	})
	fmt.Fprintf(&b, "\nFix the code (or a test that is itself wrong) so the tests pass. Reply with ONLY a JSON object, no fences: "+
		`{"files":[{"path":"%s/...","content":"..."}]}`+" holding only the files you change, each whole. Escape newlines as \\n.", dir)
	return b.String()
}

// codeTest runs the folder's tests with the command its files call for.
func codeTestCommand(dir string) ([]string, error) {
	has := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	switch {
	case has("go.mod"):
		return []string{"go", "test", "./..."}, nil
	case has("package.json"):
		return []string{"npm", "test", "--silent"}, nil
	case has("pyproject.toml") || has("requirements.txt") || has("setup.py"):
		return []string{proc.Python(), "-m", "pytest", "-q"}, nil
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.py")); len(m) > 0 {
		return []string{proc.Python(), "-m", "pytest", "-q"}, nil
	}
	return nil, errors.New("no go.mod, package.json or Python files here, so there is no test command to run")
}

func (rt *Runtime) handleCodeTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct{ Dir string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	asked := filepath.ToSlash(strings.TrimSpace(req.Dir))
	dir := strings.TrimSuffix(filepath.ToSlash(filepath.Clean(asked)), "/")
	if strings.HasPrefix(asked, "/") || filepath.IsAbs(asked) || !codeDirRE.MatchString(dir) || strings.Contains(dir, "..") || strings.HasPrefix(dir, ".") {
		http.Error(w, "the folder must be a plain relative path inside the project", http.StatusBadRequest)
		return
	}
	abs := filepath.Join(rt.workDir(), filepath.FromSlash(dir))
	argv, err := codeTestCommand(abs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = abs
	proc.Group(cmd)
	cmd.Cancel = func() error { return proc.Kill(cmd.Process.Pid) }
	cmd.WaitDelay = 2 * time.Second
	out := &capWriter{n: runMaxOutput}
	cmd.Stdout, cmd.Stderr = out, out
	start := time.Now()
	err = cmd.Run()
	res := runResult{Output: string(out.buf), Truncated: out.truncated, DurationMS: time.Since(start).Milliseconds(), TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr) || res.TimedOut:
		res.ExitCode = cmd.ProcessState.ExitCode()
	default:
		http.Error(w, "could not run "+argv[0]+": "+err.Error(), http.StatusBadRequest)
		return
	}
	rt.log.Append(events.Event{Ev: "code-tested", Tool: "explorer", Data: map[string]any{"dir": dir, "exit": res.ExitCode, "ms": res.DurationMS}})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"command": strings.Join(argv, " "), "output": res.Output, "exit_code": res.ExitCode, "timed_out": res.TimedOut, "truncated": res.Truncated})
}
