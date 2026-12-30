package scaffold

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	harnessctx "github.com/devex/harness/context"
	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/track"
)

func TestInitMakesIndependentWorkingProjects(t *testing.T) {
	t.Setenv("HARNESS_HOME", t.TempDir())
	goDir, webDir := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module x\n"), 0o644)
	os.WriteFile(filepath.Join(webDir, "package.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(webDir, ".gitignore"), []byte("node_modules"), 0o644)
	os.MkdirAll(filepath.Join(webDir, ".claude"), 0o755)
	os.WriteFile(filepath.Join(webDir, ".claude", "settings.json"), []byte(`{"mine":true}`), 0o644)

	a, err := Init(goDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Init(webDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.Port == b.Port {
		t.Fatalf("both projects got port %d", a.Port)
	}

	for dir, rule := range map[string]string{goDir: "rules/go.md", webDir: "rules/web.md"} {
		cfg, err := config.Load(filepath.Join(dir, "harness.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !contains(cfg.Rules, rule) {
			t.Errorf("%s: rules %v lack %s", dir, cfg.Rules, rule)
		}
		for _, level := range []string{"beginner", "intermediate", "advanced"} {
			if _, err := track.Load(filepath.Join(dir, "tracks", level+".json")); err != nil {
				t.Error(err)
			}
		}
		c := &compiler.Compiler{Root: dir, Cfg: cfg, Defaults: harnessctx.FS}
		if _, err := c.Compile(compiler.Request{Mode: "build", Level: "beginner"}); err != nil {
			t.Errorf("%s: context does not compile: %v", dir, err)
		}
		ig, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
		if !strings.Contains("\n"+string(ig), "\n.harness/\n") {
			t.Errorf("%s: .harness/ not ignored: %q", dir, ig)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(webDir, ".claude", "settings.json")); string(got) != `{"mine":true}` {
		t.Errorf("existing settings overwritten: %s", got)
	}
	if !contains(b.Kept, ".claude/settings.json") {
		t.Errorf("kept = %v", b.Kept)
	}
	if _, err := Init(goDir, 0); err == nil {
		t.Error("second init of the same project must refuse")
	}
	if list, _ := Projects(); len(list) != 2 {
		t.Errorf("registry = %v", list)
	}
}

func TestInitIgnoresWhatItGenerates(t *testing.T) {
	t.Setenv("HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	// a harness clone inside the project, and a .claude/ folder the user already owns
	os.MkdirAll(filepath.Join(dir, "developerHarness", "cmd", "harness"), 0o755)
	os.WriteFile(filepath.Join(dir, "developerHarness", "go.mod"), []byte("module github.com/devex/harness\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "docs"), 0o755)
	os.MkdirAll(filepath.Join(dir, ".claude"), 0o755)
	os.WriteFile(filepath.Join(dir, ".claude", "mine.md"), []byte("x"), 0o644)

	if _, err := Init(dir, 0); err != nil {
		t.Fatal(err)
	}
	ig, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	lines := "\n" + string(ig)
	for _, want := range []string{".harness/", "harness.json", ".mcp.json", "tracks/", "rules/", "floorplan/", "developerHarness/", ".claude/settings.json"} {
		if !strings.Contains(lines, "\n"+want+"\n") {
			t.Errorf(".gitignore lacks %q:\n%s", want, ig)
		}
	}
	for _, not := range []string{"docs/", ".claude/"} { // user's own folders stay tracked
		if strings.Contains(lines, "\n"+not+"\n") {
			t.Errorf(".gitignore must not contain %q:\n%s", not, ig)
		}
	}
	// one line per new folder, not one per file inside it
	for _, not := range []string{"rules/go.md", "tracks/beginner.json", ".claude/skills/harness-cycle/"} {
		if strings.Contains(lines, "\n"+not+"\n") {
			t.Errorf(".gitignore repeats %q:\n%s", not, ig)
		}
	}
	if _, err := Init(dir, 0); err == nil { // second init refuses, so no duplicate block
		t.Fatal("second init should fail")
	}
}

func TestInitInstallsTheGuardHook(t *testing.T) {
	t.Setenv("HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	if _, err := Init(dir, 0); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	var s struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct{ Command string }
		}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	pre := s.Hooks["PreToolUse"]
	if len(pre) != 1 || pre[0].Hooks[0].Command != "harness guard" || !strings.Contains(pre[0].Matcher, "Bash") || !strings.Contains(pre[0].Matcher, "Edit") {
		t.Fatalf("PreToolUse guard hook missing or wrong: %+v", pre)
	}
}

func TestInitInstallsTheOpencodeGuardPlugin(t *testing.T) {
	t.Setenv("HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	if _, err := Init(dir, 0); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".opencode", "plugins", "harness-guard.js"))
	if err != nil || !strings.Contains(string(b), "tool.execute.before") || !strings.Contains(string(b), `"guard"`) {
		t.Fatalf("opencode guard plugin missing or wrong: %v", err)
	}
}

func TestUpgradingAnOlderProjectKeepsItsFiles(t *testing.T) {
	dir := t.TempDir()
	skill := filepath.Join(dir, ".claude", "skills", "rule-gate", "SKILL.md")
	os.MkdirAll(filepath.Dir(skill), 0o755)
	os.WriteFile(skill, []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"model":"x","hooks":{"PreToolUse":[{"matcher":"Bash"}],"Stop":[1]}}`), 0o644)
	added, err := AddMissingSkills(dir)
	if err != nil || !contains(added, ".claude/skills/project-standards/SKILL.md") {
		t.Fatal(added, err)
	}
	if b, _ := os.ReadFile(skill); string(b) != "mine" {
		t.Fatal("overwrote an edited skill")
	}
	if HasGuardHook(dir) {
		t.Fatal("no hook yet")
	}
	if err := AddGuardHook(dir); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Model string
		Hooks map[string][]any
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err := json.Unmarshal(b, &m); err != nil || !HasGuardHook(dir) || m.Model != "x" || len(m.Hooks["PreToolUse"]) != 2 || len(m.Hooks["Stop"]) != 1 {
		t.Fatalf("%v %s", err, b)
	}
}

// A new project never starts pointed at another install's store or planner, and gets no example file.
func TestInitStartsWithNoRemotes(t *testing.T) {
	t.Setenv("HARNESS_HOME", t.TempDir())
	dir := t.TempDir()
	if _, err := Init(dir, 0); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "harness.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg["store"]; ok {
		t.Error("harness.json has a store")
	}
	if _, ok := cfg["planner"]; ok {
		t.Error("harness.json has a planner")
	}
	if _, err := os.Stat(filepath.Join(dir, "harness.example.json")); err == nil {
		t.Error("the template was copied in as well")
	}
}
