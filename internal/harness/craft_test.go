package harness

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	for _, f := range []string{"curriculum.json", "README.md", "AGENTS.md", "index.html", ".nojekyll", ".github/workflows/pages.yml", "topics/.gitkeep"} {
		if _, err := os.Stat(filepath.Join(root, "math", f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	// the domain itself comes from the site that owns the path, never from the repo
	if _, err := os.Stat(filepath.Join(root, "math", "CNAME")); err == nil {
		t.Error("a CNAME file would take the domain away from the path")
	}
	wf, _ := os.ReadFile(filepath.Join(root, "math", ".github/workflows/pages.yml"))
	for _, private := range []string{"notes.md", "sources.json", "build/"} {
		if strings.Contains(string(wf), private) {
			t.Errorf("the Pages workflow mentions private material %q", private)
		}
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
