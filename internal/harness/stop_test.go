//go:build !windows

package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
)

// Stop commands belong to tools this run started. A tool that was never
// started (unmanaged, already running, or refused) must be left alone.
func TestStopRunsOnlyForStartedToolsInTheirFolder(t *testing.T) {
	home, mineDir := t.TempDir(), t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	no := false
	cfg := &config.Config{Tools: []config.Tool{
		{ID: "mine", Profile: "core", Command: []string{"sleep", "30"}, Cwd: mineDir,
			Env:  map[string]string{"MARK": "stopped"},
			Stop: []string{"sh", "-c", `echo "$MARK" > marker`}},
		{ID: "theirs", Profile: "core", Managed: &no, Cwd: home,
			Stop: []string{"sh", "-c", "touch marker"}},
	}}
	rt := New(cfg, "core", home, log)
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	rt.Stop()

	b, err := os.ReadFile(filepath.Join(mineDir, "marker"))
	if err != nil || string(b) != "stopped\n" {
		t.Errorf("started tool: stop must run in its folder with its env, got %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, "marker")); err == nil {
		t.Error("ran the stop command of a tool the harness never started")
	}
}
