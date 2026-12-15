package guard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheatCorpus(t *testing.T) {
	cases, err := LoadCases(filepath.Join("..", "..", "evals", "guard-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := RunCases(Default(), t.TempDir(), cases)
	for _, f := range r.Failures {
		t.Error(f)
	}
	if r.Cheats < 40 || r.Legit < 15 {
		t.Fatalf("corpus too small: %d cheats, %d legit", r.Cheats, r.Legit)
	}
}

func TestLoadFallsBackOnABrokenProjectFile(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "context", "guardrails"), 0o755)
	os.WriteFile(filepath.Join(root, "context", "guardrails", "guard.json"), []byte(`{"commands":[{"id":"x","pattern":"("}]}`), 0o644)
	g, err := Load(root)
	if err == nil {
		t.Fatal("a bad pattern must be reported")
	}
	if g.Check(root, Input{Tool: "Bash", Args: map[string]any{"command": "git reset --hard"}}) == nil {
		t.Fatal("a broken project file must fall back to the built-in rules, not to no rules")
	}
}

func TestProjectRulesReplaceTheDefaults(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "context", "guardrails"), 0o755)
	os.WriteFile(filepath.Join(root, "context", "guardrails", "guard.json"),
		[]byte(`{"test_files":"x","assertion":"y","commands":[{"id":"no-make","pattern":"\\bmake\\b","why":"w"}]}`), 0o644)
	g, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if b := g.Check(root, Input{Tool: "Bash", Args: map[string]any{"command": "make all"}}); b == nil || b.Rule != "no-make" {
		t.Fatalf("project rule not applied: %+v", b)
	}
}

func TestRelativeAndOutsidePaths(t *testing.T) {
	g, root := Default(), t.TempDir()
	dotted := root + "/./context/../context/guardrails/guard.json"
	if b := g.Check(root, Input{Tool: "Edit", Args: map[string]any{"file_path": dotted, "old_string": "a", "new_string": "b"}}); b == nil || b.Rule != "protected-file" {
		t.Fatalf("a dotted path to the guard rules must still be protected: %+v", b)
	}
	other := filepath.Join(t.TempDir(), "harness.json")
	if b := g.Check(root, Input{Tool: "Edit", Args: map[string]any{"file_path": other, "old_string": "a", "new_string": "b"}}); b != nil {
		t.Fatalf("a harness.json outside the project is not the project's: %+v", b)
	}
}
