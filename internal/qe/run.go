package qe

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/devex/harness/internal/proc"
	"github.com/devex/harness/internal/scrub"
)

const (
	runTimeout = 10 * time.Minute
	maxTests   = 2000 // what one run records; a larger suite is cut and says so
	maxDepth   = 4    // how deep to look for Go modules
	maxOutput  = 4000 // bytes of output kept per test: the end, where the failure is
)

// Test is one test and what it did. What is its doc comment, or its name in words.
type Test struct {
	Name   string  `json:"name"`
	Parent string  `json:"parent,omitempty"` // the top-level test, for a subtest
	Status string  `json:"status"`           // pass | fail | skip
	Secs   float64 `json:"secs"`
	What   string  `json:"what,omitempty"`
	Module string  `json:"module,omitempty"` // the module folder it ran in, relative to the project
	Output string  `json:"output,omitempty"` // what it printed, trimmed to the last maxOutput bytes
}

// ModRun is one `go test` invocation: where, what command, how it ended.
type ModRun struct {
	Dir     string  `json:"dir"` // relative to the project root
	Command string  `json:"command"`
	Exit    int     `json:"exit"`
	Secs    float64 `json:"secs"`
}

// Result is one run of the project's tests.
type Result struct {
	At        string   `json:"at"`
	Total     int      `json:"total"` // top-level tests; subtests are listed, not counted
	Passed    int      `json:"passed"`
	Failed    int      `json:"failed"`
	Skipped   int      `json:"skipped"`
	Coverage  float64  `json:"coverage"` // percent of statements, across every module
	Modules   int      `json:"modules"`
	Truncated bool     `json:"truncated,omitempty"`
	Tests     []Test   `json:"tests"`
	Runs      []ModRun `json:"runs"`
}

type jev struct {
	Action, Package, Test, Output, ImportPath string
	Elapsed                                   float64
}

// tail keeps the last n bytes of s, marked as cut.
func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…\n" + s[len(s)-n:]
}

// parseStream reads `go test -json`. A package that failed with no test to blame
// (it did not build, or crashed) becomes a failure of its own, never a silent gap.
func parseStream(r io.Reader) []Test {
	type key struct{ pkg, test string }
	final := map[key]jev{}
	var order []key
	named := map[string]bool{} // packages with a named failure
	var pkgFail []string
	out := map[key]*strings.Builder{} // printed lines; a package's own under test ""
	put := func(k key, s string) {
		if out[k] == nil {
			out[k] = &strings.Builder{}
		}
		if out[k].Len() < 4*maxOutput { // enough to keep the end; tail trims it later
			out[k].WriteString(s)
		} else {
			cut := tail(out[k].String()+s, maxOutput)
			out[k].Reset()
			out[k].WriteString(cut)
		}
	}
	var build strings.Builder // compiler output (go1.24+ reports it as build-output)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var e jev
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.Action == "build-output" && build.Len() < 4*maxOutput {
			build.WriteString(e.Output)
			continue
		}
		if e.Package == "" {
			continue
		}
		switch e.Action {
		case "output":
			put(key{e.Package, e.Test}, e.Output)
			continue
		case "pass", "fail", "skip":
		default:
			continue
		}
		if e.Test == "" {
			if e.Action == "fail" {
				pkgFail = append(pkgFail, e.Package)
			}
			continue
		}
		k := key{e.Package, e.Test}
		if _, ok := final[k]; !ok {
			order = append(order, k)
		}
		final[k] = e
		if e.Action == "fail" {
			named[e.Package] = true
		}
	}
	text := func(k key) string {
		if out[k] == nil {
			return ""
		}
		return tail(out[k].String(), maxOutput)
	}
	var tests []Test
	for _, k := range order {
		e := final[k]
		t := Test{Name: k.test, Status: e.Action, Secs: e.Elapsed, Output: text(k)}
		if i := strings.Index(k.test, "/"); i > 0 {
			t.Parent = k.test[:i]
		}
		tests = append(tests, t)
	}
	for _, p := range pkgFail {
		if !named[p] {
			tests = append(tests, Test{Name: p + " (package did not run)", Status: "fail",
				Output: tail(build.String()+text(key{p, ""}), maxOutput)})
		}
	}
	return tests
}

// coverage is the share of statements a cover profile reached; 0 if it is missing.
func coverage(profile string) float64 {
	f, err := os.Open(profile)
	if err != nil {
		return 0
	}
	defer f.Close()
	var all, hit int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if strings.HasPrefix(l, "mode:") {
			continue
		}
		fs := strings.Fields(l)
		if len(fs) != 3 {
			continue
		}
		n, c := atoi(fs[1]), atoi(fs[2])
		all += n
		if c > 0 {
			hit += n
		}
	}
	if all == 0 {
		return 0
	}
	return 100 * float64(hit) / float64(all)
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

var camel = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// humanize turns TestHandlerRefusesToRun into "Handler refuses to run".
func humanize(name string) string {
	n := strings.TrimPrefix(name, "Test")
	n = strings.ReplaceAll(camel.ReplaceAllString(n, "$1 $2"), "_", " ")
	n = strings.ToLower(n)
	for i, r := range n {
		return string(unicode.ToUpper(r)) + n[i+1:]
	}
	return name
}

// docs maps each Test function under dir to the first line of its doc comment,
// without the leading name ("TestX proves x" gives "proves x").
func docs(dir string) map[string]string {
	out := map[string]string{}
	set := token.NewFileSet()
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && p != dir && skipDir(d.Name()) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(set, p, nil, parser.ParseComments)
		if err != nil {
			return nil
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			doc := ""
			if fn.Doc != nil {
				doc, _, _ = strings.Cut(strings.TrimSpace(fn.Doc.Text()), "\n")
				doc = strings.TrimSpace(strings.TrimPrefix(doc, fn.Name.Name))
			}
			out[fn.Name.Name] = doc
		}
		return nil
	})
	return out
}

