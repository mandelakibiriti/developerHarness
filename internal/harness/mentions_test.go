package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
)

// capturingRuntime serves a mock LLM that records the system prompt of every call.
func capturingRuntime(t *testing.T) (h http.Handler, root string, systems func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		for _, m := range in.Messages {
			if m.Role == "system" {
				got = append(got, m.Content)
			}
		}
		mu.Unlock()
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"components\":[]}"}}]}`))
	}))
	t.Cleanup(mock.Close)
	home, root := t.TempDir(), t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	cfg := &config.Config{Schema: config.SchemaVersion, Profile: "core", Level: "beginner",
		Listen: "127.0.0.1:4400", Project: config.Project{Root: root}}
	rt := New(cfg, "core", home, log)
	rt.SetProject(root, filepath.Join(root, "harness.json"))
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	h = rt.Handler()
	if rec := serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"nvidia","model":"m","base_url":"`+mock.URL+`/v1","api_key":"sk"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	return h, root, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBlueprintIsGroundedInDocs(t *testing.T) {
	h, root, systems := capturingRuntime(t)
	write(t, root, "docs/spec/ledger.md", "LEDGER-SPEC-MARKER")
	write(t, root, "docs/design/auth.md", "AUTH-DESIGN-MARKER")
	if rec := serveJSON(h, http.MethodPost, "/api/floorplan/generate", `{"goal":"Review the docs folder"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	sys := strings.Join(systems(), "\n")
	for _, want := range []string{"LEDGER-SPEC-MARKER", "AUTH-DESIGN-MARKER"} {
		if !strings.Contains(sys, want) {
			t.Errorf("blueprint prompt lacks %s", want)
		}
	}
}

func TestAtMentionFocusesOnChosenFiles(t *testing.T) {
	h, root, systems := capturingRuntime(t)
	write(t, root, "docs/spec/ledger.md", "LEDGER-SPEC-MARKER")
	write(t, root, "docs/design/auth.md", "AUTH-DESIGN-MARKER")
	write(t, root, "src/main.go", "package main // MAIN-MARKER")
	write(t, root, ".env", "SECRET-MARKER")
	write(t, root, "docs/blob.bin", "bin\x00ary")

	body := func(text string) string {
		b, _ := json.Marshal(map[string]any{"mode": "architect", "messages": []map[string]string{{"role": "user", "content": text}}})
		return string(b)
	}
	// folder + file mention; .env, traversal and a missing path are refused or ignored
	serveJSON(h, http.MethodPost, "/api/chat", body("review @docs/spec and @src/main.go also @.env @../x @nope.md email a@b.com"))
	// "mode":"architect" with no mention still gets all docs
	serveJSON(h, http.MethodPost, "/api/chat", body("plain question"))
	s := systems()
	if len(s) != 2 {
		t.Fatalf("got %d calls", len(s))
	}
	if !strings.Contains(s[0], "LEDGER-SPEC-MARKER") || !strings.Contains(s[0], "MAIN-MARKER") {
		t.Error("mentioned folder/file contents missing")
	}
	if strings.Contains(s[0], "AUTH-DESIGN-MARKER") {
		t.Error("unmentioned doc leaked into a focused prompt")
	}
	if strings.Contains(s[0], "SECRET-MARKER") {
		t.Error(".env was read")
	}
	if !strings.Contains(s[1], "AUTH-DESIGN-MARKER") || !strings.Contains(s[1], "LEDGER-SPEC-MARKER") {
		t.Error("unfocused architect call should see all docs")
	}
}

func TestMentionsPicker(t *testing.T) {
	h, root, _ := capturingRuntime(t)
	write(t, root, "docs/spec/ledger.md", "x")
	write(t, root, "docs/design/auth.md", "x")
	write(t, root, "node_modules/pkg/ledger.js", "x")
	write(t, root, ".env", "x")
	write(t, root, ".harness/llm.json", "x")

	hits := func(q string) []mentionHit {
		var out struct{ Hits []mentionHit }
		json.Unmarshal(serveJSON(h, http.MethodGet, "/api/mentions?q="+q, "").Body.Bytes(), &out)
		return out.Hits
	}
	got := hits("ledg")
	if len(got) != 1 || got[0].Path != "docs/spec/ledger.md" {
		t.Errorf("ledg = %+v", got)
	}
	var sawDocs bool
	for _, x := range hits("") {
		if x.Path == "docs" && x.IsDir {
			sawDocs = true
		}
		if strings.Contains(x.Path, ".env") || strings.Contains(x.Path, "node_modules") || strings.Contains(x.Path, ".harness") {
			t.Errorf("picker leaked %s", x.Path)
		}
	}
	if !sawDocs {
		t.Error("empty query should list the docs folder")
	}
}
