package harness

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devex/harness/internal/events"
)

// Agent sessions: each one is an agent CLI running in its own tmux session,
// started by the harness, shown as a chip in the top bar. The harness keeps
// only pointers (sessions.json); the agent keeps its own state. Claude Code
// reports its token use to this harness over OpenTelemetry (OTLP/HTTP JSON),
// tagged with the session, so every chip shows what its session spent.

// sessionAgent is how the harness starts one coding agent.
type sessionAgent struct {
	ID, Name, Bin string
	Prompt        bool // takes the task as its first argument
	Telemetry     bool // reports tokens over OpenTelemetry
}

var sessionAgents = []sessionAgent{
	{ID: "claude", Name: "Claude Code", Bin: "claude", Prompt: true, Telemetry: true},
	{ID: "codex", Name: "Codex", Bin: "codex", Prompt: true},
	{ID: "opencode", Name: "OpenCode", Bin: "opencode"},
	{ID: "gemini", Name: "Gemini CLI", Bin: "gemini"},
	{ID: "goose", Name: "Goose", Bin: "goose"},
}

// TokenCount is what a session spent, as its agent reported it.
type TokenCount struct {
	In         int64     `json:"in"`
	Out        int64     `json:"out"`
	CacheRead  int64     `json:"cache_read"`
	CacheWrite int64     `json:"cache_write"`
	CostUSD    float64   `json:"cost_usd"`
	Reported   bool      `json:"reported"` // false: this agent does not report tokens
	LastAt     time.Time `json:"last_at,omitzero"`
}

// Session is one agent session. Key authenticates its telemetry and never
// leaves this machine or reaches the page.
type Session struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Agent   string     `json:"agent"`
	Source  string     `json:"source,omitempty"` // what it runs with: an agent, key:<provider> or local:<server>
	Via     string     `json:"via,omitempty"`    // the source's label
	Model   string     `json:"model,omitempty"`  // "" is the agent's default
	Task    string     `json:"task"`
	Started time.Time  `json:"started"`
	Ended   time.Time  `json:"ended,omitzero"`
	Tokens  TokenCount `json:"tokens"`
	Key     string     `json:"key"`
	// Cumulative series (metric|attributes -> last value); delta points are
	// added to Tokens directly.
	Series map[string]float64 `json:"series,omitempty"`
	base   TokenCount         // Tokens without the cumulative series
}

// sessionView is what the page sees.
type sessionView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Agent     string     `json:"agent"`
	AgentName string     `json:"agent_name"`
	Via       string     `json:"via"`
	Model     string     `json:"model"`
	Task      string     `json:"task"`
	Started   time.Time  `json:"started"`
	Ended     time.Time  `json:"ended,omitzero"`
	State     string     `json:"state"` // live, idle or ended
	Tokens    TokenCount `json:"tokens"`
	Attach    string     `json:"attach"` // the command that opens it in any terminal
}

type sessionStore struct {
	mu       sync.Mutex
	path     string
	root     string
	endpoint string // OTLP base URL of this harness, e.g. http://127.0.0.1:4400/otel
	list     []*Session
	tmux     func(ctx context.Context, args ...string) error
	// paneDead reports an agent that exited: its window is kept (remain-on-exit)
	// so the reason stays readable on attach. nil: never dead.
	paneDead func(ctx context.Context, name string) bool
	lookPath func(string) string
	open     func(attach string) error
	keys     func() []providerKey // keys saved in Settings
	locals   []localServer
	httpc    *http.Client
	ocModels func(ctx context.Context) ([]string, error)
	exe      string // this harness binary, which runs session-exec
	now      func() time.Time
	log      func(events.Event)
	dirty    bool
}

