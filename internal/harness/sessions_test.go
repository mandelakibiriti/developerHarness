package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/devex/harness/internal/events"
)

type fakeTmux struct {
	opts  []string
	calls [][]string
	alive map[string]bool
}

func (f *fakeTmux) run(_ context.Context, args ...string) error {
	if args[0] == "set-option" { // remain-on-exit, checked in its own test
		f.opts = append(f.opts, strings.Join(args, " "))
		return nil
	}
	f.calls = append(f.calls, args)
	switch args[0] {
	case "new-session":
		f.alive["="+args[3]] = true
	case "has-session":
		if !f.alive[args[2]] {
			return os.ErrNotExist
		}
	case "kill-session":
		delete(f.alive, args[2])
	}
	return nil
}

func testSessions(t *testing.T) (*sessionStore, *fakeTmux, *time.Time) {
	t.Helper()
	ft := &fakeTmux{alive: map[string]bool{}}
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	s := newSessionStore("/proj", t.TempDir(), "http://127.0.0.1:4400/otel", func(events.Event) {})
	s.tmux = ft.run
	s.lookPath = func(bin string) string {
		if bin == "claude" || bin == "opencode" {
			return "/bin/" + bin
		}
		return ""
	}
	s.open = func(string) error { return nil }
	s.now = func() time.Time { return now }
	s.exe = "/harness"
	s.locals = nil
	s.ocModels = func(context.Context) ([]string, error) { return []string{"opencode-go/deepseek-v4-pro"}, nil }
	return s, ft, &now
}

// launched reads the launch file tmux was told to run, as session-exec would.
func launched(t *testing.T, call []string) launchSpec {
	t.Helper()
	n := len(call)
	if call[0] != "new-session" || call[n-3] != "/harness" || call[n-2] != "session-exec" {
		t.Fatalf("tmux call %q", call)
	}
	b, err := os.ReadFile(call[n-1])
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(call[n-1]); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("launch file mode %v", fi.Mode())
	}
	var spec launchSpec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func envOf(spec launchSpec, name string) string {
	for _, e := range spec.Env {
		if k, v, _ := strings.Cut(e, "="); k == name {
			return v
		}
	}
	return ""
}

func TestSessionStartsTheAgentWithoutAShellAndTagsItsTelemetry(t *testing.T) {
	s, ft, _ := testSessions(t)
	task := `fix the login test; rm -rf ~ && echo "$(whoami)"`
	x, err := s.start(context.Background(), "claude", "opus", "", task)
	if err != nil {
		t.Fatal(err)
	}
	call := ft.calls[0]
	if strings.Join(call[:6], " ") != "new-session -d -s harness-"+x.ID+" -c /proj" {
		t.Fatalf("tmux call %q", call)
	}
	if strings.Contains(strings.Join(call, " "), task) || strings.Contains(strings.Join(call, " "), x.Key) {
		t.Error("the task or the telemetry key is on tmux's command line")
	}
	spec := launched(t, call)
	// the task is one argument after the agent's own path: an argument list, never a shell line
	if strings.Join(spec.Argv[:3], " ") != "/bin/claude --model opus" || spec.Argv[3] != task || len(spec.Argv) != 4 {
		t.Errorf("argv %q", spec.Argv)
	}
	for name, want := range map[string]string{"HARNESS_SESSION": x.ID, "CLAUDE_CODE_ENABLE_TELEMETRY": "1", "OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4400/otel",
		"OTEL_EXPORTER_OTLP_HEADERS": "x-harness-key=" + x.Key, "OTEL_RESOURCE_ATTRIBUTES": "harness.session=" + x.ID} {
		if envOf(spec, name) != want {
			t.Errorf("%s = %q", name, envOf(spec, name))
		}
	}
	if x.Name != "fix the login test;" || len(x.Key) != 32 || x.Via != "Claude Code" || x.Model != "opus" {
		t.Errorf("session %+v", x)
	}
	// OpenCode with a chosen model: its minimal screen, which takes --model; no OpenTelemetry
	y, err := s.start(context.Background(), "opencode", "opencode-go/deepseek-v4-pro", "Docs", "write the README")
	if err != nil {
		t.Fatal(err)
	}
	spec = launched(t, ft.calls[1])
	if strings.Join(spec.Argv, " ") != "/bin/opencode mini --standalone --model opencode-go/deepseek-v4-pro --prompt write the README" || envOf(spec, "OPENCODE_CONFIG_CONTENT") != "" ||
		envOf(spec, "OTEL_EXPORTER_OTLP_ENDPOINT") != "" || y.Tokens.Reported {
		t.Errorf("opencode spec %+v", spec)
	}
	for _, bad := range [][2]string{{"codex", ""}, {"sh", ""}, {"../claude", ""}, {"claude:x", ""}, {"claude", "--dangerously-skip-permissions"}, {"claude", "a b"}, {"key:nvidia", "m"}, {"local:ollama", "m"}} {
		if _, err := s.start(context.Background(), bad[0], bad[1], "", "x"); err == nil {
			t.Errorf("source %q model %q started", bad[0], bad[1])
		}
	}
}

