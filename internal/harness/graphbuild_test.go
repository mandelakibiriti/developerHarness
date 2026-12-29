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

// A folder's graph is read here (files, what each declares, what imports
// what) and one cheap call names its groups. Only that folder is drawn, and
// the graph search reads it like graphify's.
func TestAFolderGraphIsBuiltAndNamedByACheapModel(t *testing.T) {
	h, root, _ := capturingRuntime(t)
	put := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	put("go.mod", "module example.com/app\n\ngo 1.22\n")
	put("server/store/store.go", "package store\n\n// Save keeps a todo.\nfunc Save(t string) error { return nil }\n\ntype Todo struct{}\n")
	put("server/api/api.go", "package api\n\nimport (\n\t\"net/http\"\n\n\t\"example.com/app/server/store\"\n)\n\nfunc Handle(w http.ResponseWriter, r *http.Request) { store.Save(\"x\") }\n")
	put("web/app.js", "import { draw } from './draw.js';\nexport function start() { draw(); }\n")
	put("web/draw.js", "export function draw() {}\n")
	put("server/node_modules/x/index.js", "export function hidden() {}\n")
	put("docs/notes.md", "# not code\n")

	var asked string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []struct{ Content string } }
		json.NewDecoder(r.Body).Decode(&in)
		asked = in.Messages[len(in.Messages)-1].Content
		reply, _ := json.Marshal(`{"groups":[{"id":0,"name":"HTTP handlers","summary":"Answers requests."},{"id":1,"name":"Todo storage","summary":"Keeps todos."}]}`)
		w.Write([]byte(`{"choices":[{"message":{"content":` + string(reply) + `}}]}`))
	}))
	defer mock.Close()
	if rec := serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"opencode","model":"big-pickle","base_url":"`+mock.URL+`/v1","api_key":"sk"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}

	rec := serveJSON(h, http.MethodPost, "/api/graph/build", `{"dir":"server","provider":"opencode","model":"big-pickle"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"files":2`) || !strings.Contains(rec.Body.String(), "2 of 2 groups named") {
		t.Fatalf("build: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(asked, "draw") || strings.Contains(asked, "hidden") || !strings.Contains(asked, "Save") || strings.Contains(asked, "keeps a todo") {
		t.Errorf("the model saw the wrong things (other folders, dependencies, or file contents):\n%s", asked)
	}
	var g struct {
		Scope string
		Nodes []struct {
			ID, Kind string
			File     string `json:"source_file"`
		}
		Links       []struct{ Source, Target, Relation string }
		Communities []struct{ Name, Folder string }
	}
	rec = serveJSON(h, http.MethodGet, "/api/graph", "")
	var wrap struct{ Graph json.RawMessage }
	json.Unmarshal(rec.Body.Bytes(), &wrap)
	json.Unmarshal(wrap.Graph, &g)
	if g.Scope != "server" || len(g.Communities) != 2 || g.Communities[0].Name != "HTTP handlers" {
		t.Errorf("graph: scope %q communities %+v", g.Scope, g.Communities)
	}
	imports := false
	for _, l := range g.Links {
		if l.Relation == "imports" && l.Source == "f:server/api/api.go" && l.Target == "f:server/store/store.go" {
			imports = true
		}
	}
	if !imports {
		t.Errorf("api.go should import store.go: %+v", g.Links)
	}
	// the code-graph search reads the folder graph
	rec = serveJSON(h, http.MethodPost, "/api/graph/search", `{"q":"Save","k":3}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "server/store/store.go") {
		t.Errorf("search: %d %s", rec.Code, rec.Body)
	}
	// a second folder, without a model: folder names; both are listed
	if rec := serveJSON(h, http.MethodPost, "/api/graph/build", `{"dir":"web"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "folders only") {
		t.Fatalf("web: %d %s", rec.Code, rec.Body)
	}
	rec = serveJSON(h, http.MethodGet, "/api/graph/scopes", "")
	if !strings.Contains(rec.Body.String(), `"slug":"server"`) || !strings.Contains(rec.Body.String(), `"selected":"web"`) {
		t.Errorf("scopes: %s", rec.Body)
	}
	for _, bad := range []string{`{"dir":"../x"}`, `{"dir":".harness"}`, `{"dir":"nope"}`, `{"dir":"docs"}`} {
		if rec := serveJSON(h, http.MethodPost, "/api/graph/build", bad); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
}
