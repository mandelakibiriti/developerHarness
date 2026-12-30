package storesync

import (
	"bytes"
	"context"
	"github.com/devex/harness/internal/localdb"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/devex/harness/internal/config"
	pb "github.com/devex/harness/store/storev1"
	"github.com/devex/harness/store/storev1/storev1connect"
)

// fakePlanner records what a planner would receive. Every other call fails the test: a linked
// harness sends agent sessions only.
type fakePlanner struct {
	storev1connect.UnimplementedStandardsServiceHandler
	t        *testing.T
	auth     atomic.Value // the Authorization header
	bypass   atomic.Value
	project  atomic.Value
	sessions atomic.Int32
}

func (f *fakePlanner) RecordSessions(_ context.Context, r *connect.Request[pb.RecordSessionsRequest]) (*connect.Response[pb.RecordSessionsResponse], error) {
	f.project.Store(r.Msg.Project)
	f.sessions.Add(int32(len(r.Msg.Sessions)))
	return connect.NewResponse(&pb.RecordSessionsResponse{Saved: int32(len(r.Msg.Sessions))}), nil
}

func plannerSetup(t *testing.T) (root string, cfg *config.Config, f *fakePlanner, srv *httptest.Server) {
	t.Helper()
	f = &fakePlanner{t: t}
	path, h := storev1connect.NewStandardsServiceHandler(f)
	mux := http.NewServeMux()
	mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.auth.Store(r.Header.Get("Authorization"))
		f.bypass.Store(r.Header.Get("x-vercel-protection-bypass"))
		h.ServeHTTP(w, r)
	}))
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	root = t.TempDir()
	os.MkdirAll(filepath.Join(root, ".harness"), 0o755)
	now := time.Now().UTC().Format(time.RFC3339)
	os.WriteFile(filepath.Join(root, ".harness", "sessions.json"),
		[]byte(`[{"id":"s1","agent":"claude","via":"test","model":"m","started":"`+now+`","task":"private task text","label":"secret label"}]`), 0o600)
	t.Setenv(PlannerTokenEnv, "hsu_test-token")
	t.Setenv(PlannerURLEnv, "")
	t.Setenv(PlannerBypassEnv, "")
	return root, &config.Config{Planner: &config.Planner{URL: srv.URL, Project: "laptop"}}, f, srv
}

func TestSyncPlannerSendsSessionsWithTheAccountToken(t *testing.T) {
	root, cfg, f, _ := plannerSetup(t)
	st, err := SyncPlanner(context.Background(), root, cfg)
	if err != nil || st.Error != "" {
		t.Fatalf("sync: %v %q", err, st.Error)
	}
	if f.sessions.Load() != 1 || f.project.Load() != "laptop" || f.auth.Load() != "Bearer hsu_test-token" {
		t.Errorf("sessions %d project %v auth %v", f.sessions.Load(), f.project.Load(), f.auth.Load())
	}
	if got := ReadPlannerState(root); got.At == "" || got.Error != "" {
		t.Errorf("state not kept: %+v", got)
	}
}

func TestSyncPlannerUsesTheEnvironmentAddressAndBypass(t *testing.T) {
	root, cfg, f, srv := plannerSetup(t)
	cfg.Planner.URL = "https://wrong.example"
	t.Setenv(PlannerURLEnv, srv.URL+"/")
	t.Setenv(PlannerBypassEnv, "bypass-secret")
	if _, err := SyncPlanner(context.Background(), root, cfg); err != nil {
		t.Fatal(err)
	}
	if f.bypass.Load() != "bypass-secret" || f.sessions.Load() != 1 {
		t.Errorf("bypass %v sessions %d", f.bypass.Load(), f.sessions.Load())
	}
}

func TestSyncPlannerRefusesWhatItCannotSendSafely(t *testing.T) {
	root, cfg, f, _ := plannerSetup(t)
	t.Setenv(PlannerTokenEnv, "the-store-token-must-not-go-here-0123456789")
	if _, err := SyncPlanner(context.Background(), root, cfg); err == nil || !strings.Contains(err.Error(), "hsu_") {
		t.Errorf("a non-sync token: %v", err)
	}
	t.Setenv(PlannerTokenEnv, "hsu_x")
	if _, err := SyncPlanner(context.Background(), root, &config.Config{}); err == nil || !strings.Contains(err.Error(), "no planner linked") {
		t.Errorf("not linked: %v", err)
	}
	t.Setenv(PlannerURLEnv, "http://planner.example.com") // plain http to another host
	if _, err := SyncPlanner(context.Background(), root, cfg); err == nil {
		t.Error("plain http off this machine should be refused")
	}
	if f.sessions.Load() != 0 {
		t.Errorf("nothing should have been sent, got %d", f.sessions.Load())
	}
	if got := ReadPlannerState(root); got.Error == "" {
		t.Error("the failure should be kept for status")
	}
}

