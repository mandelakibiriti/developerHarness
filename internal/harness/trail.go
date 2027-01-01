package harness

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/storesync"
	pb "github.com/devex/harness/store/storev1"
)

// --- /api/trail: every agent session, and each one event by event ---
//
// Two kinds of session: a harness session (one harness up, holding the model
// calls the hub made: chat, specs, explainers) and an agent session (Claude
// Code or another agent started from the harness, reported event by event
// over OpenTelemetry). Each step says what was asked, by which model, what
// came back, the tokens and the time: not the whole input or output, which
// stays in Recent calls.

type trailStep struct {
	T        string      `json:"t"`
	Kind     string      `json:"kind"` // llm | tool | prompt | error
	Title    string      `json:"title"`
	Model    string      `json:"model,omitempty"`
	Status   string      `json:"status"` // ok | error | cancelled | running
	Asked    string      `json:"asked,omitempty"`
	Result   string      `json:"result,omitempty"`
	Error    string      `json:"error,omitempty"`
	In       int         `json:"tokens_in"`
	Out      int         `json:"tokens_out"`
	CostUSD  float64     `json:"cost_usd,omitempty"`
	Ms       int64       `json:"duration_ms"`
	Call     string      `json:"call,omitempty"`
	Purpose  string      `json:"purpose,omitempty"`
	Trail    []trailNote `json:"trail,omitempty"`
	reqChars int
	maxTok   int
}