func newSessionStore(root, stateDir, endpoint string, log func(events.Event)) *sessionStore {
	s := &sessionStore{path: filepath.Join(stateDir, "sessions.json"), root: root, endpoint: endpoint,
		tmux: runTmux, paneDead: tmuxPaneDead, lookPath: lookAgent, open: openTerminal, now: time.Now, log: log,
		keys: func() []providerKey { return nil }, locals: localServers, httpc: &http.Client{Timeout: 10 * time.Second}}
	oc := &ocCache{}
	s.ocModels = func(ctx context.Context) ([]string, error) { return oc.get(ctx, s.lookPath("opencode")) }
	s.exe, _ = os.Executable()
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.list) // unreadable: start with none
	}
	for _, x := range s.list {
		x.base = subtractSeries(x.Tokens, x.Series) // Tokens was saved with the series included
	}
	return s
}

func tmuxName(id string) string { return "harness-" + id }

// attachCmd is the command to attach to a session. The target is quoted:
// zsh expands a word starting with = to a program's path ("not found").
func attachCmd(id string) string { return "tmux attach -t '=" + tmuxName(id) + "'" }

func tmuxPaneDead(ctx context.Context, name string) bool {
	tmux := tmuxPath()
	if tmux == "" {
		return false
	}
	out, err := exec.CommandContext(ctx, tmux, "list-panes", "-t", "="+name, "-F", "#{pane_dead}").Output()
	return err == nil && strings.TrimSpace(string(out)) == "1"
}

func tmuxPath() string {
	if p, err := exec.LookPath("tmux"); err == nil {
		return p
	}
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"} {
		if p := filepath.Join(d, "tmux"); executableFile(p) {
			return p
		}
	}
	return ""
}

func runTmux(ctx context.Context, args ...string) error {
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"} {
			if p := filepath.Join(d, "tmux"); executableFile(p) {
				tmux, err = p, nil
				break
			}
		}
	}
	if err != nil {
		return errors.New("tmux is not installed (brew install tmux)")
	}
	out, err := exec.CommandContext(ctx, tmux, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("tmux %s: %v %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

func executableFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// lookAgent finds an agent's command on PATH or in the usual install folders.
func lookAgent(bin string) string {
	if p, err := exec.LookPath(bin); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local/bin"), filepath.Join(home, ".npm-global/bin"), filepath.Join(home, ".bun/bin")} {
		if p := filepath.Join(d, bin); executableFile(p) {
			return p
		}
	}
	return ""
}

// openTerminal opens macOS Terminal attached to the session.
func openTerminal(attach string) error {
	if runtime.GOOS != "darwin" {
		return errors.New("copy the attach command into your terminal")
	}
	script := fmt.Sprintf(`tell application "Terminal" to do script %q`, attach)
	if err := exec.Command("osascript", "-e", script, "-e", `tell application "Terminal" to activate`).Run(); err != nil {
		return fmt.Errorf("open Terminal: %w", err)
	}
	return nil
}

func newID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // no randomness: refuse rather than reuse ids or keys
	}
	return hex.EncodeToString(b)
}

func agentByID(id string) (sessionAgent, bool) {
	for _, a := range sessionAgents {
		if a.ID == id {
			return a, true
		}
	}
	return sessionAgent{}, false
}

var errUnknownSession = errors.New("unknown session")

// start runs a session in a new tmux session in the project folder. tmux
// runs `harness session-exec <file>`, which starts the agent from a launch
// file only this user can read: keys and the task never sit on a command line.
func (s *sessionStore) start(ctx context.Context, source, model, name, task string) (*Session, error) {
	return s.startIn(ctx, source, model, name, task, "")
}