func TestSyncPlannerNeverFollowsARedirectWithTheToken(t *testing.T) {
	root, cfg, f, _ := plannerSetup(t)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the redirect target was reached with %q", r.Header.Get("Authorization"))
	}))
	defer other.Close()
	redir := httptest.NewServer(http.RedirectHandler("https://vercel.com/sso-api?url="+other.URL, http.StatusFound))
	defer redir.Close()
	cfg.Planner.URL = redir.URL
	if _, err := SyncPlanner(context.Background(), root, cfg); err == nil || !strings.Contains(err.Error(), PlannerBypassEnv) {
		t.Errorf("want a redirect error naming %s, got %v", PlannerBypassEnv, err)
	}
	if f.sessions.Load() != 0 {
		t.Error("nothing should have been sent")
	}
}

func TestSyncPlannerSaysHowManySessionsWentAndContactsNobodyWhenThereAreNone(t *testing.T) {
	root, cfg, f, _ := plannerSetup(t)
	st, err := SyncPlanner(context.Background(), root, cfg)
	if err != nil || st.Sent != 1 || ReadPlannerState(root).Sent != 1 {
		t.Fatalf("one session: %+v %v", st, err)
	}
	os.WriteFile(filepath.Join(root, ".harness", "sessions.json"), []byte(`[]`), 0o600)
	f.sessions.Store(0)
	cfg.Planner.URL = "http://127.0.0.1:9" // nothing listens here: a request would fail
	st, err = SyncPlanner(context.Background(), root, cfg)
	if err != nil || st.Sent != 0 || f.sessions.Load() != 0 {
		t.Errorf("no sessions: %+v %v", st, err)
	}
}

func TestPlannerURLIsTheOriginEvenIfThePageAddressWasPasted(t *testing.T) {
	t.Setenv(PlannerURLEnv, "")
	for in, want := range map[string]string{
		"https://p.example":            "https://p.example",
		"https://p.example/":           "https://p.example",
		"https://p.example/planner/":   "https://p.example",
		"https://p.example/planner":    "https://p.example",
		"https://p.example/my/planner": "https://p.example/my",
	} {
		if got := PlannerURL(&config.Planner{URL: in}); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	t.Setenv(PlannerURLEnv, "https://env.example/planner/")
	if got := PlannerURL(&config.Planner{URL: "https://file.example"}); got != "https://env.example" {
		t.Errorf("env: %q", got)
	}
}

// With a secret the planner gets one sealed summary, at /v1, with the account token, and never
// the sessions themselves; only the sessions key opens it.
func TestSyncPlannerSendsSealedWithASecret(t *testing.T) {
	root, cfg, f, srv := plannerSetup(t)
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(t.TempDir(), "secret"))
	if _, err := localdb.NewSecret(); err != nil {
		t.Fatal(err)
	}
	var got []byte
	var auth string
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/sealed/laptop/sessions", func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		auth = r.Header.Get("Authorization")
		w.Write([]byte(`{"seq":1}`))
	})
	srv.Config.Handler = mux
	st, err := SyncPlanner(context.Background(), root, cfg)
	if err != nil || !st.Sealed || st.Sent != 1 || st.Seq == 0 || f.sessions.Load() != 0 || auth != "Bearer hsu_test-token" {
		t.Fatalf("sync: %+v %v plain %d auth %q", st, err, f.sessions.Load(), auth)
	}
	if bytes.Contains(got, []byte("private task")) || bytes.Contains(got, []byte(`"m"`)) {
		t.Fatal("something readable reached the planner")
	}
	sec, _ := localdb.ReadSecret()
	seq, plain, err := localdb.OpenBlob(localdb.SessionsKey(sec), "HSS1", "laptop", got)
	if err != nil || seq != st.Seq || !bytes.Contains(plain, []byte(`"id":"s1"`)) {
		t.Fatalf("open: %d %v", seq, err)
	}
	// the next send goes with a newer seq
	st2, err := SyncPlanner(context.Background(), root, cfg)
	if err != nil || st2.Seq <= st.Seq {
		t.Fatalf("second: %+v %v", st2, err)
	}
}
