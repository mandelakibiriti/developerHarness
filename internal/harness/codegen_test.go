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

// The spec, the blueprint and Map's diagram go into one test-first prompt;
// the files come back and are written into the chosen folder only, keeping
// what is there and refusing paths that leave it.
func TestGenerateCodeWritesTheFilesInsideTheChosenFolder(t *testing.T) {
	var asked string
	files := `{"files":[` +
		`{"path":"src/todo_test.go","content":"package todo"},` +
		`{"path":"src/todo.go","content":"package todo // new"},` +
		`{"path":"src/../../evil.sh","content":"rm"},` +
		`{"path":"/etc/passwd","content":"x"},` +
		`{"path":"src/.git/config","content":"x"},` +
		`{"path":"other/x.go","content":"x"}],"test":"go test ./src/..."}`
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		asked = in.Messages[len(in.Messages)-1].Content
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": files}}}})
		w.Write(b)
	}))
	defer mock.Close()
	h, root, _ := capturingRuntime(t)
	serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"nvidia","model":"m","base_url":"`+mock.URL+`/v1","api_key":"sk"}`)
	if rec := serveJSON(h, http.MethodPost, "/api/code/generate", `{"dir":"src"}`); rec.Code != 400 {
		t.Errorf("with nothing to build from: %d", rec.Code)
	}
	write(t, root, "docs/architecture.md", "# Todo API\nA REST API over Postgres.")
	write(t, root, "floorplan/plan.json", `{"components":[{"id":"api"}]}`)
	write(t, root, "floorplan/diagrams/sequence.json", `{"type":"sequence","title":"Add a todo"}`)
	write(t, root, "src/todo.go", "package todo // mine")
	for _, bad := range []string{`{"dir":"../up"}`, `{"dir":"/abs"}`, `{"dir":".git"}`} {
		if rec := serveJSON(h, http.MethodPost, "/api/code/generate", bad); rec.Code != 400 {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	rec := serveJSON(h, http.MethodPost, "/api/code/generate", `{"dir":"src","language":"Go"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, want := range []string{"test first", "Todo API", "floorplan/plan.json", "Add a todo", "Language: Go", "under src/"} {
		if !strings.Contains(asked, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	var out struct{ Written, Skipped, Refused []string }
	json.Unmarshal(rec.Body.Bytes(), &out)
	if strings.Join(out.Written, ",") != "src/todo_test.go" || strings.Join(out.Skipped, ",") != "src/todo.go" || len(out.Refused) != 4 {
		t.Errorf("written %v skipped %v refused %v", out.Written, out.Skipped, out.Refused)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "src", "todo.go")); string(b) != "package todo // mine" {
		t.Error("an existing file was overwritten")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil.sh")); err == nil {
		t.Error("a file was written outside the project")
	}
	rec = serveJSON(h, http.MethodPost, "/api/code/generate", `{"dir":"src","overwrite":true}`)
	if b, _ := os.ReadFile(filepath.Join(root, "src", "todo.go")); !strings.Contains(string(b), "new") {
		t.Errorf("overwrite was asked for: %s", rec.Body)
	}
	src := serveJSON(h, http.MethodGet, "/api/code/sources?dir=app", "").Body.String()
	if !strings.Contains(src, `"diagrams":["sequence"]`) || !strings.Contains(src, "run the tests, and fix the code") || !strings.Contains(src, "under app/") {
		t.Errorf("sources: %.300s", src)
	}
}

// Run tests, send the failure back, run again: the fix loop, a click each.
func TestGeneratedCodeIsTestedAndFixed(t *testing.T) {
	var asked string
	fixed := `{"files":[{"path":"src/add.go","content":"package add\n\nfunc Add(a, b int) int { return a + b }\n"}]}`
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		asked = in.Messages[len(in.Messages)-1].Content
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": fixed}}}})
		w.Write(b)
	}))
	defer mock.Close()
	h, root, _ := capturingRuntime(t)
	serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"nvidia","model":"m","base_url":"`+mock.URL+`/v1","api_key":"sk"}`)
	write(t, root, "docs/spec.md", "Add two numbers.")
	write(t, root, "src/go.mod", "module add\n\ngo 1.21\n")
	write(t, root, "src/add.go", "package add\n\nfunc Add(a, b int) int { return a - b }\n")
	write(t, root, "src/add_test.go", "package add\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {\n\tif Add(2, 3) != 5 {\n\t\tt.Fatal(\"2+3 is not 5\")\n\t}\n}\n")
	var res struct {
		Command, Output string
		ExitCode        int `json:"exit_code"`
	}
	rec := serveJSON(h, http.MethodPost, "/api/code/test", `{"dir":"src"}`)
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.ExitCode == 0 || res.Command != "go test ./..." || !strings.Contains(res.Output, "2+3 is not 5") {
		t.Fatalf("first run: %d %s", rec.Code, rec.Body)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/code/generate", `{"dir":"src","fix":`+mustJSON(res.Output)+`}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"written":["src/add.go"]`) {
		t.Fatalf("fix: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(asked, "2+3 is not 5") || !strings.Contains(asked, "--- src/add.go") || !strings.Contains(asked, "return a - b") {
		t.Errorf("the fix prompt lacks the failure or the files:\n%.400s", asked)
	}
	rec = serveJSON(h, http.MethodPost, "/api/code/test", `{"dir":"src"}`)
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.ExitCode != 0 {
		t.Errorf("after the fix: %s", rec.Body)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/code/test", `{"dir":"docs"}`); rec.Code != 400 {
		t.Errorf("a folder with no tests: %d", rec.Code)
	}
}

func mustJSON(s string) string { b, _ := json.Marshal(s); return string(b) }
