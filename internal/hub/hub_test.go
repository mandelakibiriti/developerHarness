package hub

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/scaffold"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hub.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExampleRegistryLoads(t *testing.T) {
	if _, err := Load("../../hub.example.json"); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, body := range map[string]string{
		"public listen": `{"$schema":"hub@1","listen":"0.0.0.0:4390"}`,
		"no role":       `{"$schema":"hub@1","tools":[{"id":"a"}]}`,
		"duplicate":     `{"$schema":"hub@1","tools":[{"id":"a","role":"r"},{"id":"a","role":"r"}]}`,
		"remote health": `{"$schema":"hub@1","tools":[{"id":"a","role":"r","health":"http://example.com"}]}`,
		"script url":    `{"$schema":"hub@1","tools":[{"id":"a","role":"r","url":"javascript:alert(1)"}]}`,
		"wrong schema":  `{"$schema":"harness@1"}`,
	} {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func fake(ps []process, ports map[string][]int, up map[string]bool) system {
	return system{
		processes: func(context.Context) []process { return ps },
		listeners: func(context.Context) map[string][]int { return ports },
		up:        func(_ context.Context, u string) bool { return up[u] },
	}
}

func TestStatusesAndMemory(t *testing.T) {
	ps := []process{
		{10, 1, 2048, "server"}, {11, 10, 1024, "worker"},
		{20, 1, 4096, "/x/app/bin"}, {21, 20, 1024, "/x/app/child"},
	}
	sys := fake(ps, map[string][]int{"9000": {10}}, map[string]bool{"http://127.0.0.1:9000": true})
	got := statuses(context.Background(), sys, []Tool{
		{ID: "web", Role: "r", Health: "http://127.0.0.1:9000"},
		{ID: "app", Role: "r", Process: []string{"/x/app/"}},
		{ID: "off", Role: "r", Health: "http://127.0.0.1:9001", Command: []string{"sh"}},
		{ID: "cli", Role: "r", Command: []string{"sh"}},
		{ID: "gone", Role: "r", Command: []string{"no-such-tool-zz"}},
	})
	want := []struct {
		state string
		mb    int
	}{{Running, 3}, {Running, 5}, {Stopped, 0}, {Installed, 0}, {Missing, 0}}
	for i, w := range want {
		if got[i].State != w.state || got[i].MemoryMB != w.mb {
			t.Errorf("%s: %s %d MB, want %s %d MB", got[i].ID, got[i].State, got[i].MemoryMB, w.state, w.mb)
		}
	}
}

func TestParsers(t *testing.T) {
	ps := parsePS("  10     1  2048 /bin/a --flag x\nbad line\n")
	if len(ps) != 1 || ps[0] != (process{10, 1, 2048, "/bin/a --flag x"}) {
		t.Errorf("ps: %+v", ps)
	}
	m := parseLsof("p10\nf3\nn127.0.0.1:9000\np11\nn[::1]:9001\nn*:9002\n")
	if len(m) != 3 || m["9000"][0] != 10 || m["9001"][0] != 11 || m["9002"][0] != 11 {
		t.Errorf("lsof: %v", m)
	}
}

func TestHandlerIsReadOnlyLoopbackAndHidesCommands(t *testing.T) {
	path := write(t, `{"$schema":"hub@1","tools":[{"id":"a","role":"r","command":["sh","--token=hunter2"],"cwd":"/private-dir","stop":["x","hunter3"]}]}`)
	h := handler(path, "4390", fake(nil, nil, nil), func() ([]scaffold.Project, error) {
		return []scaffold.Project{{Path: "/p", Port: 4400}}, nil
	})
	do := func(method, host, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if c := do("GET", "evil.test:4390", "/api/hub").Code; c != 403 {
		t.Errorf("foreign host: %d", c)
	}
	if c := do("POST", "127.0.0.1:4390", "/api/hub").Code; c != 405 {
		t.Errorf("POST: %d", c)
	}
	for _, asset := range []string{"/", "/hub.js", "/hub.css"} {
		if c := do("GET", "127.0.0.1:4390", asset).Code; c != 200 {
			t.Errorf("%s: %d", asset, c)
		}
	}
	rec := do("GET", "localhost:4390", "/api/hub")
	for _, secret := range []string{"hunter2", "hunter3", "private-dir"} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("response leaks %q", secret)
		}
	}
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("CORS header %q", v)
	}
	var r response
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Tools) != 1 || len(r.Projects) != 1 || r.Projects[0].Running {
		t.Errorf("response: %+v", r)
	}
}
