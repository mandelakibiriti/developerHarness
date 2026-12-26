package harness

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/devex/harness/internal/events"
)

// --- OpenTelemetry logs from agent sessions (OTLP/HTTP JSON) ---
//
// Claude Code sends one log record per event: a prompt, each API request
// (model, tokens, cost, time), each tool result and each API error. The
// harness keeps these as agent-event lines in the event log, so the Trail
// can break a session down event by event. Only the listed attributes are
// kept: never prompt text, tool input or output.

type otlpAny struct {
	StringValue *string  `json:"stringValue"`
	IntValue    any      `json:"intValue"` // a string in proto JSON
	DoubleValue *float64 `json:"doubleValue"`
	BoolValue   *bool    `json:"boolValue"`
}

type otlpLogs struct {
	ResourceLogs []struct {
		Resource struct {
			Attributes []otlpAttr `json:"attributes"`
		} `json:"resource"`
		ScopeLogs []struct {
			LogRecords []struct {
				TimeUnixNano string  `json:"timeUnixNano"`
				Body         otlpAny `json:"body"`
				Attributes   []struct {
					Key   string  `json:"key"`
					Value otlpAny `json:"value"`
				} `json:"attributes"`
			} `json:"logRecords"`
		} `json:"scopeLogs"`
	} `json:"resourceLogs"`
}

// agentEventKeys are the attributes kept from each record.
var agentEventKeys = map[string]bool{
	"event.name": true, "event.timestamp": true, "model": true, "input_tokens": true, "output_tokens": true,
	"cache_read_tokens": true, "cache_creation_tokens": true, "cost_usd": true, "duration_ms": true,
	"tool_name": true, "success": true, "error": true, "status_code": true, "attempt": true,
	"prompt_length": true, "decision": true, "source": true, "prompt.id": true,
}

func (v otlpAny) value() any {
	switch {
	case v.StringValue != nil:
		return *v.StringValue
	case v.DoubleValue != nil:
		return *v.DoubleValue
	case v.BoolValue != nil:
		return *v.BoolValue
	case v.IntValue != nil:
		switch n := v.IntValue.(type) {
		case string:
			if i, err := strconv.ParseInt(n, 10, 64); err == nil {
				return i
			}
		case float64:
			return int64(n)
		}
	}
	return nil
}

// agentEvents turns a logs export into events for the sessions whose key
// matches; ok is false when a record names a session the key does not open.
func (s *sessionStore) agentEvents(key string, l otlpLogs) ([]events.Event, bool) {
	var out []events.Event
	for _, rl := range l.ResourceLogs {
		id := attr(rl.Resource.Attributes, "harness.session")
		s.mu.Lock()
		x, ok := s.find(id)
		ok = ok && key != "" && subtle.ConstantTimeCompare([]byte(x.Key), []byte(key)) == 1
		s.mu.Unlock()
		if !ok {
			return nil, false
		}
		for _, sl := range rl.ScopeLogs {
			for _, rec := range sl.LogRecords {
				d := map[string]any{"session": id}
				for _, a := range rec.Attributes {
					if agentEventKeys[a.Key] {
						if v := a.Value.value(); v != nil {
							d[strings.ReplaceAll(a.Key, ".", "_")] = v
						}
					}
				}
				name, _ := d["event_name"].(string)
				if name == "" {
					name, _ = rec.Body.value().(string)
				}
				if name == "" {
					continue
				}
				d["event_name"] = strings.TrimPrefix(name, "claude_code.")
				if e, ok := d["error"].(string); ok && len(e) > 300 {
					d["error"] = e[:300] + "…"
				}
				t := time.Now().UTC()
				if ns, err := strconv.ParseInt(rec.TimeUnixNano, 10, 64); err == nil && ns > 0 {
					t = time.Unix(0, ns).UTC()
				}
				out = append(out, events.Event{T: t.Format(time.RFC3339Nano), Ev: "agent-event", Tool: "session", Data: d})
			}
		}
	}
	return out, true
}

func (rt *Runtime) handleOTLPLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "post", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "OTLP/HTTP JSON only", http.StatusUnsupportedMediaType)
		return
	}
	var l otlpLogs
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&l); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	evs, ok := rt.sessions.agentEvents(r.Header.Get("x-harness-key"), l)
	if !ok {
		http.Error(w, "unknown session or key", http.StatusUnauthorized)
		return
	}
	for _, ev := range evs {
		rt.log.Append(ev)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
}
