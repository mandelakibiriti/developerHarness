package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
)

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Linear Algebra":       "linear-algebra",
		"  Gradient  Descent!": "gradient-descent",
		"../etc/passwd":        "etc-passwd",
		"C++ & Rust":           "c-rust",
		"!!!":                  "",
		"":                     "",
	} {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreateDomainAndTopic(t *testing.T) {
	root := t.TempDir()
	if err := createDomain(root, "math", "Mathematics"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"curriculum.json", "README.md", "AGENTS.md", "index.html", "publish.sh", "vercel.json", "topics/.gitkeep", "kit/reader.js", "kit/reader.css", "api/nvidia.js"} {
		if _, err := os.Stat(filepath.Join(root, "math", f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	// the domain itself comes from the site that owns the path, never from the repo
	if _, err := os.Stat(filepath.Join(root, "math", "CNAME")); err == nil {
		t.Error("a CNAME file would take the domain away from the path")
	}
	pub, _ := os.ReadFile(filepath.Join(root, "math", "publish.sh"))
	for _, private := range []string{"notes.md", "sources.json", "build/"} {
		if strings.Contains(string(pub), private) {
			t.Errorf("publish.sh mentions private material %q", private)
		}
	}
	var vc struct {
		Build  string `json:"buildCommand"`
		Output string `json:"outputDirectory"`
	}
	vb, _ := os.ReadFile(filepath.Join(root, "math", "vercel.json"))
	if err := json.Unmarshal(vb, &vc); err != nil || vc.Build != "sh publish.sh" || vc.Output != "_site" {
		t.Errorf("vercel.json must serve only what publish.sh stages: %+v %v", vc, err)
	}
	if !errors.Is(createDomain(root, "math", ""), errExists) {
		t.Error("an existing domain was overwritten")
	}
	for _, bad := range []string{"../x", "A", "a b", "", ".hidden", strings.Repeat("a", 41)} {
		if createDomain(root, bad, "") == nil {
			t.Errorf("domain %q accepted", bad)
		}
	}

	id, err := createTopic(root, "math", "Gradient Descent")
	if err != nil || id != "gradient-descent" {
		t.Fatalf("createTopic: %q %v", id, err)
	}
	if _, err := createTopic(root, "math", "gradient descent"); !errors.Is(err, errExists) {
		t.Errorf("duplicate topic: %v", err)
	}
	if _, err := createTopic(root, "nope", "x"); err == nil {
		t.Error("topic in an unknown domain accepted")
	}
	if _, err := createTopic(root, "math", "///"); err == nil {
		t.Error("a topic with no usable name accepted")
	}

	d := listDomains(root)
	if len(d) != 1 || len(d[0].Topics) != 1 || d[0].Topics[0].Notes || d[0].Topics[0].Explainer || d[0].Topics[0].Build {
		t.Fatalf("fresh listing: %+v", d)
	}
	td := filepath.Join(root, "math", "topics", "gradient-descent")
	os.WriteFile(filepath.Join(td, "notes.md"), []byte(strings.Repeat("real notes ", 40)), 0o644)
	os.WriteFile(filepath.Join(td, "sources.json"), []byte(`[{"title":"a"},{"title":"b"}]`), 0o644)
	os.WriteFile(filepath.Join(td, "explainer.html"), []byte("<html>"), 0o644)
	os.WriteFile(filepath.Join(td, "build", "main.go"), []byte("package x"), 0o644)
	got := listDomains(root)[0].Topics[0]
	if !got.Notes || got.Sources != 2 || !got.Explainer || !got.Build {
		t.Errorf("worked listing: %+v", got)
	}
}

func TestCraftEndpointStaysInsideTheKnowledgeRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "knowledge")
	t.Setenv("HARNESS_KNOWLEDGE", root)
	home := t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cfg := &config.Config{Schema: config.SchemaVersion, Profile: "core", Listen: "127.0.0.1:4400"}
	rt := New(cfg, "core", home, log)
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	h := rt.Handler()
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Host = "127.0.0.1:4400"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := post("/api/craft", `{"domain":"../escape","title":"X"}`); rec.Code != 200 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape")); err == nil {
		t.Fatal("a domain was created outside the knowledge root")
	}
	if _, err := os.Stat(filepath.Join(root, "escape", "curriculum.json")); err != nil {
		t.Errorf("the cleaned name was not used: %v", err)
	}
	if c := post("/api/craft", `{"domain":"escape"}`).Code; c != 409 {
		t.Errorf("duplicate: %d", c)
	}
	if c := post("/api/craft/topic", `{"domain":"../x","title":"t"}`).Code; c != 400 {
		t.Errorf("bad domain for a topic: %d", c)
	}
	if rec := post("/api/craft/topic", `{"domain":"escape","title":"Intro"}`); rec.Code != 200 {
		t.Errorf("topic: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/craft", nil)
	req.Host = "127.0.0.1:4400"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var list struct {
		Domains []domainState `json:"domains"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Domains) != 1 || len(list.Domains[0].Topics) != 1 {
		t.Errorf("listing: %v %s", err, rec.Body.String())
	}
}

func TestPublishStagesOnlyPublicFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("publish.sh runs on Vercel's Linux build image")
	}
	root := t.TempDir()
	if err := createDomain(root, "math", "Mathematics"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "math")
	for rel, body := range map[string]string{
		"topics/done/explainer.html":    "<p>public</p>",
		"topics/done/assets/fig.svg":    "<svg/>",
		"topics/done/notes.md":          "private",
		"topics/done/sources.json":      "[]",
		"topics/done/build/main.go":     "package main",
		"topics/draft/notes.md":         "private",
		"topics/draft/build/evidence/x": "raw",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "publish.sh")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("publish.sh: %v\n%s", err, out)
	}
	var got []string
	filepath.WalkDir(filepath.Join(dir, "_site"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(filepath.Join(dir, "_site"), p)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	want := "curriculum.json index.html kit/reader.css kit/reader.js published.json topics/done/assets/fig.svg topics/done/explainer.html"
	if strings.Join(got, " ") != want {
		t.Errorf("_site holds %v, want %s", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "_site", "published.json")); strings.TrimSpace(string(b)) != `{"done":["explainer.html"]}` {
		t.Errorf("published.json = %s", b)
	}
}

func TestPathsUnderHomeAreShownFromHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	for in, want := range map[string]string{
		filepath.Join(home, "knowledge", "math"): "~/knowledge/math",
		home:                                     "~",
		filepath.Join(home+"x", "math"):          filepath.Join(home+"x", "math"), // a sibling, not inside
	} {
		if got := homeRel(in); got != want {
			t.Errorf("homeRel(%q) = %q, want %q", in, got, want)
		}
	}
	outside := filepath.Join(filepath.Dir(home), "elsewhere")
	if got := homeRel(outside); got != outside {
		t.Errorf("outside home: %q", got)
	}
}

func TestPublishShipsEveryExplainerVersion(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	for _, f := range []string{"index.html", "curriculum.json", "topics/a/explainer.html", "topics/a/explainer-2.html", "topics/a/explainer-10.html",
		"topics/a/explainer-x.html", "topics/a/notes.md", "topics/b/explainer-3.html", "topics/c/notes.md"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	os.WriteFile(filepath.Join(dir, "publish.sh"), []byte(craftPublish), 0o755)
	cmd := exec.Command(sh, "publish.sh")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "_site", "published.json"))
	if got := string(bytes.TrimSpace(b)); got != `{"a":["explainer.html","explainer-2.html","explainer-10.html"],"b":["explainer-3.html"]}` {
		t.Errorf("published.json = %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "_site", "topics", "a", "notes.md")); err == nil {
		t.Error("notes were published")
	}
}

func TestGitRemoteIsReadFromConfig(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	for cfg, want := range map[string]string{
		"[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://github.com/you/machine-learning.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n": "github.com/you/machine-learning",
		"[remote \"origin\"]\n\turl = git@github.com:you/ml.git\n": "github.com/you/ml",
		"[remote \"upstream\"]\n\turl = https://github.com/x/y\n":  "",
	} {
		os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(cfg), 0o644)
		if got := gitRemote(dir); got != want {
			t.Errorf("%q: got %q want %q", cfg, got, want)
		}
	}
}

func TestReaderKitUpdatesOnlyItsOwnFiles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HARNESS_KNOWLEDGE", root)
	if err := createDomain(root, "ml", "Machine <Learning>"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "ml")
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("old landing page"), 0o644)
	os.WriteFile(filepath.Join(dir, "topics", "notes.md"), []byte("mine"), 0o644)
	log, err := events.Open(filepath.Join(t.TempDir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	rt := &Runtime{log: log}
	for body, want := range map[string]int{`{"domain":"ml"}`: 200, `{"domain":"nope"}`: 404, `{"domain":"../x"}`: 400} {
		w := httptest.NewRecorder()
		rt.handleCraftKit(w, httptest.NewRequest("POST", "/api/craft/kit", strings.NewReader(body)))
		if w.Code != want {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	idx, _ := os.ReadFile(filepath.Join(dir, "index.html"))
	if !strings.Contains(string(idx), "kit/reader.js") || !strings.Contains(string(idx), "<title>Machine &lt;Learning&gt;</title>") {
		t.Errorf("index.html is not the reader:\n%.300s", idx)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "topics", "notes.md")); string(b) != "mine" {
		t.Error("the update touched the domain's own files")
	}
	if d := listDomains(root); len(d) != 1 || !d[0].Reader {
		t.Errorf("domain not marked as using the reader: %+v", d)
	}
}
