package improve

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devex/harness/internal/events"
)

func TestSessionUsageCountsEachMessageOnce(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.jsonl")
	line := `{"type":"assistant","message":{"id":"m1","usage":{"input_tokens":2,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":50}}}` + "\n"
	other := `{"type":"assistant","message":{"id":"m2","usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":2000,"output_tokens":10}}}` + "\n"
	user := `{"type":"user","message":{"content":"hi"}}` + "\n"
	os.WriteFile(p, []byte(line+line+user+other+"not json\n"), 0o644) // m1 is logged twice, as Claude Code does
	u, err := SessionUsage(p)
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{In: 2 + 100 + 1, Out: 60, CacheRead: 3000}
	if u != want {
		t.Fatalf("got %+v want %+v", u, want)
	}
}

func TestJudgeReportsSecondsTokensAndGateReuse(t *testing.T) {
	at := func(s int) string { return time.Date(2026, 1, 1, 0, 0, s, 0, time.UTC).Format(time.RFC3339) }
	run := func(extra map[string]any) map[string]any {
		d := map[string]any{"run": "r1"}
		for k, v := range extra {
			d[k] = v
		}
		return d
	}
	evs := []events.Event{
		{T: at(0), Ev: "eval-start", Data: run(map[string]any{"task": "t", "harness_version": "v"})},
		{T: at(5), Ev: "gate", Data: run(map[string]any{"result": "pass", "seconds": 4.0})},
		{T: at(6), Ev: "gate-cache", Data: run(map[string]any{"result": "pass"})},
		{T: at(7), Ev: "gate-cache", Data: run(map[string]any{"result": "pass"})},
		{T: at(40), Ev: "eval-end", Data: run(map[string]any{"status": "done", "pass": true, "tokens_in": 1000.0, "tokens_out": 200.0, "tokens_cache_read": 5000.0})},
	}
	r := Judge(evs, 0)[0]
	if r.Seconds != 40 || r.TokensIn != 1000 || r.TokensOut != 200 || r.TokensCacheRead != 5000 {
		t.Fatalf("seconds/tokens: %+v", r)
	}
	if r.GateRuns != 1 || r.GateHits != 2 || r.GateSeconds != 4 {
		t.Fatalf("gate accounting: %+v", r)
	}
}
