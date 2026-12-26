package harness

import (
	"testing"

	"github.com/devex/harness/internal/events"
)

func ev(t, name string, d map[string]any) events.Event { return events.Event{T: t, Ev: name, Data: d} }

func TestTrailBreaksSessionsIntoSteps(t *testing.T) {
	evs := []events.Event{
		ev("2026-12-26T16:00:00Z", "harness-start", nil),
		ev("2026-12-26T16:35:00Z", "llm-request", map[string]any{"call": "c1", "purpose": "explainer", "model": "nemotron", "preview": "Use the seecode skill", "prompt_chars": 19064.0, "max_tokens": 32768.0}),
		ev("2026-12-26T16:40:31Z", "llm-usage", map[string]any{"call": "c1", "prompt_tokens": 4715.0, "completion_tokens": 22281.0, "duration_ms": 330239.0, "reply_chars": 19886.0}),
		ev("2026-12-26T16:40:31Z", "explainer-written", map[string]any{"topic": "gradient-descent", "file": "explainer-2.html", "bytes": 19886.0}),
		ev("2026-12-26T16:41:00Z", "llm-request", map[string]any{"call": "c2", "purpose": "chat", "model": "nemotron"}),
		ev("2026-12-26T16:41:02Z", "llm-error", map[string]any{"call": "c2", "error": "unexpected EOF", "duration_ms": 2000.0}),
		ev("2026-12-26T16:50:00Z", "session-start", map[string]any{"session": "s1", "via": "Claude Code", "name": "explain gd", "task": "Use the seecode skill"}),
		ev("2026-12-26T16:50:05Z", "agent-event", map[string]any{"session": "s1", "event_name": "api_request", "model": "claude-sonnet", "input_tokens": 100.0, "output_tokens": 40.0, "duration_ms": 3000.0}),
		ev("2026-12-26T16:50:09Z", "agent-event", map[string]any{"session": "s1", "event_name": "tool_result", "tool_name": "Write", "success": "false", "error": "denied"}),
		ev("2026-12-26T16:55:00Z", "session-end", map[string]any{"session": "s1"}),
		ev("2026-12-26T17:00:00Z", "harness-start", nil), // no stop before: the first one ended
	}
	got := buildTrail(evs, func(string) bool { return false })
	if len(got) != 2 {
		t.Fatalf("want an agent and a harness session (the empty harness run dropped), got %d", len(got))
	}
	a, h := got[0], got[1]
	if a.Kind != "agent" || a.Agent != "Claude Code" || a.Requests != 1 || a.Tools != 1 || a.Errors != 1 || a.Status != "error" || a.In != 100 || len(a.Steps) != 3 || a.Steps[0].Kind != "prompt" {
		t.Errorf("agent session %+v", a)
	}
	if h.Kind != "harness" || h.Requests != 2 || h.Errors != 1 || h.Ended == "" || h.Status != "error" || h.Models[0] != "nemotron" {
		t.Errorf("harness session %+v", h)
	}
	st := h.Steps[0]
	if st.Status != "ok" || st.In != 4715 || st.Out != 22281 || st.Result != "wrote gradient-descent/explainer-2.html" || len(st.Trail) != 4 || st.Asked != "Use the seecode skill" {
		t.Errorf("explainer step %+v", st)
	}
	if h.Steps[1].Status != "error" || h.Steps[1].Error != "unexpected EOF" {
		t.Errorf("failed step %+v", h.Steps[1])
	}
}
