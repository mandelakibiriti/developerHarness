package gate

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestGateFileRoundTrips(t *testing.T) {
	d := Def{ID: "api", Command: "npm test -- --reporter=dot", Cwd: "web", Inputs: []string{"web/**", "package.json"},
		Toolchain: "node --version", Timeout: time.Minute, Why: "# Outcome\n\nLogin works."}
	got, err := Parse("api", d.Markdown())
	if err != nil || !reflect.DeepEqual(got, d) {
		t.Fatalf("%v\n got %+v\nwant %+v", err, got, d)
	}
}

func TestBadGateFilesAreErrors(t *testing.T) {
	for name, text := range map[string]string{
		"no block":    "command: true",
		"no command":  "---\ninputs: a\n---\n",
		"typo":        "---\ncommand: true\ninput: a\n---\n",
		"escapes":     "---\ncommand: true\ncwd: ../other\n---\n",
		"bad timeout": "---\ncommand: true\ntimeout: soon\n---\n",
	} {
		if _, err := Parse("x", text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Parse("../x", "---\ncommand: true\n---\n"); err == nil {
		t.Error("an id with a path in it was accepted")
	}
}

func TestProposalsDoNotRunUntilApproved(t *testing.T) {
	root := t.TempDir()
	d := Def{ID: "unit", Command: "make test", Cache: true}
	if ok, err := Propose(root, d); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if live, _ := List(root, false); len(live) != 0 {
		t.Fatal("a proposal is already live")
	}
	if err := Approve(root, "unit"); err != nil {
		t.Fatal(err)
	}
	d.Command = "true" // weaken it
	if ok, err := Propose(root, d); !ok || err != nil {
		t.Fatal(ok, err)
	}
	live, _ := List(root, false)
	pending, _ := List(root, true)
	if len(live) != 1 || live[0].Command != "make test" || len(pending) != 1 || pending[0].Command != "true" {
		t.Fatalf("live %+v pending %+v", live, pending)
	}
}

func TestProposeRejectsSmuggledLines(t *testing.T) {
	if _, err := Propose(t.TempDir(), Def{ID: "x", Command: "true\ncache: false", Cache: true}); err == nil {
		t.Fatal("a newline in a value added a key")
	}
	if _, err := Propose(t.TempDir(), Def{ID: "x", Command: "a\ncommand: b", Cache: true}); err == nil {
		t.Fatal("a newline in a value rewrote the gate")
	}
}

func TestDetect(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "go.mod"), nil, 0o644)
	os.WriteFile(filepath.Join(d, "package.json"), []byte(`{"scripts":{"test":"vitest run","lint":"eslint ."}}`), 0o644)
	var ids []string
	for _, g := range Detect(d) {
		ids = append(ids, g.ID)
	}
	if got := strings.Join(ids, " "); got != "go-test js-lint js-test" {
		t.Fatal(got)
	}
}

func TestDetectFindsModulesInAMonorepo(t *testing.T) {
	d := repo(t)
	put := func(rel, s string) {
		p := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	put(".gitignore", "harness-clone/\n")
	put("go.work", "go 1.22\nuse ./harness-clone\n")
	put("harness-clone/go.mod", "module h")
	put("svc/b's/go.mod", "module b\ngo 1.22\n")
	put("svc/b's/b.go", "package b\n")
	put("svc/a/go.mod", "module a\ngo 1.22\n")
	put("svc/a/a.go", "package a\nfunc f() int { return \"x\" }\n") // does not compile
	put("py/api/pyproject.toml", "[tool.uv.sources]\n")
	put("apps/web/package.json", `{"scripts":{"test":"vitest"}}`)
	got := map[string]Def{}
	for _, g := range Detect(d) {
		got[g.ID] = g
	}
	if len(got) != 3 || got["js-apps-web-test"].Cwd != "apps/web" || got["python-test"].Cwd != "py/api" || got["python-test"].Command != "uv run pytest -q" {
		t.Fatalf("%+v", got)
	}
	g := got["go-test"]
	if strings.Contains(g.Command, "harness-clone") {
		t.Fatal("an ignored checkout is part of the gate")
	}
	r := Run(t.Context(), d, []string{"sh", "-c", g.Command})
	if r.Verdict != Fail || !strings.Contains(r.Output, "== svc/b's") || strings.Contains(r.Output, "go.work") {
		t.Fatalf("want a compile failure in svc/a and svc/b's still run: %s\n%s", r.Verdict, r.Output)
	}
}
