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
	calls [][]string
	alive map[string]bool
}

func (f *fakeTmux) run(_ context.Context, args ...string) error {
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
	return s, ft, &now
}

func TestSessionStartsTheAgentWithoutAShellAndTagsItsTelemetry(t *testing.T) {
	s, ft, _ := testSessions(t)
	task := `fix the login test; rm -rf ~ && echo "$(whoami)"`
	x, err := s.start(context.Background(), "claude", "", task)
	if err != nil {
		t.Fatal(err)
	}
	argv := ft.calls[0]
	if strings.Join(argv[:6], " ") != "new-session -d -s harness-"+x.ID+" -c /proj" || argv[6] != "env" {
		t.Fatalf("argv %q", argv)
	}
	// the task is one argument after the agent's own path: tmux runs a list, never a shell line
	if argv[len(argv)-2] != "/bin/claude" || argv[len(argv)-1] != task {
		t.Errorf("agent and task: %q", argv[len(argv)-2:])
	}
	joined := strings.Join(argv, "\n")
	for _, want := range []string{"HARNESS_SESSION=" + x.ID, "CLAUDE_CODE_ENABLE_TELEMETRY=1", "OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4400/otel",
		"OTEL_EXPORTER_OTLP_HEADERS=x-harness-key=" + x.Key, "OTEL_RESOURCE_ATTRIBUTES=harness.session=" + x.ID} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q", want)
		}
	}
	if x.Name != "fix the login test;" || len(x.Key) != 32 {
		t.Errorf("name %q key %d", x.Name, len(x.Key))
	}
	// an agent without telemetry gets no OpenTelemetry settings and no prompt argument
	y, err := s.start(context.Background(), "opencode", "Docs", "write the README")
	if err != nil {
		t.Fatal(err)
	}
	if a := strings.Join(ft.calls[1], " "); strings.Contains(a, "OTEL_") || strings.HasSuffix(a, "write the README") || y.Tokens.Reported {
		t.Errorf("opencode argv %q", a)
	}
	for _, bad := range []string{"codex", "sh", "../claude"} {
		if _, err := s.start(context.Background(), bad, "", "x"); err == nil {
			t.Errorf("agent %q started", bad)
		}
	}
}

func TestSessionStatesStopAndForget(t *testing.T) {
	s, _, now := testSessions(t)
	x, _ := s.start(context.Background(), "claude", "A", "")
	if v := s.views(context.Background()); len(v) != 1 || v[0].State != "live" || v[0].Attach != "tmux attach -t =harness-"+x.ID {
		t.Fatalf("new session: %+v", v)
	}
	*now = now.Add(5 * time.Minute)
	if v := s.views(context.Background()); v[0].State != "idle" {
		t.Errorf("quiet session: %s", v[0].State)
	}
	if err := s.forget(x.ID); err == nil {
		t.Error("a running session was forgotten")
	}
	if err := s.stop(context.Background(), x.ID); err != nil {
		t.Fatal(err)
	}
	if v := s.views(context.Background()); v[0].State != "ended" || v[0].Ended.IsZero() {
		t.Errorf("stopped session: %+v", v[0])
	}
	if err := s.attach(x.ID); err == nil {
		t.Error("opened an ended session")
	}
	if err := s.forget(x.ID); err != nil || len(s.views(context.Background())) != 0 {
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
	x, _ := s.start(context.Background(), "claude", "A", "")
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
	if rec := call("POST", `{"action":"start","agent":"claude","task":"hello"}`); rec.Code != 200 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Sessions []sessionView       `json:"sessions"`
		Agents   []map[string]string `json:"agents"`
	}
	if err := json.Unmarshal(call("GET", "").Body.Bytes(), &got); err != nil || len(got.Sessions) != 1 || len(got.Agents) != 2 {
		t.Fatalf("list: %v %+v", err, got)
	}
	if rec := call("POST", `{"action":"stop","id":"nosuch"}`); rec.Code != http.StatusNotFound {
		t.Errorf("stop unknown: %d", rec.Code)
	}
	if rec := call("POST", `{"action":"run","id":"x"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", rec.Code)
	}
}
