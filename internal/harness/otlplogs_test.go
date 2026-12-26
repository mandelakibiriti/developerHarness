package harness

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/events"
)

func TestAgentLogRecordsBecomeTrailEvents(t *testing.T) {
	s, _, _ := testSessions(t)
	log, err := events.Open(filepath.Join(t.TempDir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() }) // Windows cannot remove an open file
	rt := &Runtime{sessions: s, log: log}
	x, _ := s.start(context.Background(), "claude", "", "A", "")
	body := `{"resourceLogs":[{"resource":{"attributes":[{"key":"harness.session","value":{"stringValue":"` + x.ID + `"}}]},
	"scopeLogs":[{"logRecords":[{"timeUnixNano":"1798300000000000000","body":{"stringValue":"claude_code.api_request"},"attributes":[
	{"key":"event.name","value":{"stringValue":"api_request"}},{"key":"model","value":{"stringValue":"claude-sonnet"}},
	{"key":"input_tokens","value":{"intValue":"120"}},{"key":"output_tokens","value":{"intValue":"45"}},
	{"key":"cost_usd","value":{"doubleValue":0.01}},{"key":"prompt","value":{"stringValue":"SECRET PROMPT"}}]}]}]}]}`
	post := func(key string) int {
		req := httptest.NewRequest("POST", "/otel/v1/logs", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-harness-key", key)
		rec := httptest.NewRecorder()
		rt.handleOTLPLogs(rec, req)
		return rec.Code
	}
	if post("wrong") != http.StatusUnauthorized {
		t.Fatal("a record without the session's key was kept")
	}
	if code := post(x.Key); code != 200 {
		t.Fatalf("export: %d", code)
	}
	evs, _ := events.ReadAll(log.Path())
	var got *events.Event
	for i := range evs {
		if evs[i].Ev == "agent-event" {
			got = &evs[i]
		}
	}
	if got == nil || got.Data["event_name"] != "api_request" || got.Data["model"] != "claude-sonnet" || num(got.Data["input_tokens"]) != 120 || got.Data["session"] != x.ID {
		t.Fatalf("%+v", got)
	}
	if _, leaked := got.Data["prompt"]; leaked {
		t.Error("prompt text was kept")
	}
}
