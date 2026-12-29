package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/devex/harness/internal/scaffold"
)

func TestUpdatesComparePinsWithUpstream(t *testing.T) {
	old, cur := strings.Repeat("a", 40), strings.Repeat("c", 40)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		switch r.URL.EscapedPath() {
		case "/repos/o/old/compare/" + old + "...HEAD":
			w.Write([]byte(`{"ahead_by":2,"html_url":"https://github.com/o/old/compare/x","commits":[{"sha":"b"},{"sha":"` + strings.Repeat("d", 40) + `"}]}`))
		case "/repos/o/cur/compare/" + cur + "...HEAD":
			w.Write([]byte(`{"ahead_by":0,"commits":[]}`))
		case "/@s%2Fpkg/latest":
			w.Write([]byte(`{"version":"0.2.0"}`))
		case "/skills/latest":
			w.Write([]byte(`{"version":"` + strings.TrimPrefix(SkillsCLI, "skills@") + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := upstream{github: srv.URL, npm: srv.URL, client: srv.Client()}
	brewDir := t.TempDir()
	outdated := func(_ context.Context, _, names []string) (map[string]string, error) {
		if strings.Join(names, ",") != "x,y" {
			t.Errorf("asked brew about %v", names)
		}
		return map[string]string{"x": "2.0"}, nil
	}
	got := u.updates(context.Background(), []Tool{
		{ID: "old", Install: &Install{Manager: "skill", Package: "o/old", Version: old}},
		{ID: "cur", Install: &Install{Manager: "skill", Package: "o/cur", Version: cur}},
		{ID: "pkg", Install: &Install{Manager: "npm", Package: "@s/pkg", Version: "0.1.0"}},
		{ID: "gone", Install: &Install{Manager: "skill", Package: "o/gone", Version: cur}},
		{ID: "brewed", Install: &Install{Manager: "brew", Package: "x"}, Detect: Detect{Dirs: []string{brewDir}}},
		{ID: "brewed2", Install: &Install{Manager: "brew", Package: "y"}, Detect: Detect{Dirs: []string{brewDir}}},
		{ID: "notbrewed", Install: &Install{Manager: "brew", Package: "z"}, Detect: Detect{Dirs: []string{brewDir + "-no"}}},
		{ID: "plain"},
	}, nil, []string{"claude-code", "codex"}, outdated)
	by := map[string]Update{}
	for _, x := range got {
		by[x.ID] = x
	}
	if x := by["old"]; x.Current || x.Behind != 2 || x.Latest != strings.Repeat("d", 12) || x.Review == "" ||
		x.Command != "env DISABLE_TELEMETRY=1 npx -y "+SkillsCLI+" add o/old@"+strings.Repeat("d", 40)+" --skill old -g -a claude-code codex -y" {
		t.Errorf("old: %+v", x)
	}
	if x := by["cur"]; !x.Current || x.Behind != 0 {
		t.Errorf("cur: %+v", x)
	}
	if x := by["brewed"]; x.Current || x.Latest != "2.0" || x.Command != "brew upgrade x" {
		t.Errorf("brewed: %+v", x)
	}
	if x := by["brewed2"]; !x.Current || x.Command != "" {
		t.Errorf("brewed2: %+v", x)
	}
	if _, ok := by["notbrewed"]; ok {
		t.Error("a Homebrew tool that is not installed was checked")
	}
	if x := by["cur"]; x.Command != "" {
		t.Errorf("a current skill has an update command: %q", x.Command)
	}
	if x := by["pkg"]; x.Current || x.Latest != "0.2.0" || x.Command != "npm install -g @s/pkg@0.2.0" {
		t.Errorf("pkg: %+v", x)
	}
	if x := by["gone"]; x.Current || !strings.Contains(x.Note, "could not check") {
		t.Errorf("an unreachable repo must not look current: %+v", x)
	}
	if x := by["skills-cli"]; !x.Current {
		t.Errorf("skills CLI: %+v", x)
	}
	if _, ok := by["plain"]; ok || len(got) != 7 {
		t.Errorf("got %d updates: %+v", len(got), got)
	}
}

func TestRegistryCanMoveAPin(t *testing.T) {
	old, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	cat := []Tool{{ID: "sk", Role: "r", Kind: "skill", Install: &Install{Manager: "skill", Package: "o/r", Version: old}}}
	got := Merge(cat, []Tool{{ID: "sk", Install: &Install{Manager: "skill", Package: "o/r", Version: next}}})
	if len(got) != 1 || got[0].Install.Version != next || got[0].Role != "r" {
		t.Fatalf("merged: %+v", got)
	}
	steps, err := got[0].Install.steps("sk", nil)
	if err != nil || !strings.Contains(strings.Join(steps[0], " "), "o/r@"+next) {
		t.Errorf("steps %v %v", steps, err)
	}
}

func TestUpdateCheckIsStoredAndShownOnEachTool(t *testing.T) {
	dir := t.TempDir()
	calls := 0
	check := func(_ context.Context, tools []Tool) []Update {
		calls++
		return []Update{
			{ID: "sk", What: "skill commit", Pinned: "aaa", Latest: "bbb", Behind: 3, Command: "env DISABLE_TELEMETRY=1 npx -y skills@1 add o/r@b --skill sk -g -a claude-code -y"},
			{ID: "ok", Pinned: "1", Latest: "1", Current: true},
			{ID: "gone", Pinned: "1", Note: "could not check: 404"},
		}
	}
	path := write(t, `{"$schema":"hub@1","tools":[
	  {"id":"sk","name":"Sk","role":"r","kind":"skill","detect":{"dirs":["/nonexistent/sk"]}},
	  {"id":"ok","name":"Ok","role":"r","detect":{"dirs":["`+filepath.ToSlash(dir)+`"]}}]}`)
	l := newLauncher(t.TempDir())
	l.upd = newUpdateStore(dir, check)
	if !l.upd.due(time.Now()) {
		t.Fatal("a store that never checked is not due")
	}
	sys := fake(nil, nil, nil)
	sys.catalog = func() ([]Tool, error) { return nil, nil }
	h := handler(path, "4390", sys, func() ([]scaffold.Project, error) { return nil, nil }, l)
	call := func(method, target, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		req.Host = "127.0.0.1:4390"
		req.Header.Set("Origin", "http://127.0.0.1:4390")
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("X-Hub-Token", token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := call("POST", "/api/updates", ""); rec.Code != http.StatusForbidden || calls != 0 {
		t.Fatalf("a check without the page token ran: %d", rec.Code)
	}
	var rep UpdateReport
	if err := json.Unmarshal(call("POST", "/api/updates", l.token).Body.Bytes(), &rep); err != nil || calls != 1 {
		t.Fatalf("check: %v calls=%d", err, calls)
	}
	if rep.Available != 1 || rep.CheckedAt.IsZero() || l.upd.due(time.Now()) || !l.upd.due(time.Now().Add(Weekly)) {
		t.Errorf("report %+v", rep)
	}
	var r response
	if err := json.Unmarshal(call("GET", "/api/hub", "").Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Skills) != 1 || r.Skills[0].Update == nil || r.Skills[0].Update.Behind != 3 {
		t.Errorf("skill row: %+v", r.Skills)
	}
	if len(r.Tools) != 1 || r.Tools[0].Update != nil {
		t.Errorf("a current tool shows an update: %+v", r.Tools)
	}
	if len(r.SkillAgents) == 0 {
		t.Error("the hub does not say which agents a skill command installs for")
	}
	if r.UpdateCheck.Available != 1 || r.UpdateCheck.Updates != nil {
		t.Errorf("summary: %+v", r.UpdateCheck)
	}
	// a restart keeps the last check, so the weekly check does not rerun at once
	again := newUpdateStore(dir, check)
	if again.due(time.Now()) || again.report().Available != 1 {
		t.Errorf("not kept across a restart: %+v", again.report())
	}
}

func TestSkillCommandReachesEveryAgentFound(t *testing.T) {
	here, gone := t.TempDir(), filepath.Join(t.TempDir(), "absent")
	tools := []Tool{
		{ID: "codex", Detect: Detect{Dirs: []string{here}}},
		{ID: "claude", Detect: Detect{Dirs: []string{here}}},
		{ID: "gemini", Detect: Detect{Dirs: []string{gone}}},
		{ID: "goose", Detect: Detect{Bins: []string{"nope"}, Traces: []string{here}}}, // left files, cannot run
		{ID: "ollama", Detect: Detect{Dirs: []string{here}}},                          // not a coding agent
	}
	if got := strings.Join(skillAgents(tools, nil), " "); got != "claude-code codex" {
		t.Errorf("agents %q", got)
	}
	if got := strings.Join(skillAgents(nil, nil), " "); got != "claude-code" {
		t.Errorf("with no agent found: %q", got)
	}
	if _, err := (Install{Manager: "skill", Package: "o/r", Version: strings.Repeat("a", 40)}).steps("sk", []string{"--yes; rm"}); err == nil {
		t.Error("an agent name that is not a plain word was accepted")
	}
}

func TestRegistryEntryForAKnownToolNeedsOnlyWhatItChanges(t *testing.T) {
	next := strings.Repeat("b", 40)
	path := write(t, `{"$schema":"hub@1","tools":[{"id":"sk","install":{"manager":"skill","package":"o/r","version":"`+next+`"}}]}`)
	cat := func() ([]Tool, error) {
		return []Tool{{ID: "sk", Name: "Sk", Role: "r", Install: &Install{Manager: "skill", Package: "o/r", Version: strings.Repeat("a", 40)}}}, nil
	}
	c, err := loadAll(path, cat)
	if err != nil || len(c.Tools) != 1 || c.Tools[0].Install.Version != next || c.Tools[0].Name != "Sk" || c.Tools[0].Role != "r" {
		t.Fatalf("%v %+v", err, c)
	}
	if _, err := loadAll(write(t, `{"$schema":"hub@1","tools":[{"id":"new"}]}`), cat); err == nil {
		t.Error("a new tool without a role was accepted")
	}
}

// After a skill is updated, the check compares from the commit the skills CLI
// installed, not the catalog's older pin, so it no longer says it is behind.
func TestUpdatesCompareSkillsFromWhatIsInstalled(t *testing.T) {
	pin, installed := strings.Repeat("a", 40), strings.Repeat("e", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/repos/o/sk/compare/" + installed + "...HEAD":
			w.Write([]byte(`{"ahead_by":0,"commits":[]}`))
		case "/repos/o/sk/compare/" + pin + "...HEAD":
			w.Write([]byte(`{"ahead_by":4,"commits":[{"sha":"` + installed + `"}]}`))
		default:
			w.Write([]byte(`{"version":"` + strings.TrimPrefix(SkillsCLI, "skills@") + `"}`))
		}
	}))
	defer srv.Close()
	lock := filepath.Join(t.TempDir(), ".skill-lock.json")
	os.WriteFile(lock, []byte(`{"version":3,"skills":{"sk":{"commit":"`+installed+`","source":"o/sk"}}}`), 0o644)
	u := upstream{github: srv.URL, npm: srv.URL, client: srv.Client(), lock: lock}
	got := u.updates(context.Background(), []Tool{{ID: "sk", Install: &Install{Manager: "skill", Package: "o/sk", Version: pin}}}, nil, nil, nil)
	if got[0].ID != "sk" || !got[0].Current || got[0].Pinned != installed[:12] {
		t.Errorf("installed skill: %+v", got[0])
	}
}

// A tool run from a git checkout (TokenTelemetry) is fetched from its own
// remote; when it is behind, the command pulls and starts it again.
func TestUpdatesFindAGitCheckoutBehindItsRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	up := filepath.Join(root, "up")
	os.MkdirAll(up, 0o755)
	run(up, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(up, "start.sh"), []byte("#!/bin/sh\n"), 0o755)
	run(up, "add", ".")
	run(up, "commit", "-q", "-m", "one")
	run(root, "clone", "-q", up, "tool")
	os.WriteFile(filepath.Join(up, "b"), []byte("b"), 0o644)
	run(up, "add", ".")
	run(up, "commit", "-q", "-m", "two")
	dir := filepath.Join(root, "tool")
	u := upstream{git: runGit}
	got := u.updates(context.Background(), []Tool{{ID: "tt", Process: []string{dir + "/"}}, {ID: "plain"}}, nil, nil, nil)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	want := "cd " + shellQuote(dir) + " && git pull && ./start.sh"
	if runtime.GOOS == "windows" {
		// no executable bit on Windows, so start.sh is not offered, and
		// C:\… is quoted for the shell
		want = "cd " + shellQuote(dir) + " && git pull"
	}
	if x := got[0]; x.Current || x.Behind != 1 || x.What != "git checkout" || x.Command != want {
		t.Errorf("checkout: %+v", x)
	}
}