func skipDir(n string) bool {
	return strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor" || n == "testdata"
}

// modules finds every directory with a go.mod, up to maxDepth below root.
func modules(root string) []string {
	var out []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if p != root && (skipDir(d.Name()) || strings.Count(rel, string(filepath.Separator)) >= maxDepth) {
			return filepath.SkipDir
		}
		if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Run tests every Go module under root and returns what happened. A failing test
// is a result, not an error; err is for things that stopped the run (no module,
// no go command, timeout). Other languages are not run yet.
func Run(ctx context.Context, root string) (Result, error) {
	mods := modules(root)
	if len(mods) == 0 {
		return Result{}, errors.New("no Go module found: quality runs support Go only so far")
	}
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	res := Result{At: time.Now().UTC().Format(time.RFC3339), Modules: len(mods), Tests: []Test{}, Runs: []ModRun{}}
	_, hasWork := os.Stat(filepath.Join(root, "go.work"))
	var sumAll, sumHit float64
	for _, m := range mods {
		pf, err := os.CreateTemp("", "qe-*.out") // unique per run: two runs must never share a profile
		if err != nil {
			return res, err
		}
		pf.Close()
		profile := pf.Name()
		args := []string{"test", "-json", "-count=1", "-coverprofile=" + profile, "./..."}
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = m
		cmd.Env = scrub.Environ() // the tests run agent code: no developer credentials
		if hasWork == nil {
			cmd.Env = append(cmd.Env, "GOWORK=off") // a workspace that leaves a module out breaks its own tests
		}
		proc.Group(cmd)
		cmd.Cancel = func() error { return proc.Kill(cmd.Process.Pid) }
		out, err := cmd.StdoutPipe()
		if err != nil {
			return res, err
		}
		var stderr strings.Builder
		cmd.Stderr = &limited{&stderr, 4 * maxOutput}
		start := time.Now()
		if err := cmd.Start(); err != nil {
			return res, err
		}
		tests := parseStream(out)
		werr := cmd.Wait() // exit 1 just means a test failed; the stream says which
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		rel, _ := filepath.Rel(root, m)
		run := ModRun{Dir: rel, Command: "go " + strings.Join(args[:3], " ") + " -coverprofile=<tmp> ./...",
			Secs: time.Since(start).Seconds()}
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			run.Exit = ee.ExitCode()
		} else if werr != nil {
			run.Exit = -1
		}
		res.Runs = append(res.Runs, run)
		if run.Exit != 0 && stderr.Len() > 0 { // the go command's own complaint: blame it on the packages that did not run
			for i := range tests {
				if strings.HasSuffix(tests[i].Name, "(package did not run)") {
					tests[i].Output = tail(tests[i].Output+stderr.String(), maxOutput)
				}
			}
		}
		d := docs(m)
		for _, t := range tests {
			t.Module = rel
			if t.Parent == "" {
				if w, ok := d[t.Name]; ok && w != "" {
					t.What = w
				} else if strings.HasPrefix(t.Name, "Test") {
					t.What = humanize(t.Name)
				}
			}
			res.Tests = append(res.Tests, t)
		}
		if c := coverage(profile); c > 0 {
			sumAll, sumHit = sumAll+100, sumHit+c // modules weigh equally: each is its own program
		}
		os.Remove(profile)
	}
	if sumAll > 0 {
		res.Coverage = 100 * sumHit / sumAll
	}
	for _, t := range res.Tests {
		if t.Parent != "" {
			continue
		}
		res.Total++
		switch t.Status {
		case "pass":
			res.Passed++
		case "fail":
			res.Failed++
		default:
			res.Skipped++
		}
	}
	if len(res.Tests) > maxTests {
		res.Tests, res.Truncated = res.Tests[:maxTests], true
	}
	return res, nil
}

// limited keeps the first n bytes written and drops the rest, so a noisy command cannot fill memory.
type limited struct {
	b *strings.Builder
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.n - l.b.Len(); room > 0 {
		l.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// Row is a proposal and how far it has got.
type Row struct {
	Proposal
	Status string  `json:"status"` // proposed (no test of that name ran) | pass | fail | skip
	Secs   float64 `json:"secs"`
	Module string  `json:"module,omitempty"`
	Output string  `json:"output,omitempty"`
}

// Join lines proposals up with a run. Tests no proposal asked for come back as
// unplanned, so a green suite that drifted from the plan is visible.
func Join(props []Proposal, res Result) ([]Row, []Test) {
	rows := make([]Row, 0, len(props))
	planned := map[string]bool{}
	for _, p := range props {
		planned[p.ID] = true
		r := Row{Proposal: p, Status: "proposed"}
		for _, t := range res.Tests {
			if t.Name != p.ID && t.Parent != p.ID {
				continue
			}
			r.Secs += t.Secs
			r.Module = t.Module
			if t.Output != "" {
				r.Output = tail(r.Output+t.Output, maxOutput)
			}
			switch {
			case t.Status == "fail":
				r.Status = "fail"
			case r.Status == "proposed" || (r.Status == "skip" && t.Status == "pass"):
				r.Status = t.Status
			}
		}
		rows = append(rows, r)
	}
	unplanned := []Test{}
	for _, t := range res.Tests {
		if t.Parent == "" && !planned[t.Name] {
			unplanned = append(unplanned, t)
		}
	}
	return rows, unplanned
}
