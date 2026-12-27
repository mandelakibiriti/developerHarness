package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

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
		if len(d.Bins)+len(d.Paths)+len(d.Apps)+len(d.Dirs)+len(d.Traces) == 0 {
			t.Errorf("%s: nothing to detect it by", tool.ID)
		}
	}
}

func TestFindLaunchableOrTraceOnly(t *testing.T) {
	posixOnly(t)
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
	h := handler(path, "4390", sys, func() ([]scaffold.Project, error) { return nil, nil }, newLauncher(t.TempDir()))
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
	if r.Hidden+len(r.Tools)+len(r.Recommended)+len(r.Skills) != len(c.Tools) {
		t.Errorf("hidden %d + shown %d + recommended %d + skills %d != %d", r.Hidden, len(r.Tools), len(r.Recommended), len(r.Skills), len(c.Tools))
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
	}, newLauncher(t.TempDir()))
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

func TestStartAndStopOnlyWhatTheHubStarted(t *testing.T) {
	posixOnly(t)
	// built at run time so this file's own text never appears in a command line
	a, b, c := fmt.Sprint(30000+os.Getpid()%1000), fmt.Sprint(31000+os.Getpid()%1000), fmt.Sprint(32000+os.Getpid()%1000)
	path := write(t, `{"$schema":"hub@1","tools":[
	  {"id":"svc","role":"r","detect":{"bins":["sleep"]},"start":["sleep","`+a+`"],"process":["sleep `+a+`"]},
	  {"id":"cli","role":"r","detect":{"bins":["sleep"]}},
	  {"id":"other","role":"r","detect":{"bins":["sleep"]},"start":["sleep","`+b+`"],"process":["sleep `+b+`"]},
	  {"id":"slow","role":"r","detect":{"bins":["sleep"]},"start":["sleep","`+c+`"],"health":"http://127.0.0.1:1"}]}`)
	l := newLauncher(t.TempDir())
	defer l.stopAll()
	sys := localSystem()
	sys.catalog = func() ([]Tool, error) { return nil, nil }
	h := handler(path, "4390", sys, func() ([]scaffold.Project, error) { return nil, nil }, l)

	do := func(method, target, origin, ctype, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Host = "127.0.0.1:4390"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if token != "" {
			req.Header.Set("X-Hub-Token", token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	post := func(target, id string) *httptest.ResponseRecorder {
		return do("POST", target, "http://127.0.0.1:4390", "application/json", l.token, `{"id":"`+id+`"}`)
	}
	state := func(id string) ToolStatus {
		var r response
		if err := json.Unmarshal(do("GET", "/api/hub", "", "", "", "").Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		for _, s := range r.Tools {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("%s not listed", id)
		return ToolStatus{}
	}

	if s := state("svc"); !s.CanStart || s.CanStop || state("cli").CanStart {
		t.Fatalf("buttons before start: svc %+v", s)
	}
	body := `{"id":"svc"}`
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"no token":      do("POST", "/api/start", "http://127.0.0.1:4390", "application/json", "", body),
		"wrong token":   do("POST", "/api/start", "http://127.0.0.1:4390", "application/json", "nope", body),
		"no origin":     do("POST", "/api/start", "", "application/json", l.token, body),
		"foreign site":  do("POST", "/api/start", "http://evil.test", "application/json", l.token, body),
		"form content":  do("POST", "/api/start", "http://127.0.0.1:4390", "text/plain", l.token, body),
		"stop, no tok.": do("POST", "/api/stop", "http://127.0.0.1:4390", "application/json", "", body),
	} {
		if rec.Code != 403 {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if s := state("svc"); s.State != Ready {
		t.Fatalf("a refused request started it: %s", s.State)
	}
	if c := post("/api/start", "cli").Code; c != 400 {
		t.Errorf("start without a start command: %d", c)
	}
	if c := post("/api/start", "missing").Code; c != 404 {
		t.Errorf("unknown tool: %d", c)
	}
	if c := post("/api/stop", "svc").Code; c != 409 {
		t.Errorf("stop of a tool the hub did not start: %d", c)
	}

	if rec := post("/api/start", "svc"); rec.Code != 200 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	var s ToolStatus
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); { // long enough for a loaded -race run
		if s = state("svc"); s.State == Running {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if s.State != Running || !s.CanStop || s.CanStart {
		t.Fatalf("after start: %+v", s)
	}
	if c := post("/api/start", "svc").Code; c != 409 {
		t.Errorf("second start: %d", c)
	}
	if c := post("/api/stop", "other").Code; c != 409 {
		t.Errorf("stop of another tool: %d", c)
	}
	if rec := post("/api/stop", "svc"); rec.Code != 200 {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body.String())
	}
	for i := 0; i < 50 && state("svc").State == Running; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if s := state("svc"); s.State != Ready || s.CanStop {
		t.Errorf("after stop: %+v", s)
	}

	// A service that is slow to answer shows as starting, not as Launch again.
	if rec := post("/api/start", "slow"); rec.Code != 200 {
		t.Fatalf("start slow: %d %s", rec.Code, rec.Body.String())
	}
	if s := state("slow"); s.State != Starting || s.CanStart || !s.CanStop {
		t.Fatalf("while starting: %+v", s)
	}
	if c := post("/api/start", "slow").Code; c != 409 {
		t.Errorf("second start while starting: %d", c)
	}
	if rec := post("/api/stop", "slow"); rec.Code != 200 {
		t.Fatalf("stop slow: %d %s", rec.Code, rec.Body.String())
	}
}

func TestInstallRecipesBuildOnlyAllowedCommands(t *testing.T) {
	ok := map[string]Install{
		"brew install ollama":                       {Manager: "brew", Package: "ollama"},
		"npm install -g @camtrik/agent-trail@1.2.3": {Manager: "npm", Package: "@camtrik/agent-trail", Version: "1.2.3"},
		"pipx install aider-chat==0.9.0":            {Manager: "pipx", Package: "aider-chat", Version: "0.9.0"},
	}
	for want, in := range ok {
		steps, err := in.steps("x", nil)
		var got []string
		if len(steps) == 1 {
			got = steps[0]
		}
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("%+v: %v %v, want %q", in, got, err, want)
		}
	}
	for name, in := range map[string]Install{
		"unpinned npm":    {Manager: "npm", Package: "x"},
		"flag as package": {Manager: "brew", Package: "--cask"},
		"shell in name":   {Manager: "brew", Package: "a;rm -rf ~"},
		"url as package":  {Manager: "npm", Package: "https://evil.test/x.tgz", Version: "1"},
		"curl pipe":       {Manager: "sh", Package: "x"},
		"bad version":     {Manager: "npm", Package: "x", Version: "1 && id"},
	} {
		if _, err := in.steps("x", nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSkillRecipeIsPinnedAndTelemetryIsOff(t *testing.T) {
	sha := strings.Repeat("ab", 20)
	got, err := Install{Manager: "skill", Package: "o/r", Version: sha}.steps("seecode", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "env DISABLE_TELEMETRY=1 npx -y skills@1.12.2 add o/r@" + sha + " --skill seecode -g -a claude-code -y"
	if len(got) != 1 || strings.Join(got[0], " ") != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for name, in := range map[string]Install{
		"branch not commit": {Manager: "skill", Package: "o/r", Version: "main"},
		"short commit":      {Manager: "skill", Package: "o/r", Version: "abc123"},
		"no version":        {Manager: "skill", Package: "o/r"},
		"url as repo":       {Manager: "skill", Package: "https://evil.test/r", Version: sha},
		"flag as repo":      {Manager: "skill", Package: "--yes/r", Version: sha},
	} {
		if _, err := in.steps("x", nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, bad := range []string{"../evil", "-g", "a b"} {
		if _, err := (Install{Manager: "skill", Package: "o/r", Version: sha}).steps(bad, nil); err == nil {
			t.Errorf("skill name %q accepted", bad)
		}
	}
}

func TestInstallRunsOnlyTheApprovedCommand(t *testing.T) {
	posixOnly(t)
	bin, out := t.TempDir(), filepath.Join(t.TempDir(), "args")
	fake := "#!/bin/sh\necho \"$@\" > " + out + "\necho installing\n"
	if err := os.WriteFile(filepath.Join(bin, "brew"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	path := write(t, `{"$schema":"hub@1","tools":[
	  {"id":"new","name":"New","role":"r","profiles":["learn"],"detect":{"bins":["not-installed-zz"]},"install":{"manager":"brew","package":"fake-pkg"}},
	  {"id":"manual","role":"r","detect":{"bins":["not-installed-zz"]}}]}`)
	l := newLauncher(t.TempDir())
	l.inst = newInstaller(t.TempDir(), []string{bin})
	sys := fake2(bin)
	h := handler(path, "4390", sys, func() ([]scaffold.Project, error) { return nil, nil }, l)

	do := func(method, target, origin, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Host = "127.0.0.1:4390"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("X-Hub-Token", token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	var r response
	if err := json.Unmarshal(do("GET", "/api/hub", "", "", "").Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Recommended) != 1 || r.Recommended[0].ID != "new" || r.Recommended[0].InstallCmd != "brew install fake-pkg" ||
		r.Recommended[0].InstallErr != "" || r.Hidden != 1 {
		t.Fatalf("recommended: %+v hidden %d", r.Recommended, r.Hidden)
	}
	o := "http://127.0.0.1:4390"
	good := `{"id":"new","command":"brew install fake-pkg"}`
	if c := do("POST", "/api/install", o, "", good).Code; c != 403 {
		t.Errorf("no token: %d", c)
	}
	if c := do("POST", "/api/install", "http://evil.test", l.token, good).Code; c != 403 {
		t.Errorf("foreign origin: %d", c)
	}
	if c := do("POST", "/api/install", o, l.token, `{"id":"new","command":"brew install something-else"}`).Code; c != 409 {
		t.Errorf("a different command than the approved one: %d", c)
	}
	if c := do("POST", "/api/install", o, l.token, `{"id":"manual","command":""}`).Code; c != 400 {
		t.Errorf("tool with no recipe: %d", c)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("a refused request ran the installer")
	}
	if c := do("POST", "/api/install", o, l.token, good).Code; c != 200 {
		t.Fatalf("approved install: %d", c)
	}
	var j InstallJob
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); { // long enough for a loaded -race run
		_ = json.Unmarshal(do("GET", "/api/install?id=new", "", "", "").Body.Bytes(), &j)
		if j.State != "running" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	got, _ := os.ReadFile(out)
	if j.State != "done" || strings.TrimSpace(string(got)) != "install fake-pkg" || len(j.Tail) == 0 {
		t.Errorf("job %+v, manager got %q", j, got)
	}
}

// fake2 is a system whose only command folder is dir and which finds nothing running.
func fake2(dir string) system {
	s := fake(nil, nil, nil)
	s.dirs = []string{dir}
	return s
}

func TestEditorsOpenOnTheProjectFolder(t *testing.T) {
	posixOnly(t)
	apps, out := t.TempDir(), filepath.Join(t.TempDir(), "args")
	if err := os.MkdirAll(filepath.Join(apps, "Ed.app"), 0o755); err != nil {
		t.Fatal(err)
	}
	opener := filepath.Join(t.TempDir(), "open")
	if err := os.WriteFile(opener, []byte("#!/bin/sh\necho \"$@\" > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := appDirs
	appDirs = func() []string { return []string{apps} }
	defer func() { appDirs = orig }()

	l := newLauncher(t.TempDir())
	l.open = opener
	l.root = func() string { return "/work/proj" }
	if err := l.start(Tool{ID: "ed", Detect: Detect{Apps: []string{"Ed"}}, OpenProject: true}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if want := "-a " + filepath.Join(apps, "Ed.app") + " /work/proj"; strings.TrimSpace(string(got)) != want {
		t.Errorf("open got %q, want %q", got, want)
	}
}

func TestSkillInstallRunsThePinnedCommandAndSkillsAreListedApart(t *testing.T) {
	posixOnly(t)
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	for _, name := range []string{"env", "npx"} {
		script := "#!/bin/sh\necho \"" + name + " $@\" >> " + log + "\n"
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sha := strings.Repeat("cd", 20)
	path := write(t, `{"$schema":"hub@1","tools":[
	  {"id":"sk","name":"Sk","role":"r","kind":"skill","profiles":["learn"],"detect":{"dirs":["/nonexistent/sk"]},
	   "install":{"manager":"skill","package":"o/r","version":"`+sha+`"}}]}`)
	l := newLauncher(t.TempDir())
	l.inst = newInstaller(t.TempDir(), []string{bin})
	h := handler(path, "4390", fake2(bin), func() ([]scaffold.Project, error) { return nil, nil }, l)
	call := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Host = "127.0.0.1:4390"
		req.Header.Set("Origin", "http://127.0.0.1:4390")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Hub-Token", l.token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	var r response
	if err := json.Unmarshal(call("GET", "/api/hub", "").Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	var sk *ToolStatus
	for i := range r.Skills {
		if r.Skills[i].ID == "sk" {
			sk = &r.Skills[i]
		}
	}
	if sk == nil || sk.State != Missing || sk.InstallErr != "" || strings.Contains(sk.InstallCmd, "\n") {
		t.Fatalf("skill listing: %+v", sk)
	}
	for _, list := range [][]ToolStatus{r.Tools, r.Recommended} {
		for _, x := range list {
			if x.ID == "sk" {
				t.Errorf("a skill is listed among the tools")
			}
		}
	}
	body, _ := json.Marshal(map[string]string{"id": "sk", "command": sk.InstallCmd})
	if rec := call("POST", "/api/install", string(body)); rec.Code != 200 {
		t.Fatalf("install: %d %s", rec.Code, rec.Body.String())
	}
	var j InstallJob
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); { // long enough for a loaded -race run
		_ = json.Unmarshal(call("GET", "/api/install?id=sk", "").Body.Bytes(), &j)
		if j.State != "running" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	got, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(got)), "\n")
	if j.State != "done" || len(lines) != 1 || lines[0] != "env "+sk.InstallCmd[len("env "):] ||
		!strings.Contains(lines[0], "DISABLE_TELEMETRY=1 npx -y skills@1.12.2 add o/r@"+sha+" --skill sk") {
		t.Errorf("job %+v, ran:\n%s", j, got)
	}
}

// posixOnly skips tests whose stand-in commands are shell scripts.
func posixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stand-in commands are shell scripts; the hub launches and installs on macOS and Linux")
	}
}

func TestInstallIsBlockedOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	_, steps, blocked := installCommand(Tool{ID: "x", Install: &Install{Manager: "brew", Package: "x"}}, nil, nil)
	if steps != nil || blocked == "" {
		t.Fatalf("steps=%v blocked=%q", steps, blocked)
	}
}

func TestSkillInstallNeedsNpx(t *testing.T) {
	posixOnly(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "env"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tool := Tool{ID: "sk", Install: &Install{Manager: "skill", Package: "o/r", Version: strings.Repeat("ef", 20)}}
	if _, steps, blocked := installCommand(tool, []string{bin}, nil); steps != nil || !strings.Contains(blocked, "npx") {
		t.Errorf("steps=%v blocked=%q", steps, blocked)
	}
}

// A slow service whose processes run before its page answers shows as
// starting, with how long the hub has waited; once it answers it is running.
func TestStartingUntilTheHealthAddressAnswers(t *testing.T) {
	l := newLauncher(t.TempDir())
	defer l.stopAll()
	slow := Tool{ID: "slow", Start: []string{"sleep", "5"}, Health: "http://127.0.0.1:1", BootSecs: 180}
	if err := l.start(slow); err != nil {
		t.Fatal(err)
	}
	l.since["slow"] = time.Now().Add(-75 * time.Second)
	// its processes already match (Running), but Health is silent
	if ok, secs := l.starting(slow, ToolStatus{State: Running}); !ok || secs < 75 {
		t.Fatalf("hub-started: %v %d", ok, secs)
	}
	if ok, _ := l.starting(slow, ToolStatus{State: Running, answering: true}); ok {
		t.Error("answering but still shown as starting")
	}
	// started elsewhere: only a tool known to boot slowly
	other := Tool{ID: "other", Health: "http://127.0.0.1:1", BootSecs: 180}
	if ok, secs := l.starting(other, ToolStatus{State: Running}); !ok || secs != 0 {
		t.Errorf("slow tool started elsewhere: %v %d", ok, secs)
	}
	app := Tool{ID: "app", Health: "http://127.0.0.1:1"}
	if ok, _ := l.starting(app, ToolStatus{State: Running}); ok {
		t.Error("an app whose server is off shows as starting for ever")
	}
}
