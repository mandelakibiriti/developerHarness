package harness

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/localdb"
)

func TestSendDue(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	for _, c := range []struct {
		last  string
		every time.Duration
		want  bool
	}{
		{"", time.Hour, true}, // never sent
		{at(59 * time.Minute), time.Hour, false},
		{at(time.Hour), time.Hour, true},
		{at(48 * time.Hour), 0, false}, // off: only when asked
		{"garbled", time.Hour, true},
	} {
		if got := sendDue(now, c.last, c.every); got != c.want {
			t.Errorf("last %q every %v: %v", c.last, c.every, got)
		}
	}
}

// The schedule is saved with the store remote; a bad value is refused, and leaving it out keeps it.
func TestRemotesSchedule(t *testing.T) {
	t.Setenv("HARNESS_LOCAL_CONFIG", filepath.Join(t.TempDir(), "remotes.json"))
	root := t.TempDir()
	p := filepath.Join(root, "harness.json")
	os.WriteFile(p, []byte(`{"$schema":"harness@1","tools":[]}`), 0o644)
	cfg, _ := config.Load(p)
	rt := &Runtime{cfg: cfg}
	rt.SetProject(root, p)
	put := func(body string) int {
		w := httptest.NewRecorder()
		rt.handleRemotes(w, httptest.NewRequest("PUT", "/api/remotes", strings.NewReader(body)))
		return w.Code
	}
	if put(`{"kind":"store","url":"https://s.example","project":"p","every":"6h"}`) != 200 || rt.cfg.Store.Every != "6h" {
		t.Fatalf("saved: %+v", rt.cfg.Store)
	}
	if put(`{"kind":"store","url":"https://s.example","project":"p"}`) != 200 || rt.cfg.Store.Every != "6h" {
		t.Fatal("left out keeps it")
	}
	for _, bad := range []string{"5m", "48h", "soon"} {
		if put(`{"kind":"store","url":"https://s.example","project":"p","every":"`+bad+`"}`) != 400 {
			t.Errorf("accepted %q", bad)
		}
	}
	if put(`{"kind":"store","url":"https://s.example","project":"p","every":"off"}`) != 200 || rt.cfg.Store.Every != "off" {
		t.Fatal("off")
	}
}

func TestBookkeepingIsNotAChange(t *testing.T) {
	for line, want := range map[string]bool{
		`{"ev":"history-backup","t":"x"}`: true,
		`{"ev":"remote-send"}`:            true,
		`{"ev":"gate","t":"x"}`:           false,
		`not json`:                        false,
	} {
		if bookkeeping([]byte(line)) != want {
			t.Errorf("%s", line)
		}
	}
}

// The store view says which secret the token comes from, so a preview secret and the main one are told apart.
func TestRemotesNameTheSecretFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HARNESS_LOCAL_CONFIG", filepath.Join(dir, "remotes.json"))
	t.Setenv("HARNESS_SECRET_FILE", filepath.Join(dir, "secret-preview"))
	t.Setenv("HARNESS_STORE_TOKEN", "")
	if _, err := localdb.NewSecret(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	p := filepath.Join(root, "harness.json")
	os.WriteFile(p, []byte(`{"$schema":"harness@1","tools":[]}`), 0o644)
	cfg, _ := config.Load(p)
	rt := &Runtime{cfg: cfg}
	rt.SetProject(root, p)
	w := httptest.NewRecorder()
	rt.handleRemotes(w, httptest.NewRequest("PUT", "/api/remotes", strings.NewReader(`{"kind":"store","url":"https://s.example","project":"p"}`)))
	w = httptest.NewRecorder()
	rt.handleRemotes(w, httptest.NewRequest("GET", "/api/remotes", nil))
	if !strings.Contains(w.Body.String(), `"tokenFrom":"secret"`) || !strings.Contains(w.Body.String(), "secret-preview") {
		t.Fatalf("view: %s", w.Body)
	}
}
