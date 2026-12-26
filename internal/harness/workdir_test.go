package harness

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestResolveWorkdirStaysInHomeAndOutOfHiddenFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // Windows reads the home folder from here
	for _, d := range []string{"code/app", ".ssh", "code/.git"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	real, _ := filepath.EvalSymlinks(home)
	app := filepath.Join(real, "code", "app")
	proj := t.TempDir() // outside home, but it is the project
	ok := map[string]string{
		"cd ~/code/app":      app,
		"~/code/app/":        app,
		"app":                app, // relative to the current folder, like cd
		"cd \"" + app + "\"": app,
		proj:                 "",
	}
	for in, want := range ok {
		got, err := resolveWorkdir(in, filepath.Join(real, "code"), proj)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if want == "" {
			want, _ = filepath.EvalSymlinks(proj)
		}
		if got != want {
			t.Errorf("%q: got %s, want %s", in, got, want)
		}
	}
	for _, in := range []string{"", "cd ~/.ssh", "~/code/.git", "~/missing"} {
		if got, err := resolveWorkdir(in, filepath.Join(real, "code"), proj); err == nil {
			t.Errorf("%q: allowed as %s", in, got)
		}
	}
	// outside the home folder is fine when this user can read it
	other := t.TempDir()
	if _, err := resolveWorkdir(other, real, proj); err != nil {
		t.Errorf("readable folder outside home: %v", err)
	}
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		locked := filepath.Join(real, "locked")
		os.Mkdir(locked, 0o000)
		defer os.Chmod(locked, 0o755)
		if _, err := resolveWorkdir(locked, real, proj); err == nil {
			t.Error("a folder this user cannot read was allowed")
		}
	}
}

func TestHTMLPageCutsTheDocumentOut(t *testing.T) {
	if got := htmlPage("Here it is:\n```html\n<!DOCTYPE html><html><body>x</body></html>\n```"); got != "<!DOCTYPE html><html><body>x</body></html>" {
		t.Errorf("got %q", got)
	}
	if htmlPage("no page here") != "" || htmlPage("</html> then <html>") != "" {
		t.Error("a reply without a page gave one")
	}
}

func TestCraftPageIsSandboxed(t *testing.T) {
	k := t.TempDir()
	t.Setenv("HARNESS_KNOWLEDGE", k)
	dir := filepath.Join(k, "math", "topics", "sets")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "explainer.html"), []byte("<html>hi</html>"), 0o644)
	rt := &Runtime{}
	rec := httptest.NewRecorder()
	rt.handleCraftPage(rec, httptest.NewRequest("GET", "/api/craft/page?domain=math&topic=sets", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Security-Policy"), "sandbox allow-scripts;") {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}
	for _, q := range []string{"domain=..&topic=sets", "domain=math&topic=../../x"} {
		rec = httptest.NewRecorder()
		rt.handleCraftPage(rec, httptest.NewRequest("GET", "/api/craft/page?"+q, nil))
		if rec.Code != 400 {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
}

func TestLearnTopicFindsTheTopicAFolderIsIn(t *testing.T) {
	k := t.TempDir()
	t.Setenv("HARNESS_KNOWLEDGE", k)
	real, _ := filepath.EvalSymlinks(k)
	if d, tp, ok := learnTopic(filepath.Join(real, "math", "topics", "sets", "build")); !ok || d != "math" || tp != "sets" {
		t.Errorf("got %q %q %v", d, tp, ok)
	}
	for _, p := range []string{real, filepath.Join(real, "math"), filepath.Join(real, "math", "notes", "x"), t.TempDir()} {
		if _, _, ok := learnTopic(p); ok {
			t.Errorf("%s: matched", p)
		}
	}
}

func TestExplainersAreAppendOnly(t *testing.T) {
	dir := t.TempDir()
	if n := nextExplainer(dir); n != "explainer.html" {
		t.Fatalf("first: %s", n)
	}
	for _, f := range []string{"explainer.html", "explainer-2.html", "explainer-10.html", "notes.md", "explainer.prev.html"} {
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	if n := nextExplainer(dir); n != "explainer-3.html" {
		t.Errorf("next: %s", n)
	}
	got := strings.Join(explainerVersions(dir), ",")
	if got != "explainer.html,explainer-10.html,explainer-2.html" {
		t.Errorf("versions: %s", got)
	}
}

func TestTextOnlyExplainersAreRefused(t *testing.T) {
	if hasFigure("<html><body><p>words</p></body></html>") || !hasFigure("<html><SVG viewBox='0 0 1 1'></svg></html>") || !hasFigure("<canvas id=c>") {
		t.Error("hasFigure")
	}
}

func TestExplainersSayWhichModelWroteThem(t *testing.T) {
	at := time.Date(2026, 12, 26, 16, 40, 31, 0, time.UTC)
	got := stampPage("<!DOCTYPE html><html><HEAD lang=x><title>t</title></head></html>", callMeta{"c1", "nvidia", "nemotron"}, at)
	want := `<HEAD lang=x>` + "\n" + `<meta name="harness-generated-by" content="nvidia/nemotron · harness Explain · call c1 · 2026-12-26T16:40:31Z">`
	if !strings.Contains(got, want) {
		t.Fatal(got)
	}
	if !strings.HasPrefix(stampPage("<svg></svg>", callMeta{}, at), `<meta name="harness-generated-by"`) {
		t.Error("no head: stamp first")
	}
}
