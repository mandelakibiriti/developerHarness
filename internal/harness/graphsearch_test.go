package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
)

// TestGraphSearchEndpoint verifies /api/graph/search returns ranked file:line
// hits from the code graph (the same SearchGraph the coding agents use), with
// no LLM key required for lexical search.
func TestGraphSearchEndpoint(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "graphify-out"), 0o755); err != nil {
		t.Fatal(err)
	}
	graphJSON := `{"built_at_commit":"x","nodes":[
		{"id":"n1","label":"startReview","source_file":"internal/harness/review.go","source_location":"L53","community":1},
		{"id":"n2","label":"scopeConfirmed","source_file":"internal/harness/runtime.go","source_location":"L223","community":1}
	],"links":[]}`
	if err := os.WriteFile(filepath.Join(root, "graphify-out", "graph.json"), []byte(graphJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()

	cfg := &config.Config{Schema: config.SchemaVersion, Profile: "core", Level: "beginner", Listen: "127.0.0.1:4400", Project: config.Project{Root: root}}
	rt := New(cfg, "core", home, log)
	rt.SetProject(root, filepath.Join(root, "harness.json"))
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	h := rt.Handler()

	rec := serveJSON(h, http.MethodPost, "/api/graph/search", `{"q":"review"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/graph/search = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var out struct {
		Mode string `json:"mode"`
		Hits []struct {
			File string `json:"file"`
			Line int    `json:"line"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("search response not JSON: %v", err)
	}
	if len(out.Hits) == 0 {
		t.Fatal("expected hits for query \"review\"")
	}
	if out.Hits[0].File != "internal/harness/review.go" {
		t.Fatalf("top hit = %s:%d, want internal/harness/review.go:53", out.Hits[0].File, out.Hits[0].Line)
	}
	if out.Hits[0].Line != 53 {
		t.Fatalf("top hit line = %d, want 53", out.Hits[0].Line)
	}
	if out.Mode == "" {
		t.Fatal("expected a mode field")
	}

	// A missing graph must 404, matching the existing /api/graph/query behaviour.
	empty := t.TempDir()
	rt2 := New(cfg, "core", t.TempDir(), log)
	rt2.SetProject(empty, filepath.Join(empty, "harness.json"))
	rec = serveJSON(rt2.Handler(), http.MethodPost, "/api/graph/search", `{"q":"anything"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("search without a graph = %d, want 404", rec.Code)
	}
}
