package harness

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devex/harness/internal/storesync"
)

// The summary sent to the store and planner counts what Trail shows, with no sessions.json (the
// Sessions list was cleared): the agent session from the event log and the harness run that asked
// a model; the harness run that asked nothing is left out.
func TestSummaryCountsWhatTrailShows(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".harness"), 0o755)
	log := `{"t":"2026-12-20T10:00:00Z","ev":"harness-start","data":{}}
{"t":"2026-12-20T10:01:00Z","ev":"llm-request","data":{"call":"c1","purpose":"ask","model":"m1","prompt_chars":10,"max_tokens":100}}
{"t":"2026-12-20T10:01:05Z","ev":"llm-usage","data":{"call":"c1","prompt_tokens":1000,"completion_tokens":200,"duration_ms":5000}}
{"t":"2026-12-20T11:00:00Z","ev":"harness-stop"}
{"t":"2026-12-21T09:00:00Z","ev":"session-start","data":{"session":"s1","via":"claude-code","model":"opus","name":"fix"}}
{"t":"2026-12-21T09:30:00Z","ev":"session-end","data":{"session":"s1","tokens_in":5000,"tokens_out":700}}
{"t":"2026-12-22T08:00:00Z","ev":"harness-start","data":{}}
{"t":"2026-12-22T09:00:00Z","ev":"harness-stop"}
`
	os.WriteFile(filepath.Join(root, ".harness", "events.jsonl"), []byte(log), 0o644)
	sm, err := storesync.BuildSummary(root, "p", time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if sm.Totals.Sessions != 2 || sm.Totals.TokensIn != 6000 || sm.Totals.TokensOut != 900 {
		t.Fatalf("totals: %+v", sm.Totals)
	}
	agents := map[string]bool{}
	for _, s := range sm.Sessions {
		agents[s.Agent] = true
	}
	if !agents["harness"] || !agents["claude-code"] {
		t.Fatalf("sessions: %+v", sm.Sessions)
	}
}
