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
		catalog:   func() ([]Tool, error) { return nil, nil },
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
		{ID: "trace", Role: "r", Detect: Detect{Bins: []string{"no-such-tool-zz"}, Traces: []string{t.TempDir()}}},
	})
	want := []struct {
		state string
		mb    int
	}{{Running, 3}, {Running, 5}, {Ready, 0}, {Ready, 0}, {Missing, 0}, {Unlaunchable, 0}}
	for i, w := range want {
		if got[i].State != w.state || got[i].MemoryMB != w.mb {
			t.Errorf("%s: %s %d MB, want %s %d MB", got[i].ID, got[i].State, got[i].MemoryMB, w.state, w.mb)
		}
	}
}

func TestCatalogIsValid(t *testing.T) {
	cat, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range cat {
		if tool.ID == "" || tool.Role == "" || seen[tool.ID] {
			t.Errorf("bad or duplicate entry %q", tool.ID)
		}
		seen[tool.ID] = true
		for _, u := range []string{tool.URL, tool.Health} {
			if u != "" && !localURL(u) {
				t.Errorf("%s: %q is not local", tool.ID, u)
			}
		}
		d := tool.Detect
		if len(d.Bins)+len(d.Paths)+len(d.Traces) == 0 {
			t.Errorf("%s: nothing to detect it by", tool.ID)
		}
	}
}

func TestFindLaunchableOrTraceOnly(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "mytool")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "notrun")
	if err := os.WriteFile(plain, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dirs := []string{dir}
	cases := []struct {
		name            string
		tool            Tool
		found, launches bool
	}{
		{"on search path", Tool{Detect: Detect{Bins: []string{"mytool"}}}, true, true},
		{"fixed path", Tool{Detect: Detect{Paths: []string{bin}}}, true, true},
		{"file not executable", Tool{Detect: Detect{Bins: []string{"notrun"}}}, false, false},
		{"trace only", Tool{Detect: Detect{Bins: []string{"nope"}, Traces: []string{dir}}}, true, false},
		{"absent", Tool{Detect: Detect{Bins: []string{"nope"}, Traces: []string{filepath.Join(dir, "x")}}}, false, false},
	}
	for _, c := range cases {
		if f, l := find(c.tool, dirs); f != c.found || l != c.launches {
			t.Errorf("%s: found=%v launchable=%v", c.name, f, l)
		}
	}
}

func TestMergeLetsRegistryOverrideAndAdd(t *testing.T) {
	cat := []Tool{{ID: "a", Role: "r", Data: "cloud", Detect: Detect{Bins: []string{"a"}}}, {ID: "b", Role: "r"}}
	got := Merge(cat, []Tool{{ID: "a", Role: "r", Models: []string{"m"}}, {ID: "c", Role: "r"}})
	if len(got) != 3 || got[0].ID != "a" || got[2].ID != "c" {
		t.Fatalf("order: %+v", got)
	}
	if got[0].Data != "cloud" || got[0].Detect.Bins[0] != "a" || got[0].Models[0] != "m" {
		t.Errorf("overlay lost or missed a field: %+v", got[0])
	}
	if cat[0].Models != nil {
		t.Error("merge changed the catalog")
	}
}

func TestMissingRegistryUsesCatalogAndMissingToolsAreHidden(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none.json")
	c, err := LoadAll(path)
	if err != nil || len(c.Tools) == 0 {
		t.Fatalf("catalog alone: %v %d", err, len(c.Tools))
	}
	sys := fake(nil, nil, nil)
	sys.catalog = Catalog
	sys.dirs = []string{t.TempDir()} // no command is found by name
	h := handler(path, "4390", sys, func() ([]scaffold.Project, error) { return nil, nil })
	req := httptest.NewRequest("GET", "/api/hub", nil)
	req.Host = "127.0.0.1:4390"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var r response
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	for _, tool := range r.Tools {
		if tool.State == Missing { // absolute paths may exist on this machine; the rest must be hidden
			t.Errorf("%s: a missing tool was listed", tool.ID)
		}
	}
	if r.Hidden+len(r.Tools) != len(c.Tools) {
		t.Errorf("hidden %d + shown %d != %d", r.Hidden, len(r.Tools), len(c.Tools))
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