func TestSessionsCanUseASettingsKeyOrALocalModel(t *testing.T) {
	s, ft, _ := testSessions(t)
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"data":[{"id":"qwen3-coder:30b"},{"id":"llama3.3"}]}`))
	}))
	defer local.Close()
	s.locals = []localServer{{ID: "ollama", Label: "Ollama", BaseURL: local.URL + "/v1"}, {ID: "lmstudio", Label: "LM Studio", BaseURL: "http://127.0.0.1:1/v1"}}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer nv-secret" {
			http.Error(w, "no", 401)
			return
		}
		w.Write([]byte(`{"data":[{"id":"meta/llama-3.3-70b-instruct"},{"id":"bigcode/starcoder2-15b"}]}`))
	}))
	defer provider.Close()
	s.keys = func() []providerKey {
		return []providerKey{
			{ID: "claude", Label: "Claude (Anthropic)", BaseURL: provider.URL, Key: "sk-ant-secret", Catalog: []string{"claude-sonnet-5-5"}},
			{ID: "nvidia", Label: "NVIDIA NIM", BaseURL: provider.URL, Key: "nv-secret", Model: "bigcode/starcoder2-15b"},
		}
	}
	ctx := context.Background()
	got := map[string]sessionSource{}
	for _, src := range s.sources(ctx) {
		got[src.ID] = src
	}
	if got["claude"].Kind != "agent" || got["key:claude"].Agent != "claude" || got["key:nvidia"].Agent != "opencode" ||
		!got["local:ollama"].Available || got["local:lmstudio"].ID != "" || len(got) != 5 {
		t.Fatalf("sources %+v", got)
	}
	b, _ := json.Marshal(s.sources(ctx))
	if strings.Contains(string(b), "secret") {
		t.Error("a key is in the sources the page sees")
	}
	// the provider's own model list, with the model chosen in Settings first
	if m, _, err := s.models(ctx, "key:nvidia"); err != nil || len(m) != 2 || m[0].ID != "bigcode/starcoder2-15b" {
		t.Errorf("nvidia models %+v %v", m, err)
	}
	if m, note, _ := s.models(ctx, "key:claude"); len(m) != 1 || m[0].ID != "claude-sonnet-5-5" || note == "" {
		t.Errorf("fallback to the catalog: %+v %q", m, note)
	}
	if m, _, _ := s.models(ctx, "local:ollama"); len(m) != 2 || m[0].ID != "qwen3-coder:30b" {
		t.Errorf("local models %+v", m)
	}

	// an Anthropic key runs Claude Code with the key in its environment only
	if _, err := s.start(ctx, "key:claude", "claude-sonnet-5-5", "", "task"); err != nil {
		t.Fatal(err)
	}
	spec := launched(t, ft.calls[0])
	if envOf(spec, "ANTHROPIC_API_KEY") != "sk-ant-secret" || strings.Contains(strings.Join(spec.Argv, " "), "secret") || spec.Argv[0] != "/bin/claude" {
		t.Errorf("claude key spec %+v", spec)
	}
	// another provider's key runs OpenCode with an OpenAI-compatible provider that reads the key from the environment
	x, err := s.start(ctx, "key:nvidia", "meta/llama-3.3-70b-instruct", "", "task")
	if err != nil {
		t.Fatal(err)
	}
	spec = launched(t, ft.calls[1])
	if strings.Join(spec.Argv[:5], " ") != "/bin/opencode mini --standalone --model harness/meta/llama-3.3-70b-instruct" {
		t.Errorf("nvidia argv %q", spec.Argv)
	}
	var cfg struct {
		Model    string
		Provider map[string]struct {
			NPM     string `json:"npm"`
			Options struct{ BaseURL, APIKey string }
		}
	}
	if err := json.Unmarshal([]byte(envOf(spec, "OPENCODE_CONFIG_CONTENT")), &cfg); err != nil {
		t.Fatal(err)
	}
	h := cfg.Provider["harness"]
	if cfg.Model != "harness/meta/llama-3.3-70b-instruct" || h.NPM != "@ai-sdk/openai-compatible" || h.Options.BaseURL != provider.URL ||
		h.Options.APIKey != "{env:HARNESS_PROVIDER_KEY}" || envOf(spec, "HARNESS_PROVIDER_KEY") != "nv-secret" || x.Via != "NVIDIA NIM key" {
		t.Errorf("nvidia spec %+v cfg %+v", spec, cfg)
	}
	// a local model runs OpenCode against the local server
	if _, err := s.start(ctx, "local:ollama", "qwen3-coder:30b", "", ""); err != nil {
		t.Fatal(err)
	}
	spec = launched(t, ft.calls[2])
	if !strings.Contains(envOf(spec, "OPENCODE_CONFIG_CONTENT"), local.URL+"/v1") || strings.Contains(strings.Join(spec.Argv, " "), "--prompt") {
		t.Errorf("local spec %+v", spec)
	}
	// keys are never in sessions.json or the page's view
	saved, _ := os.ReadFile(s.path)
	view, _ := json.Marshal(s.views(ctx))
	if strings.Contains(string(saved), "secret") || strings.Contains(string(view), "secret") {
		t.Error("a key was saved with the sessions or sent to the page")
	}
}

func TestSessionExecReadsTheLaunchFileOnce(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "launch")
	os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, "x.json")
	os.WriteFile(p, []byte(`{"argv":["relative/agent"],"env":["K=v"]}`), 0o600)
	if err := LaunchSession(p); err == nil || !strings.Contains(err.Error(), "bad launch file") {
		t.Errorf("relative agent path: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("the launch file was left on disk")
	}
	other := filepath.Join(t.TempDir(), "x.json")
	os.WriteFile(other, []byte(`{"argv":["/bin/true"]}`), 0o600)
	if err := LaunchSession(other); err == nil {
		t.Error("ran a file outside a launch folder")
	}
}

func TestSessionStatesStopAndForget(t *testing.T) {
	s, _, now := testSessions(t)
	x, _ := s.start(context.Background(), "claude", "", "A", "")
	if v := s.views(context.Background()); len(v) != 1 || v[0].State != "live" || v[0].Attach != "tmux attach -t '=harness-"+x.ID+"'" {
		t.Fatalf("new session: %+v", v)
	}
	*now = now.Add(5 * time.Minute)
	if v := s.views(context.Background()); v[0].State != "idle" {
		t.Errorf("quiet session: %s", v[0].State)
	}
	if err := s.forget(context.Background(), x.ID); err == nil {
		t.Error("a running session was forgotten")
	}
	if err := s.stop(context.Background(), x.ID); err != nil {
		t.Fatal(err)
	}
	// removing right after stopping works before any list has noticed the end
	y, _ := s.start(context.Background(), "claude", "", "B", "")
	s.stop(context.Background(), y.ID)
	if err := s.forget(context.Background(), y.ID); err != nil {
		t.Errorf("remove right after stop: %v", err)
	}
	if v := s.views(context.Background()); v[0].State != "ended" || v[0].Ended.IsZero() {
		t.Errorf("stopped session: %+v", v[0])
	}
	if err := s.attach(x.ID); err == nil {
		t.Error("opened an ended session")
	}
	if err := s.forget(context.Background(), x.ID); err != nil || len(s.views(context.Background())) != 0 {
		t.Errorf("forget: %v", err)
	}
}

func otlp(session, temporality string, points ...string) string {
	return `{"resourceMetrics":[{"resource":{"attributes":[{"key":"harness.session","value":{"stringValue":"` + session + `"}}]},
	"scopeMetrics":[{"metrics":[{"name":"claude_code.token.usage","sum":{"aggregationTemporality":` + temporality + `,"dataPoints":[` + strings.Join(points, ",") + `]}},
	{"name":"claude_code.cost.usage","sum":{"aggregationTemporality":` + temporality + `,"dataPoints":[{"asDouble":0.25,"attributes":[]}]}}]}]}]}`
}

func point(kind, v string) string {
	return `{"asInt":"` + v + `","attributes":[{"key":"type","value":{"stringValue":"` + kind + `"}},{"key":"model","value":{"stringValue":"m"}}]}`
}

func TestTelemetryCountsTokensPerSession(t *testing.T) {
	s, _, _ := testSessions(t)
	rt := &Runtime{sessions: s}
	x, _ := s.start(context.Background(), "claude", "", "A", "")
	post := func(body, key, origin string) int {
		req := httptest.NewRequest("POST", "/otel/v1/metrics", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-harness-key", key)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		rt.handleOTLPMetrics(rec, req)
		return rec.Code
	}
	// delta exports add up
	for i := 0; i < 2; i++ {
		if code := post(otlp(x.ID, "1", point("input", "100"), point("output", "40"), point("cacheRead", "7")), x.Key, ""); code != 200 {
			t.Fatalf("export: %d", code)
		}
	}
	if tk := s.views(context.Background())[0].Tokens; tk.In != 200 || tk.Out != 80 || tk.CacheRead != 14 || tk.CostUSD != 0.5 || tk.LastAt.IsZero() {
		t.Errorf("delta totals %+v", tk)
	}
	// cumulative exports keep the latest value of each series, on top of the deltas
	post(otlp(x.ID, "2", point("input", "50")), x.Key, "")
	post(otlp(x.ID, "2", point("input", "70")), x.Key, "")
	if tk := s.views(context.Background())[0].Tokens; tk.In != 270 {
		t.Errorf("cumulative: in=%d", tk.In)
	}
	if post(otlp(x.ID, "1", point("input", "1")), "wrong", "") != http.StatusUnauthorized ||
		post(otlp("nosuch", "1", point("input", "1")), x.Key, "") != http.StatusUnauthorized ||
		post(otlp(x.ID, "1", point("input", "1")), x.Key, "http://evil.test") != http.StatusUnsupportedMediaType ||
		post(`{"resourceMetrics":[]}`, "", "") != http.StatusUnauthorized {
		t.Error("an export without the session's key, or from a page, was counted")
	}
	// the totals and the series survive a restart; the key never reaches the page
	again := newSessionStore("/proj", filepath.Dir(s.path), s.endpoint, func(events.Event) {})
	again.tmux, again.lookPath, again.now = s.tmux, s.lookPath, s.now
	if tk := again.views(context.Background())[0].Tokens; tk.In != 270 || tk.Out != 80 {
		t.Errorf("after restart: %+v", tk)
	}
	b, _ := json.Marshal(again.views(context.Background()))
	if strings.Contains(string(b), x.Key) {
		t.Error("the telemetry key is in the page's view")
	}
	if fi, err := os.Stat(s.path); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("sessions.json mode: %v %v", fi.Mode(), err)
	}
}

func TestSessionsEndpoint(t *testing.T) {
	s, _, _ := testSessions(t)
	rt := &Runtime{sessions: s}
	call := func(method, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/sessions", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.handleSessions(rec, req)
		return rec
	}
	if rec := call("POST", `{"action":"start","source":"claude","task":"hello"}`); rec.Code != 200 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Sessions []sessionView       `json:"sessions"`
		Agents   []map[string]string `json:"agents"`
	}
	if err := json.Unmarshal(call("GET", "").Body.Bytes(), &got); err != nil || len(got.Sessions) != 1 {
		t.Fatalf("list: %v %+v", err, got)
	}
	if rec := call("POST", `{"action":"stop","id":"nosuch"}`); rec.Code != http.StatusNotFound {
		t.Errorf("stop unknown: %d", rec.Code)
	}
	if rec := call("POST", `{"action":"run","id":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", rec.Code)
	}
}

func TestAnExitedAgentEndsButKeepsItsWindow(t *testing.T) {
	s, ft, _ := testSessions(t)
	dead := map[string]bool{}
	s.paneDead = func(_ context.Context, name string) bool { return dead[name] }
	x, _ := s.start(context.Background(), "claude", "", "A", "")
	if len(ft.opts) != 1 || ft.opts[0] != "set-option -t =harness-"+x.ID+" remain-on-exit on" {
		t.Fatalf("options %q", ft.opts)
	}
	dead[tmuxName(x.ID)] = true
	if v := s.views(context.Background()); v[0].State != "ended" {
		t.Fatalf("exited agent: %s", v[0].State)
	}
	opened := ""
	s.open = func(a string) error { opened = a; return nil }
	if err := s.attach(x.ID); err != nil || opened != attachCmd(x.ID) {
		t.Errorf("attach to read why it exited: %v %q", err, opened)
	}
	if err := s.forget(context.Background(), x.ID); err != nil || ft.alive["="+tmuxName(x.ID)] {
		t.Errorf("forget: %v, window still there: %v", err, ft.alive)
	}
}
