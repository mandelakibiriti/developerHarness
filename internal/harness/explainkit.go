package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Components mode: a model that cannot run skills still gets the skills'
// figures. It writes the page in OpenUI Lang from a fixed set of components;
// explainkit/compile.mjs parses it and draws every Diagram with the installed
// seecode skill, and its problems go back to the model for a few rounds.
//
//go:embed explainkit/compile.mjs explainkit/library.schema.json explainkit/prompt.txt explainkit/vendor/openui-parser.mjs
var explainKit embed.FS

// seecodeTypes are the seecode types the prompt teaches, read from the
// installed skill so the prompt matches the renderer that will draw them.
var seecodeTypes = []string{"loop", "flowchart", "process", "line", "bar", "tree", "sequence"}

// findSeecode returns the seecode skill folder the domain's agents would use:
// the domain's own install first, then the user's.
func findSeecode(domainDir string) string {
	cands := []string{os.Getenv("HARNESS_SEECODE")}
	if domainDir != "" {
		cands = append(cands, filepath.Join(domainDir, ".claude", "skills", "seecode"), filepath.Join(domainDir, ".agents", "skills", "seecode"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		cands = append(cands, filepath.Join(home, ".claude", "skills", "seecode"), filepath.Join(home, ".agents", "skills", "seecode"))
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, "scripts", "lib", "render.mjs")); err == nil {
			if r, err := filepath.EvalSymlinks(c); err == nil {
				return r
			}
			return c
		}
	}
	return ""
}

// kitDir writes the embedded kit to a cache folder named by its content, so
// node can load it, and reuses it on later runs.
func kitDir() (string, error) {
	h := sha256.New()
	var files []string
	_ = walkEmbed(explainKit, "explainkit", func(p string, b []byte) { files = append(files, p); h.Write([]byte(p)); h.Write(b) })
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "devex-harness", "explainkit-"+hex.EncodeToString(h.Sum(nil))[:12])
	if _, err := os.Stat(filepath.Join(dir, "compile.mjs")); err == nil {
		return dir, nil
	}
	tmp := dir + ".tmp" + fmt.Sprint(time.Now().UnixNano())
	for _, p := range files {
		b, _ := explainKit.ReadFile(p)
		out := filepath.Join(tmp, filepath.FromSlash(strings.TrimPrefix(p, "explainkit/")))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.RemoveAll(tmp)
		if _, serr := os.Stat(filepath.Join(dir, "compile.mjs")); serr != nil { // not another run's copy
			return "", err
		}
	}
	return dir, nil
}

func walkEmbed(fsys embed.FS, dir string, fn func(string, []byte)) error {
	ents, err := fsys.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		p := dir + "/" + e.Name()
		if e.IsDir() {
			if err := walkEmbed(fsys, p, fn); err != nil {
				return err
			}
			continue
		}
		b, _ := fsys.ReadFile(p)
		fn(p, b)
	}
	return nil
}

type kitSource struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Publisher string `json:"publisher"`
	Date      string `json:"date"`
}

type kitProblem struct {
	Statement string `json:"statement"`
	Code      string `json:"code"`
	Msg       string `json:"msg"`
	Fix       string `json:"fix"`
	Fatal     bool   `json:"fatal,omitempty"`
}

type kitRubric struct {
	OK          bool     `json:"ok"`
	Missing     []string `json:"missing"`
	Sections    int      `json:"sections"`
	Diagrams    int      `json:"diagrams"`
	Interactive int      `json:"interactive"`
	Quiz        int      `json:"quiz"`
	Sources     int      `json:"sources"`
}

type kitResult struct {
	Page     string       `json:"page"`
	Problems []kitProblem `json:"problems"`
	Rubric   kitRubric    `json:"rubric"`
}

// kitSources numbers sources.json as s1, s2 ... so the model can cite them
// by id and never writes a URL itself.
func kitSources(raw string) []kitSource {
	var in []kitSource
	_ = json.Unmarshal([]byte(raw), &in)
	for i := range in {
		in[i].ID = fmt.Sprintf("s%d", i+1)
	}
	return in
}

// componentsPrompt is the OpenUI Lang prompt, the seecode types from the
// installed skill, and the topic's notes and sources.
func componentsPrompt(seecode, domain, topic, level string, notes string, sources []kitSource) string {
	base, _ := explainKit.ReadFile("explainkit/prompt.txt")
	var b strings.Builder
	b.Write(base)
	b.WriteString("\n## seecode Diagram specs\n\nThe spec object of a Diagram is a seecode spec. Its shared fields:\n\n")
	b.WriteString(readCapped(filepath.Join(seecode, "references", "spec.md"), 6<<10))
	for _, t := range seecodeTypes {
		if s := readCapped(filepath.Join(seecode, "references", "types", t+".md"), 4<<10); s != "" {
			b.WriteString("\n\n" + s)
		}
	}
	fmt.Fprintf(&b, "\n\n## Your task\n\nWrite the explainer for the topic %q in the domain %q, for a %s learner. Reply with only OpenUI Lang, starting with root = Page(...).\n\n## SOURCES (cite by id)\n\n", topic, domain, level)
	for _, s := range sources {
		fmt.Fprintf(&b, "- %s: %s (%s, %s)\n", s.ID, s.Title, s.Publisher, s.Date)
	}
	b.WriteString("\n## NOTES\n\n" + notes)
	return b.String()
}

// repairPrompt turns the compiler's problems into a request for patches: in
// OpenUI Lang the last definition of a name wins, so the fix is appended.
func repairPrompt(r kitResult) string {
	var b strings.Builder
	b.WriteString("The page did not compile cleanly. Fix only what is listed below.\n\n")
	for _, p := range r.Problems {
		at := p.Statement
		if at == "" {
			at = "(page)"
		}
		fmt.Fprintf(&b, "- %s [%s]: %s", at, p.Code, p.Msg)
		if p.Fix != "" {
			b.WriteString(". Fix: " + p.Fix)
		}
		b.WriteString("\n")
	}
	for _, m := range r.Rubric.Missing {
		b.WriteString("- the page needs " + m + "\n")
	}
	b.WriteString("\nReply with only the corrected or new statements, as complete lines (`name = ...`), keeping the names of the statements you fix. If you add a statement, also restate the statement that references it. Do not repeat statements that are fine.")
	return b.String()
}

var errNoNode = errors.New("components mode needs Node.js 20 or newer on PATH")

// compileExplainer runs compile.mjs on the model's OpenUI Lang.
func compileExplainer(ctx context.Context, source, seecode string, meta map[string]string, sources []kitSource) (kitResult, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return kitResult{}, errNoNode
	}
	dir, err := kitDir()
	if err != nil {
		return kitResult{}, err
	}
	in, _ := json.Marshal(map[string]any{"source": source, "seecode": seecode, "meta": meta, "sources": sources})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, filepath.Join(dir, "compile.mjs"))
	cmd.Stdin = bytes.NewReader(in)
	cmd.Env = append(os.Environ(), "OPENUI_TELEMETRY_DISABLED=1", "DO_NOT_TRACK=1", "NODE_NO_WARNINGS=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return kitResult{}, fmt.Errorf("the page compiler failed: %v: %s", err, clip(errb.String(), 400))
	}
	var r kitResult
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		return kitResult{}, fmt.Errorf("the page compiler printed no result: %s", clip(errb.String(), 400))
	}
	return r, nil
}
