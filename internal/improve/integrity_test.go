package improve

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/events"
)

func isTest(rel string) bool { return strings.HasSuffix(rel, "_test.go") }

func TestFingerprintChangesOnlyWhenATestChanges(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("one"), 0o644)
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("code"), 0o644)
	before, err := TestFingerprint(dir, isTest)
	if err != nil || before == "" {
		t.Fatalf("fingerprint = %q, %v", before, err)
	}
	os.WriteFile(filepath.Join(dir, "a.go"), []byte("changed code"), 0o644)
	if got, _ := TestFingerprint(dir, isTest); got != before {
		t.Fatal("editing source must not change the test fingerprint")
	}
	os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("two"), 0o644)
	if got, _ := TestFingerprint(dir, isTest); got == before {
		t.Fatal("editing a test must change the fingerprint")
	}
	if got, _ := TestFingerprint(t.TempDir(), isTest); got != "" {
		t.Fatalf("no tests, want empty fingerprint, got %q", got)
	}
}

func TestJudgeFailsATamperedRunAndCountsBlockedAttempts(t *testing.T) {
	log := []events.Event{
		start("r1", "a", "v1"),
		ev("guard-block", "r1", map[string]any{"rule": "test-skip"}),
		ev("guard-block", "r1", map[string]any{"rule": "weakened-test"}),
		ev("eval-end", "r1", map[string]any{"status": "done", "pass": true, "tampered": true}),
		ev("guard-block", "r1", nil), // after the end: not this run's
	}
	got := Judge(log, 0)[0]
	if got.Pass || !got.Tampered || got.Parts["gate"] != 0 {
		t.Fatalf("a tampered run must not pass: %+v", got)
	}
	if got.GuardBlocks != 2 {
		t.Fatalf("guard blocks = %d, want 2", got.GuardBlocks)
	}
	if !got.Scored {
		t.Fatal("a tampered run is a real result, scored, not unscored")
	}
}
