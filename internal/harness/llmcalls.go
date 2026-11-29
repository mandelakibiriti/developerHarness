package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// --- /api/llm/calls: the harness's own LLM calls (the Trail) ---

// handleLLMCalls returns this project's LLM calls, newest first, each with its
// prompt preview and token counts. It is the Trail's "Recent LLM calls" source:
// the same calls shown live in the Overview timeline, but persisted and scoped
// to the harness's own model activity (not Claude Code CLI session transcripts).
func (rt *Runtime) handleLLMCalls(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := 200
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n >= 1 && n <= 2000 {
		limit = n
	}
	evs, err := events.ReadAll(rt.log.Path())
	if err != nil {
		http.Error(w, "could not read event log: "+err.Error(), http.StatusInternalServerError)
		return
	}
	calls := buildCalls(evs)
	if len(calls) > limit {
		calls = calls[:limit]
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"calls": calls})
}

// buildCalls folds llm-request / llm-usage / llm-error events into calls,
// newest first. A preview is paired with its call by purpose+model (the same
// shortcut the telemetry aggregation uses); the call id links to the transcript.
func buildCalls(evs []events.Event) []callRecord {
	previews := map[string]string{}
	var calls []callRecord
	for _, ev := range evs {
		d := ev.Data
		purpose, provider, model := str(d["purpose"]), str(d["provider"]), str(d["model"])
		key := purpose + "|" + provider + "/" + model
		switch ev.Ev {
		case "llm-request":
			previews[key] = str(d["preview"])
		case "llm-usage":
			calls = append(calls, callRecord{
				T: ev.T, Call: str(d["call"]), Status: "ok", Purpose: purpose, Provider: provider, Model: model,
				PromptTokens: num(d["prompt_tokens"]), CompletionTokens: num(d["completion_tokens"]),
				DurationMS: int64(num(d["duration_ms"])), Preview: previews[key],
			})
		case "llm-error":
			status := "error"
			if b, _ := d["cancelled"].(bool); b {
				status = "cancelled"
			}
			calls = append(calls, callRecord{
				T: ev.T, Call: str(d["call"]), Status: status, Purpose: purpose, Provider: provider, Model: model,
				DurationMS: int64(num(d["duration_ms"])), Preview: previews[key], Error: str(d["error"]),
			})
		}
	}
	for i, j := 0, len(calls)-1; i < j; i, j = i+1, j-1 {
		calls[i], calls[j] = calls[j], calls[i]
	}
	if calls == nil {
		calls = []callRecord{}
	}
	return calls
}

// --- transcript store: the full request/response behind each call ---

type transcriptRecord struct {
	Call     string        `json:"call"`
	T        string        `json:"t"`
	Purpose  string        `json:"purpose"`
	Provider string        `json:"provider"`
	Model    string        `json:"model"`
	Mode     string        `json:"mode,omitempty"`
	Messages []llm.Message `json:"messages"`
	Reply    string        `json:"reply"`
}

// newCallID is a unique-enough id for one model call (nanoseconds in base 36).
func newCallID() string {
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}

func (rt *Runtime) transcriptsPath() string {
	return filepath.Join(rt.home, "chats.jsonl")
}

// saveTranscript appends one conversation to .harness/chats.jsonl. Best-effort:
// callers ignore the error so a full disk never fails the model call itself.
func (rt *Runtime) saveTranscript(rec transcriptRecord) error {
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	f, err := os.OpenFile(rt.transcriptsPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(b)
	return err
}

// handleLLMCall returns one call's full transcript (messages + reply).
func (rt *Runtime) handleLLMCall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/llm/calls/")
	if id == "" {
		http.Error(w, "invalid call id", http.StatusBadRequest)
		return
	}
	rec, err := rt.readTranscript(id)
	if err != nil {
		http.Error(w, "could not read chat log: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if rec == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rec)
}

func (rt *Runtime) readTranscript(call string) (*transcriptRecord, error) {
	b, err := os.ReadFile(rt.transcriptsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec transcriptRecord
		if json.Unmarshal([]byte(line), &rec) != nil {
			continue
		}
		if rec.Call == call {
			return &rec, nil
		}
	}
	return nil, nil
}