// startIn is start in another folder than the project, e.g. a knowledge
// domain whose skills the agent should use. The caller checks dir.
func (s *sessionStore) startIn(ctx context.Context, source, model, name, task, dir string) (*Session, error) {
	task = strings.TrimSpace(task)
	name = strings.TrimSpace(name)
	if dir == "" {
		dir = s.root
	}
	if len(task) > 8000 || len(name) > 60 {
		return nil, errors.New("the name or task is too long")
	}
	x := &Session{ID: newID(4), Source: source, Model: strings.TrimSpace(model), Task: task, Started: s.now().UTC(), Key: newID(16)}
	spec, a, via, err := s.plan(x)
	if err != nil {
		return nil, err
	}
	if s.exe == "" {
		return nil, errors.New("cannot find the harness binary to start the session")
	}
	x.Agent, x.Via, x.Tokens = a.ID, via, TokenCount{Reported: a.Telemetry}
	x.base = x.Tokens
	if name == "" {
		name = firstWords(task, 4)
	}
	if name == "" {
		name = a.Name
	}
	x.Name = name
	file, err := s.writeLaunch(x.ID, spec)
	if err != nil {
		return nil, err
	}
	if err := s.tmux(ctx, "new-session", "-d", "-s", tmuxName(x.ID), "-c", dir, s.exe, "session-exec", file); err != nil {
		_ = os.Remove(file)
		return nil, err
	}
	_ = s.tmux(ctx, "set-option", "-t", "="+tmuxName(x.ID), "remain-on-exit", "on") // best effort: keep why it exited
	s.mu.Lock()
	s.list = append(s.list, x)
	s.saveLocked()
	s.mu.Unlock()
	s.log(events.Event{Ev: "session-start", Data: map[string]any{"session": x.ID, "agent": x.Agent, "via": x.Via, "model": x.Model, "name": x.Name,
		"task": clip(task, 300), "dir": dir}})
	return x, nil
}