// trailNote is one beat of how a request went: prepared, asked, answered.
type trailNote struct {
	T      string `json:"t"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Status string `json:"status"`
}

type trailSession struct {
	ID       string      `json:"id"`
	Kind     string      `json:"kind"` // harness | agent
	Name     string      `json:"name"`
	Agent    string      `json:"agent,omitempty"`
	Models   []string    `json:"models"`
	Task     string      `json:"task,omitempty"`
	Dir      string      `json:"dir,omitempty"`
	Started  string      `json:"started"`
	Ended    string      `json:"ended,omitempty"`
	Status   string      `json:"status"` // running | ok | error
	Requests int         `json:"requests"`
	Tools    int         `json:"tools"`
	Errors   int         `json:"errors"`
	In       int         `json:"tokens_in"`
	Out      int         `json:"tokens_out"`
	CostUSD  float64     `json:"cost_usd"`
	Steps    []trailStep `json:"steps"`
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func secs(ms int64) string {
	return (time.Duration(ms) * time.Millisecond).Round(100 * time.Millisecond).String()
}

// buildTrail reads the event log once. running reports whether an agent
// session is still going; the newest harness session without a stop is the
// one serving this page.
func buildTrail(evs []events.Event, running func(id string) bool) []trailSession {
	var out []*trailSession
	var hub *trailSession
	agents := map[string]*trailSession{}
	var lastCall *trailStep

	for _, ev := range evs {
		d := ev.Data
		switch ev.Ev {
		case "harness-start":
			if hub != nil && hub.Ended == "" {
				hub.Ended = lastT(hub, ev.T) // stopped without a stop event
			}
			hub = &trailSession{ID: "h-" + ev.T, Kind: "harness", Name: "Harness session", Started: ev.T}
			out = append(out, hub)
		case "harness-stop":
			if hub != nil {
				hub.Ended = ev.T
			}
		case "llm-request":
			if hub == nil {
				hub = &trailSession{ID: "h-" + ev.T, Kind: "harness", Name: "Harness session", Started: ev.T}
				out = append(out, hub)
			}
			st := &trailStep{T: ev.T, Kind: "llm", Status: "running", Call: str(d["call"]), Purpose: str(d["purpose"]),
				Title: str(d["purpose"]), Model: str(d["model"]), Asked: str(d["preview"]),
				reqChars: int(num(d["prompt_chars"])), maxTok: int(num(d["max_tokens"]))}
			st.Trail = []trailNote{{T: ev.T, Label: "Prepared the request", Status: "ok",
				Detail: plural(st.reqChars, "character") + " of prompt and context, up to " + plural(st.maxTok, "reply token")},
				{T: ev.T, Label: "Asked " + st.Model, Status: "running"}}
			hub.Steps = append(hub.Steps, *st)
		case "llm-usage", "llm-error":
			s, i := findCall(out, str(d["call"]))
			if s == nil {
				continue
			}
			st := &s.Steps[i]
			st.Ms = int64(num(d["duration_ms"]))
			st.Trail[1].Detail = "waited " + secs(st.Ms)
			if ev.Ev == "llm-usage" {
				st.Status, st.In, st.Out = "ok", int(num(d["prompt_tokens"])), int(num(d["completion_tokens"]))
				st.Result = plural(int(num(d["reply_chars"])), "character") + " back"
				st.Trail[1].Status = "ok"
				st.Trail = append(st.Trail, trailNote{T: ev.T, Label: "Received the reply", Status: "ok",
					Detail: plural(st.Out, "token") + " out for " + plural(st.In, "token") + " in"})
			} else {
				st.Status, st.Error = "error", clip(str(d["error"]), 300)
				if b, _ := d["cancelled"].(bool); b {
					st.Status = "cancelled"
				}
				st.Trail[1].Status = st.Status
				st.Trail = append(st.Trail, trailNote{T: ev.T, Label: "The call failed", Status: st.Status, Detail: st.Error})
			}
			lastCall = st
		case "cost":
			if lastCall != nil && lastCall.Purpose == str(d["feature"]) {
				lastCall.CostUSD += numf(d["amount"])
			}
		case "explainer-written":
			st := lastCall
			if c := str(d["call"]); c != "" {
				if s, i := findCall(out, c); s != nil {
					st = &s.Steps[i]
				}
			}
			if st != nil && st.Purpose == "explainer" {
				f := str(d["topic"]) + "/" + str(d["file"])
				st.Result = "wrote " + f
				st.Trail = append(st.Trail, trailNote{T: ev.T, Label: "Saved " + f, Status: "ok", Detail: plural(int(num(d["bytes"])), "byte")})
			}
		case "session-start":
			id := str(d["session"])
			s := &trailSession{ID: id, Kind: "agent", Name: str(d["name"]), Agent: str(d["via"]), Task: str(d["task"]), Dir: str(d["dir"]), Started: ev.T}
			if m := str(d["model"]); m != "" {
				s.Models = []string{m}
			}
			if s.Task != "" {
				s.Steps = append(s.Steps, trailStep{T: ev.T, Kind: "prompt", Title: "Task given", Status: "ok", Asked: s.Task})
			}
			agents[id] = s
			out = append(out, s)
		case "session-end":
			if s := agents[str(d["session"])]; s != nil {
				s.Ended = ev.T
				if s.In == 0 && s.Out == 0 { // no per-event tokens: keep the session total
					s.In, s.Out = int(num(d["tokens_in"])), int(num(d["tokens_out"]))
				}
			}
		case "agent-event":
			s := agents[str(d["session"])]
			if s == nil {
				continue
			}
			s.Steps = append(s.Steps, agentStep(ev))
		}
	}
	res := make([]trailSession, 0, len(out))
	for i, s := range out {
		if s.Kind == "harness" && len(s.Steps) == 0 {
			continue // a harness run that asked no model
		}
		models := map[string]bool{}
		for _, m := range s.Models {
			models[m] = true
		}
		var in, outT int
		for _, st := range s.Steps {
			switch st.Kind {
			case "llm":
				s.Requests++
			case "tool":
				s.Tools++
			}
			if st.Status == "error" {
				s.Errors++
			}
			if st.Model != "" {
				models[st.Model] = true
			}
			in, outT = in+st.In, outT+st.Out
			s.CostUSD += st.CostUSD
		}
		if in+outT > 0 {
			s.In, s.Out = in, outT
		}
		s.Models = s.Models[:0]
		for m := range models {
			s.Models = append(s.Models, m)
		}
		sort.Strings(s.Models)
		// A harness session with no stop is the live one only if no later
		// harness session started; an agent one only if tmux still runs it.
		live := s.Ended == "" && ((s.Kind == "harness" && !laterHub(out[i+1:])) || (s.Kind == "agent" && running(s.ID)))
		switch {
		case live:
			s.Status = "running"
		case s.Errors > 0:
			s.Status = "error"
		default:
			s.Status = "ok"
		}
		if s.Ended == "" && !live {
			s.Ended = lastT(s, s.Started)
		}
		if s.Kind == "harness" {
			s.Name = "Harness · " + plural(s.Requests, "model call")
		}
		res = append(res, *s)
	}
	// newest first
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	if len(res) > 100 {
		res = res[:100]
	}
	return res
}

func laterHub(rest []*trailSession) bool {
	for _, s := range rest {
		if s.Kind == "harness" {
			return true
		}
	}
	return false
}

func lastT(s *trailSession, def string) string {
	if n := len(s.Steps); n > 0 {
		st := s.Steps[n-1]
		if t, err := time.Parse(time.RFC3339Nano, st.T); err == nil && st.Ms > 0 && st.Kind != "llm" {
			return t.Add(time.Duration(st.Ms) * time.Millisecond).UTC().Format(time.RFC3339Nano)
		}
		if tr := st.Trail; len(tr) > 0 {
			return tr[len(tr)-1].T
		}
		return st.T
	}
	return def
}

func findCall(out []*trailSession, call string) (*trailSession, int) {
	if call == "" {
		return nil, 0
	}
	for i := len(out) - 1; i >= 0; i-- {
		for j := len(out[i].Steps) - 1; j >= 0; j-- {
			if out[i].Steps[j].Call == call {
				return out[i], j
			}
		}
	}
	return nil, 0
}

func plural(n int, w string) string {
	if n == 1 {
		return "1 " + w
	}
	return grouped(n) + " " + w + "s"
}

// grouped writes 19064 as 19,064.
func grouped(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + grouped(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// agentStep turns one agent-event into a step of its session.
func agentStep(ev events.Event) trailStep {
	d := ev.Data
	st := trailStep{T: ev.T, Status: "ok", Model: str(d["model"]), Ms: int64(num(d["duration_ms"]))}
	switch str(d["event_name"]) {
	case "api_request":
		st.Kind, st.Title = "llm", "model request"
		st.In = int(num(d["input_tokens"]) + num(d["cache_read_tokens"]) + num(d["cache_creation_tokens"]))
		st.Out = int(num(d["output_tokens"]))
		st.CostUSD = numf(d["cost_usd"])
		st.Result = plural(st.Out, "token") + " back"
	case "api_error":
		st.Kind, st.Title, st.Status = "llm", "model request", "error"
		st.Error = clip(str(d["error"]), 300)
		if c := str(d["status_code"]); c != "" {
			st.Error = "HTTP " + c + ": " + st.Error
		}
	case "tool_result":
		st.Kind, st.Title = "tool", "tool · "+str(d["tool_name"])
		if ok, isBool := d["success"].(bool); (isBool && !ok) || str(d["success"]) == "false" {
			st.Status, st.Error = "error", clip(str(d["error"]), 300)
		}
		if st.Status == "ok" {
			st.Result = "succeeded"
		}
	case "tool_decision":
		st.Kind, st.Title = "tool", "permission · "+str(d["tool_name"])
		st.Result = str(d["decision"]) + " (" + str(d["source"]) + ")"
	case "user_prompt":
		st.Kind, st.Title = "prompt", "prompt"
		st.Asked = plural(int(num(d["prompt_length"])), "character") + " typed (the text is not recorded)"
	default:
		st.Kind, st.Title = "tool", str(d["event_name"])
	}
	return st
}

func (rt *Runtime) handleTrail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	evs, err := events.ReadAll(rt.log.Path())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	running := func(id string) bool {
		if rt.sessions == nil {
			return false
		}
		return rt.sessions.running(r.Context(), id)
	}
	w.Header().Set("Content-Type", "application/json")
	list := buildTrail(evs, running)
	for i := range list {
		list[i].Dir = homeRel(list[i].Dir) // shown as ~/…
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"sessions": list})
}

func numf(v any) float64 { f, _ := v.(float64); return f }

// The store and planner summaries count what Trail shows: every agent session in the event log,
// forgotten ones too, and the harness's own model calls. A harness session can run for days, so
// its calls go as runs: consecutive calls for the same purpose (Propose tests, a research plan,
// an explainer), each with its own start, model, tokens and cost.
func init() {
	storesync.TrailSessions = func(evs []events.Event) []*pb.AgentSession {
		var out []*pb.AgentSession
		for _, s := range buildTrail(evs, func(string) bool { return false }) {
			if s.Kind == "harness" {
				out = append(out, harnessRuns(s)...)
				continue
			}
			agent := s.Agent
			if agent == "" {
				agent = "agent" // an older session-start without its agent
			}
			model := ""
			if len(s.Models) > 0 {
				model = s.Models[0]
			}
			out = append(out, &pb.AgentSession{Id: s.ID, Agent: agent, Via: "agent", Model: model, StartedAt: s.Started, EndedAt: s.Ended,
				TokensIn: int64(s.In), TokensOut: int64(s.Out), CostUsd: s.CostUSD, TokensReported: s.In+s.Out > 0})
		}
		return out
	}
}

// harnessRuns splits a harness session's model calls into runs of one purpose each.
func harnessRuns(s trailSession) []*pb.AgentSession {
	var out []*pb.AgentSession
	var cur *pb.AgentSession
	purpose := ""
	for _, st := range s.Steps {
		if st.Kind != "llm" {
			continue
		}
		if cur == nil || st.Purpose != purpose {
			purpose = st.Purpose
			name := "harness"
			if purpose != "" {
				name += " · " + purpose
			}
			cur = &pb.AgentSession{Id: s.ID + "/" + st.Call, Agent: name, Via: "harness", Model: st.Model, StartedAt: st.T}
			out = append(out, cur)
		}
		cur.TokensIn += int64(st.In)
		cur.TokensOut += int64(st.Out)
		cur.CostUsd += st.CostUSD
		cur.TokensReported = cur.TokensIn+cur.TokensOut > 0
		if t, err := time.Parse(time.RFC3339, st.T); err == nil {
			cur.EndedAt = t.Add(time.Duration(st.Ms) * time.Millisecond).UTC().Format(time.RFC3339)
		}
	}
	return out
}
