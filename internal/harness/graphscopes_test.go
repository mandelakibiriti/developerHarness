package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Folders a level up or down from the root, graphs of nested and sibling
// folders linked to each other, and a Research topic grounded in one.
func TestGraphsLinkAndGroundAResearchTopic(t *testing.T) {
	h, root, _ := capturingRuntime(t)
	t.Setenv("HARNESS_KNOWLEDGE", filepath.Join(t.TempDir(), "knowledge"))
	put := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	put("go.mod", "module example.com/app\n\ngo 1.22\n")
	put("server/store/store.go", "package store\n\nfunc SaveTodo(t string) error { return nil }\n")
	put("server/api/api.go", "package api\n\nimport \"example.com/app/server/store\"\n\nfunc HandleTodo() { store.SaveTodo(\"x\") }\n")
	put("server/.cache/x.go", "package x\n")
	must := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}

	// folders: down from the root, up from a child, found by @name
	if b := must(serveJSON(h, "GET", "/api/graph/folders", "")); !strings.Contains(b, `"path":"server"`) || !strings.Contains(b, `"at_root":true`) {
		t.Errorf("root: %s", b)
	}
	if b := must(serveJSON(h, "GET", "/api/graph/folders?dir=server/api", "")); !strings.Contains(b, `"parent":"server"`) {
		t.Errorf("child: %s", b)
	}
	if b := must(serveJSON(h, "GET", "/api/graph/folders?dir=server", "")); strings.Contains(b, ".cache") {
		t.Errorf("hidden folder listed: %s", b)
	}
	if b := must(serveJSON(h, "GET", "/api/graph/folders?q=@sto", "")); !strings.Contains(b, `"path":"server/store"`) {
		t.Errorf("@ search: %s", b)
	}
	if rec := serveJSON(h, "GET", "/api/graph/folders?dir=../..", ""); rec.Code != 400 {
		t.Errorf("above the root: %d", rec.Code)
	}

	for _, d := range []string{"server/api", "server/store", "server"} {
		must(serveJSON(h, "POST", "/api/graph/build", `{"dir":"`+d+`"}`))
	}
	var sc struct {
		Scopes []graphScope
	}
	json.Unmarshal([]byte(must(serveJSON(h, "GET", "/api/graph/scopes", ""))), &sc)
	links := map[string][]graphLink{}
	for _, s := range sc.Scopes {
		links[s.Slug] = s.Links
	}
	has := func(from, kind, to string) bool {
		for _, l := range links[from] {
			if l.Kind == kind && l.To == to {
				return true
			}
		}
		return false
	}
	if !has("server-api", "imports", "server-store") || !has("server-store", "imported-by", "server-api") ||
		!has("server", "contains", "server-api") || !has("server-store", "within", "server") {
		t.Errorf("links: %+v", links)
	}
	if b := must(serveJSON(h, "GET", "/api/graph/folders?dir=server", "")); !strings.Contains(b, `"built":"server-api"`) {
		t.Errorf("built graphs not marked: %s", b)
	}

	// a topic linked to the api graph: its plan prompt carries the code
	must(serveJSON(h, "POST", "/api/craft", `{"domain":"app","title":"App"}`))
	must(serveJSON(h, "POST", "/api/craft/topic", `{"domain":"app","title":"How a todo is saved"}`))
	if rec := serveJSON(h, "PUT", "/api/craft/context", `{"domain":"app","topic":"how-a-todo-is-saved","graph":"nope"}`); rec.Code != 404 {
		t.Errorf("unknown graph: %d", rec.Code)
	}
	if b := must(serveJSON(h, "PUT", "/api/craft/context", `{"domain":"app","topic":"how-a-todo-is-saved","graph":"server-api"}`)); !strings.Contains(b, `"scope":"server/api"`) {
		t.Errorf("link: %s", b)
	}
	var asked string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []struct{ Content string } }
		json.NewDecoder(r.Body).Decode(&in)
		asked = in.Messages[len(in.Messages)-1].Content
		w.Write([]byte(`{"choices":[{"message":{"content":"## Goal\nx"}}]}`))
	}))
	defer mock.Close()
	must(serveJSON(h, "PUT", "/api/llm", `{"provider":"opencode","model":"m","base_url":"`+mock.URL+`/v1","api_key":"sk"}`))
	must(serveJSON(h, "POST", "/api/craft/plan", `{"domain":"app","topic":"how-a-todo-is-saved","provider":"opencode","model":"m"}`))
	if !strings.Contains(asked, "=== Code graph: server/api/") || !strings.Contains(asked, "server/api/api.go:5") {
		t.Errorf("the plan prompt has no code graph:\n%s", asked)
	}
	must(serveJSON(h, "PUT", "/api/craft/context", `{"domain":"app","topic":"how-a-todo-is-saved","graph":""}`))
	must(serveJSON(h, "POST", "/api/craft/plan", `{"domain":"app","topic":"how-a-todo-is-saved","provider":"opencode","model":"m"}`))
	if strings.Contains(asked, "Code graph") {
		t.Error("unlinked, but the graph is still in the prompt")
	}
}