func firstWords(s string, n int) string {
	f := strings.Fields(s)
	if len(f) > n {
		f = f[:n]
	}
	out := strings.Join(f, " ")
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func (s *sessionStore) find(id string) (*Session, bool) {
	for _, x := range s.list {
		if x.ID == id {
			return x, true
		}
	}
	return nil, false
}

// views lists the sessions, newest first, checking which are still running.
func (s *sessionStore) views(ctx context.Context) []sessionView {
	s.mu.Lock()
	list := append([]*Session(nil), s.list...)
	s.mu.Unlock()
	alive := map[string]bool{}
	for _, x := range list {
		if x.Ended.IsZero() {
			alive[x.ID] = s.running(ctx, x.ID)
		}
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sessionView, 0, len(list))
	for _, x := range list {
		if x.Ended.IsZero() && !alive[x.ID] {
			x.Ended = now.UTC()
			s.dirty = true
			s.log(events.Event{Ev: "session-end", Data: map[string]any{"session": x.ID, "tokens_in": x.Tokens.In, "tokens_out": x.Tokens.Out}})
		}
		state := "ended"
		if x.Ended.IsZero() {
			state = "idle"
			if now.Sub(x.Started) < 2*time.Minute || (!x.Tokens.LastAt.IsZero() && now.Sub(x.Tokens.LastAt) < 2*time.Minute) {
				state = "live"
			}
		}
		a, _ := agentByID(x.Agent)
		out = append(out, sessionView{ID: x.ID, Name: x.Name, Agent: x.Agent, AgentName: a.Name, Via: x.Via, Model: x.Model, Task: x.Task,
			Started: x.Started, Ended: x.Ended, State: state, Tokens: x.Tokens, Attach: attachCmd(x.ID)})
	}
	if s.dirty {
		s.saveLocked()
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

// running: the tmux session is there and its agent has not exited.
func (s *sessionStore) running(ctx context.Context, id string) bool {
	if s.tmux(ctx, "has-session", "-t", "="+tmuxName(id)) != nil {
		return false
	}
	return s.paneDead == nil || !s.paneDead(ctx, tmuxName(id))
}

func (s *sessionStore) stop(ctx context.Context, id string) error {
	s.mu.Lock()
	x, ok := s.find(id)
	s.mu.Unlock()
	if !ok {
		return errUnknownSession
	}
	if err := s.tmux(ctx, "kill-session", "-t", "="+tmuxName(x.ID)); err != nil && x.Ended.IsZero() {
		return err
	}
	return nil
}

// forget removes an ended session from the list. A session whose tmux
// session is gone has ended, even if no list has noticed yet.
func (s *sessionStore) forget(ctx context.Context, id string) error {
	running := s.running(ctx, id)
	if !running {
		_ = s.tmux(ctx, "kill-session", "-t", "="+tmuxName(id)) // the window kept after the agent exited
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.list {
		if x.ID == id {
			if running {
				return errors.New("stop the session first")
			}
			s.list = append(s.list[:i], s.list[i+1:]...)
			s.saveLocked()
			return nil
		}
	}
	return errUnknownSession
}

func (s *sessionStore) attach(id string) error {
	s.mu.Lock()
	x, ok := s.find(id)
	s.mu.Unlock()
	if !ok {
		return errUnknownSession
	}
	if !x.Ended.IsZero() && s.tmux(context.Background(), "has-session", "-t", "="+tmuxName(x.ID)) != nil {
		return errors.New("the session has ended")
	}
	return s.open(attachCmd(x.ID)) // an ended one still shows the agent's last output
}

func (s *sessionStore) saveLocked() {
	s.dirty = false
	b, err := json.MarshalIndent(s.list, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err == nil {
		_ = os.WriteFile(s.path, b, 0o600) // holds telemetry keys: owner only
	}
}

// --- OpenTelemetry metrics (OTLP/HTTP JSON) ---

type otlpValue struct {
	StringValue *string `json:"stringValue"`
}
type otlpAttr struct {
	Key   string    `json:"key"`
	Value otlpValue `json:"value"`
}
type otlpPoint struct {
	Attributes []otlpAttr `json:"attributes"`
	AsDouble   *float64   `json:"asDouble"`
	AsInt      any        `json:"asInt"` // a string in proto JSON; accept a number too
}
type otlpMetrics struct {
	ResourceMetrics []struct {
		Resource struct {
			Attributes []otlpAttr `json:"attributes"`
		} `json:"resource"`
		ScopeMetrics []struct {
			Metrics []struct {
				Name string `json:"name"`
				Sum  *struct {
					DataPoints             []otlpPoint `json:"dataPoints"`
					AggregationTemporality int         `json:"aggregationTemporality"` // 1 delta, 2 cumulative
				} `json:"sum"`
			} `json:"metrics"`
		} `json:"scopeMetrics"`
	} `json:"resourceMetrics"`
}

func attr(list []otlpAttr, key string) string {
	for _, a := range list {
		if a.Key == key && a.Value.StringValue != nil {
			return *a.Value.StringValue
		}
	}
	return ""
}

func (p otlpPoint) value() float64 {
	if p.AsDouble != nil {
		return *p.AsDouble
	}
	switch v := p.AsInt.(type) {
	case string:
		var f float64
		_, _ = fmt.Sscan(v, &f)
		return f
	case float64:
		return v
	}
	return 0
}

// record adds one export to its session. key must be that session's key.
func (s *sessionStore) record(key string, m otlpMetrics) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := false
	for _, x := range s.list {
		known = known || (key != "" && subtle.ConstantTimeCompare([]byte(x.Key), []byte(key)) == 1)
	}
	if !known {
		return errUnknownSession
	}
	changed := false
	for _, rm := range m.ResourceMetrics {
		x, ok := s.find(attr(rm.Resource.Attributes, "harness.session"))
		if !ok || subtle.ConstantTimeCompare([]byte(x.Key), []byte(key)) != 1 {
			return errUnknownSession
		}
		for _, sm := range rm.ScopeMetrics {
			for _, met := range sm.Metrics {
				if met.Sum == nil || (met.Name != "claude_code.token.usage" && met.Name != "claude_code.cost.usage") {
					continue
				}
				for _, p := range met.Sum.DataPoints {
					kind := attr(p.Attributes, "type")
					if met.Name == "claude_code.cost.usage" {
						kind = "cost"
					}
					if met.Sum.AggregationTemporality == 2 { // cumulative: keep the last value of each series
						if x.Series == nil {
							x.Series = map[string]float64{}
						}
						x.Series[kind+"|"+seriesKey(p.Attributes)] = p.value()
					} else {
						addTokens(&x.base, kind, p.value())
					}
					changed = true
				}
			}
		}
		if changed {
			x.Tokens = addSeries(x.base, x.Series)
			x.Tokens.LastAt = s.now().UTC()
		}
	}
	if changed {
		s.saveLocked()
	}
	return nil
}

func seriesKey(attrs []otlpAttr) string {
	parts := make([]string, 0, len(attrs))
	for _, a := range attrs {
		if a.Value.StringValue != nil {
			parts = append(parts, a.Key+"="+*a.Value.StringValue)
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

func addTokens(t *TokenCount, kind string, v float64) {
	switch kind {
	case "input":
		t.In += int64(v)
	case "output":
		t.Out += int64(v)
	case "cacheRead":
		t.CacheRead += int64(v)
	case "cacheCreation":
		t.CacheWrite += int64(v)
	case "cost":
		t.CostUSD += v
	}
}

func addSeries(base TokenCount, series map[string]float64) TokenCount {
	t := base
	for k, v := range series {
		kind, _, _ := strings.Cut(k, "|")
		addTokens(&t, kind, v)
	}
	return t
}

func subtractSeries(total TokenCount, series map[string]float64) TokenCount {
	t := total
	for k, v := range series {
		kind, _, _ := strings.Cut(k, "|")
		addTokens(&t, kind, -v)
	}
	return t
}

// --- HTTP ---

func (rt *Runtime) handleSessions(w http.ResponseWriter, r *http.Request) {
	s := rt.sessions
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(map[string]any{"sessions": s.views(r.Context()), "history": rt.sessionHistory()})
		return
	}
	if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "post JSON", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action, ID, Source, Model, Name, Task, Dir string
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	var err error
	switch req.Action {
	case "start":
		var x *Session
		dir := ""
		if req.Dir != "" {
			if dir, err = resolveWorkdir(req.Dir, rt.workDir(), rt.root); err != nil {
				break
			}
		}
		if x, err = s.startIn(ctx, req.Source, req.Model, req.Name, req.Task, dir); err == nil {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": x.ID})
			return
		}
	case "stop":
		err = s.stop(ctx, req.ID)
	case "open":
		err = s.attach(req.ID)
	case "forget":
		err = s.forget(ctx, req.ID)
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, errUnknownSession) {
			code = http.StatusNotFound
		}
		http.Error(w, err.Error(), code)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// handleSessionOptions answers the New session dialog: what a session can
// run with, and the models a source offers (?source=...).
func (rt *Runtime) handleSessionOptions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	src := r.URL.Query().Get("source")
	if src == "" {
		_ = json.NewEncoder(w).Encode(map[string]any{"sources": rt.sessions.sources(r.Context())})
		return
	}
	models, note, err := rt.sessions.models(r.Context(), src)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"models": models, "note": note})
}

// handleOTLPMetrics receives Claude Code's metrics for the sessions this
// harness started. Each export carries its session's key; a browser cannot
// send it (no CORS, and the key is never shown).
func (rt *Runtime) handleOTLPMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "post", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Origin") != "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "OTLP/HTTP JSON only", http.StatusUnsupportedMediaType)
		return
	}
	var m otlpMetrics
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&m); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if err := rt.sessions.record(r.Header.Get("x-harness-key"), m); err != nil {
		http.Error(w, "unknown session or key", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte("{}"))
}

type sessionRun struct {
	ID      string `json:"id"`
	Started string `json:"started"`
	Tokens  int    `json:"tokens"`
}

// sessionHistory is every session the event log saw start, forgotten ones
// too, so Overview's activity does not lose them.
func (rt *Runtime) sessionHistory() []sessionRun {
	out := []sessionRun{}
	if rt.log == nil {
		return out
	}
	evs, err := events.ReadAll(rt.log.Path())
	if err != nil {
		return out
	}
	at := map[string]int{}
	for _, ev := range evs {
		id := str(ev.Data["session"])
		switch ev.Ev {
		case "session-start":
			at[id] = len(out)
			out = append(out, sessionRun{ID: id, Started: ev.T})
		case "session-end":
			if i, ok := at[id]; ok {
				out[i].Tokens = int(num(ev.Data["tokens_in"]) + num(ev.Data["tokens_out"]))
			}
		}
	}
	return out
}
