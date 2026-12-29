package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	localNow = func(context.Context, Update) string { return "" }
	os.Exit(m.Run())
}

// An update made outside the hub clears its chip without a new check: a
// skill moved on in the lock file, an npm package or brew formula at the
// newer version. A package still older keeps it.
func TestUpdatesMadeElsewhereClearWithoutANewCheck(t *testing.T) {
	check := func(context.Context, []Tool) []Update {
		return []Update{
			{ID: "seecode", What: "skill commit", Pinned: "aaaa", Latest: "bbbb", Command: "npx skills add …", Run: [][]string{{"npx"}}},
			{ID: "trail", What: "npm version", Pinned: "0.1.7", Latest: "0.2.0", Package: "@x/trail", Run: [][]string{{"npm"}}},
			{ID: "rtk", What: "Homebrew", Pinned: "installed", Latest: "0.9.1", Package: "rtk", Run: [][]string{{"brew"}}},
			{ID: "goose", What: "npm version", Pinned: "1.0.0", Latest: "1.2.0", Package: "goose", Run: [][]string{{"npm"}}},
		}
	}
	s := newUpdateStore(t.TempDir(), check)
	s.local = func(_ context.Context, u Update) string {
		return map[string]string{"seecode": "cccc", "trail": "0.2.0", "rtk": "0.9.1", "goose": "1.1.0"}[u.ID]
	}
	s.run(context.Background(), nil)
	r := s.report()
	if r.Available != 1 {
		t.Fatalf("available %d, want 1 (goose): %+v", r.Available, r.Updates)
	}
	for _, u := range r.Updates {
		if u.ID != "goose" && (u.newer() || u.Command != "" || len(u.Run) > 0) {
			t.Errorf("%s still offers an update: %+v", u.ID, u)
		}
		if u.ID == "goose" && (!u.newer() || u.Pinned != "1.1.0") {
			t.Errorf("goose: %+v", u)
		}
	}
	if err := s.apply("trail"); err != errNoUpdate {
		t.Errorf("Update now ran for an updated tool: %v", err)
	}
}

// A check saved by an older harness has no folder for a checkout: it is due
// now (the hub checks again at start) and Update now never runs its steps
// in the hub's own folder.
func TestAnOldCheckWithoutFoldersIsCheckedAgain(t *testing.T) {
	dir := t.TempDir()
	old := UpdateReport{CheckedAt: time.Now().UTC(), Available: 1, Updates: []Update{
		{ID: "artex", What: "git checkout", Pinned: "56d383ab7de5", Latest: "14630a77b5d7", Behind: 576, Run: [][]string{{"git", "pull", "--ff-only"}}},
	}}
	b, _ := json.Marshal(old)
	os.WriteFile(filepath.Join(dir, "updates.json"), b, 0o600)
	s := newUpdateStore(dir, func(context.Context, []Tool) []Update { return nil })
	if !s.due(time.Now()) {
		t.Error("an old check without the checkout's folder is not due")
	}
	if err := s.apply("artex"); err != errNoUpdate {
		t.Errorf("Update now would run git pull in the hub's folder: %v", err)
	}
	s.run(context.Background(), nil)
	if s.due(time.Now()) {
		t.Error("still due after a new check")
	}
}

// A full check compares an npm tool with the version installed, not the
// catalog's pin, so an update does not come back with the next check.
func TestNpmIsComparedWithWhatIsInstalled(t *testing.T) {
	u := upstream{npmLocal: func(context.Context, string) string { return "0.2.0" }}
	srv := fakeNPM(t, "0.2.0")
	u.npm, u.client = srv.URL, srv.Client()
	tools := []Tool{{ID: "trail", Install: &Install{Manager: "npm", Package: "@x/trail", Version: "0.1.7"}}}
	got := u.updates(context.Background(), tools, nil, nil, nil)
	if len(got) != 1 || !got[0].Current || got[0].Pinned != "0.2.0" {
		t.Errorf("%+v", got)
	}
}

func fakeNPM(t *testing.T, latest string) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"` + latest + `"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The skills CLI is pinned in the harness: a newer one is shown as a note,
// never counted or offered as an update.
func TestTheHarnessPinIsANoteNotAnUpdate(t *testing.T) {
	srv := fakeNPM(t, "1.13.0")
	u := upstream{npm: srv.URL, client: srv.Client(), github: srv.URL}
	tools := []Tool{{ID: "s", Install: &Install{Manager: "skill", Package: "a/b", Version: "x"}}}
	var cli Update
	for _, x := range u.updates(context.Background(), tools, nil, nil, nil) {
		if x.ID == "skills-cli" {
			cli = x
		}
	}
	if !cli.Info || cli.newer() || cli.Latest != "1.13.0" {
		t.Errorf("%+v", cli)
	}
	s := newUpdateStore(t.TempDir(), func(context.Context, []Tool) []Update { return []Update{cli} })
	if r, _ := s.run(context.Background(), nil); r.Available != 0 {
		t.Errorf("counted: %d", r.Available)
	}
}
