package storesync

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/gate"
	"github.com/devex/harness/internal/store"
	"github.com/devex/harness/internal/store/storetest"
)

const token = "test-token-test-token-test-token"

// record keeps every request body, to check what leaves the machine.
type record struct {
	http.Handler
	bodies bytes.Buffer
}

func (r *record) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	var b bytes.Buffer
	b.ReadFrom(q.Body)
	r.bodies.Write(b.Bytes())
	q.Body = http.NoBody
	q2 := q.Clone(q.Context())
	q2.Body = readCloser{&b}
	r.Handler.ServeHTTP(w, q2)
}

type readCloser struct{ *bytes.Buffer }

func (readCloser) Close() error { return nil }

func setup(t *testing.T) (root string, cfg *config.Config, srv *httptest.Server, rec *record) {
	t.Helper()
	s, err := store.New(storetest.DSN(t), token)
	if err != nil {
		t.Fatal(err)
	}
	rec = &record{Handler: s}
	srv = httptest.NewServer(rec)
	t.Cleanup(func() { srv.Close(); s.Close() })
	t.Setenv(TokenEnv, token)
	root = t.TempDir()
	os.MkdirAll(filepath.Join(root, ".harness"), 0o755)
	os.MkdirAll(filepath.Join(root, "standards"), 0o755)
	os.WriteFile(filepath.Join(root, ProjectRules), []byte("# Rules\n### PRJ-1 x\nRule: <script>alert(1)</script>\n"), 0o644)
	if _, err := gate.Propose(root, gate.Def{ID: "unit", Command: "make test", Cache: true, Why: "It works."}); err != nil {
		t.Fatal(err)
	}
	if err := gate.Approve(root, "unit"); err != nil {
		t.Fatal(err)
	}
	gate.Propose(root, gate.Def{ID: "pending", Command: "echo unapproved", Cache: true})
	return root, &config.Config{Rules: []string{ProjectRules}, Store: &config.Store{URL: srv.URL, Project: "shop"}}, srv, rec
}

func logEvents(t *testing.T, root string, evs ...events.Event) {
	t.Helper()
	l, err := events.Open(filepath.Join(root, ".harness", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, e := range evs {
		if err := l.Append(e); err != nil {
			t.Fatal(err)
		}
	}
}

func gateEv(result string) events.Event {
	return events.Event{Ev: "gate", Session: "secret-session", Data: map[string]any{"name": "unit", "result": result, "seconds": 1.5,
		"key": "k", "output": "/Users/someone/private.log", "error": "secret-error"}}
}

func get(t *testing.T, url, user, pass string) (int, string) {
	t.Helper()
	r, _ := http.NewRequest("GET", url, nil)
	if pass != "" {
		r.SetBasicAuth(user, pass)
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b bytes.Buffer
	b.ReadFrom(res.Body)
	return res.StatusCode, b.String()
}

func TestSyncPublishesOnceAndShowsInTheView(t *testing.T) {
	root, cfg, srv, rec := setup(t)
	logEvents(t, root, gateEv("pass"), gateEv("fail"), events.Event{Ev: "gate", Data: map[string]any{"name": "unit", "result": "pass"}}) // the last is a claim
	ctx := context.Background()
	first, err := Sync(ctx, root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(statePath(root)) // lose the cursor: everything is resent
	second, err := Sync(ctx, root, cfg)
	if err != nil || second.Revision != first.Revision {
		t.Fatalf("%v %+v %+v", err, first, second)
	}
	code, html := get(t, srv.URL+"/p/shop", "any", token)
	if code != 200 || !strings.Contains(html, "1 pass, 1 fail, 0 unknown, 0 reused") {
		t.Fatalf("%d: resending or the claim was counted\n%s", code, html)
	}
	if strings.Contains(html, "<script>alert") || strings.Contains(html, "unapproved") {
		t.Fatal("unescaped markdown or an unapproved gate reached the view")
	}
	for _, leak := range []string{"secret-session", "secret-error", "private.log", "unapproved"} {
		if strings.Contains(rec.bodies.String(), leak) {
			t.Errorf("%q left the machine", leak)
		}
	}
}

func TestAnOfflineStoreLosesNothing(t *testing.T) {
	root, cfg, srv, _ := setup(t)
	logEvents(t, root, gateEv("pass"))
	good := cfg.Store.URL
	t.Setenv(TokenEnv, "wrong")
	if st, err := Sync(context.Background(), root, cfg); err == nil || ReadState(root).Error == "" || st.Cursor != 0 {
		t.Fatalf("a refused sync must be recorded and keep its place: %+v %v", st, err)
	}
	t.Setenv(TokenEnv, token)
	cfg.Store.URL = good
	if st, err := Sync(context.Background(), root, cfg); err != nil || st.Cursor != 1 || ReadState(root).Error != "" {
		t.Fatalf("%+v %v", st, err)
	}
	if _, html := get(t, srv.URL+"/p/shop", "x", token); !strings.Contains(html, "1 pass") {
		t.Fatal("verdict missing after retry")
	}
}

func TestPulledGatesAreOnlyProposals(t *testing.T) {
	root, cfg, _, _ := setup(t)
	if _, err := Sync(context.Background(), root, cfg); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	got, err := Pull(context.Background(), other, cfg, "shop")
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if live, _ := gate.List(other, false); len(live) != 0 {
		t.Fatal("a command from the store is runnable without approval")
	}
	if _, err := Pull(context.Background(), other, cfg, "nope"); err == nil {
		t.Fatal("unknown project")
	}
}

func TestStoreAuth(t *testing.T) {
	_, _, srv, _ := setup(t)
	if code, _ := get(t, srv.URL+"/", "", ""); code != 401 {
		t.Fatal("open view: ", code)
	}
	if code, _ := get(t, srv.URL+"/healthz", "", ""); code != 200 {
		t.Fatal("healthz: ", code)
	}
	post := func(set func(*http.Request), body string) int {
		r, _ := http.NewRequest("POST", srv.URL+"/store.v1.StandardsService/Publish", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		set(r)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	bearer := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	ok := `{"project":"p","items":[{"kind":"KIND_RULES","id":"r","markdown":"x"}]}`
	if c := post(func(r *http.Request) { r.SetBasicAuth("x", token) }, ok); c != 401 {
		t.Error("a browser login could write (CSRF): ", c)
	}
	if c := post(bearer, ok); c != 200 {
		t.Error("JSON publish: ", c)
	}
	for _, body := range []string{
		`{"project":"../x","items":[{"kind":"KIND_RULES","id":"r"}]}`,
		`{"project":"p","items":[{"kind":"KIND_GATE","id":"../../evil","markdown":"---\ncommand: true\n---\n"}]}`,
		`{"project":"p","items":[]}`,
	} {
		if c := post(bearer, body); c != 400 {
			t.Errorf("%d for %s", c, body)
		}
	}
	if _, err := store.New(filepath.Join(t.TempDir(), "x.db"), "short"); err == nil {
		t.Error("a short token was accepted")
	}
}

func TestJudgedRunsAreSentWithoutWhatTheAgentDid(t *testing.T) {
	root, cfg, srv, rec := setup(t)
	d := func(extra map[string]any) map[string]any {
		m := map[string]any{"run": "r1"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	logEvents(t, root,
		events.Event{T: "2026-01-01T00:00:00Z", Ev: "eval-start", Data: d(map[string]any{"task": "go-api", "harness_version": "abc123"})},
		events.Event{T: "2026-01-01T00:00:30Z", Ev: "eval-end", Data: d(map[string]any{"status": "done", "pass": true, "error": "secret-error"})},
	)
	if _, err := Sync(context.Background(), root, cfg); err != nil {
		t.Fatal(err)
	}
	ins, err := Insights(context.Background(), cfg)
	if err != nil || len(ins.Versions) != 1 || ins.Versions[0].HarnessVersion != "abc123" || ins.Versions[0].Passed != 1 || ins.Versions[0].MeanSeconds != 30 {
		t.Fatalf("%+v %v", ins, err)
	}
	if strings.Contains(rec.bodies.String(), "secret-error") {
		t.Fatal("run detail left the machine")
	}
	if _, html := get(t, srv.URL+"/", "x", token); !strings.Contains(html, "abc123") {
		t.Fatal("run missing from the view")
	}
}

func TestADeletedProjectStaysDeletedUntilAllowed(t *testing.T) {
	root, cfg, _, _ := setup(t)
	logEvents(t, root, gateEv("pass"))
	if _, err := Sync(context.Background(), root, cfg); err != nil {
		t.Fatal(err)
	}
	r, err := Delete(context.Background(), cfg, "shop")
	if err != nil || r.Revisions != 1 || r.Verdicts != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if ps, _ := Projects(context.Background(), cfg); len(ps) != 0 {
		t.Fatalf("still listed: %v", ps)
	}
	if _, err := Delete(context.Background(), cfg, "shop"); err == nil {
		t.Fatal("deleting a missing project must say so")
	}
	if _, err := Sync(context.Background(), root, cfg); err == nil || !strings.Contains(err.Error(), "deleted") || ReadState(root).Error == "" {
		t.Fatalf("a client that still syncs must be refused and told why: %v", err)
	}
	if ps, _ := Projects(context.Background(), cfg); len(ps) != 0 {
		t.Fatalf("a refused sync restored it: %v", ps)
	}
	if err := Allow(context.Background(), cfg, "shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(context.Background(), root, cfg); err != nil {
		t.Fatalf("after allow: %v", err)
	}
}
