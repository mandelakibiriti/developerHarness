package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const draftPage = `root = Page("Gradient descent", "Walk downhill.", [s1, s2, s3], [q1, q2, q3, q4, q5], ["s1", "s9"])
s1 = Section("What it is", [p1, d1])
p1 = Prose("Step **downhill**.")
d1 = Diagram({"type": "loop", "steps": ["Measure", "Step", "Repeat"], "motion": "loop"}, "One step.")
s2 = Section("Step size", [p2, d2])
p2 = Prose("Alpha sets the step.")
d2 = Diagram({"type": "blob"}, "Bad type.")
s3 = Section("Example", [t1])
t1 = Table(["t", "x"], [[0, 0], [1, 0.4]])
q1 = QA("a?", "a")
q2 = QA("b?", "b")
q3 = QA("c?", "c")
q4 = QA("d?", "d")
q5 = QA("e?", "e")`

// explainRuntime is a runtime with one topic of notes, a fake seecode skill,
// and a model that answers with the scripted replies in turn.
func explainRuntime(t *testing.T, replies ...string) (h http.Handler, topic string, asked func() []string) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	knowledge := t.TempDir()
	t.Setenv("HARNESS_KNOWLEDGE", knowledge)
	seecode, _ := filepath.Abs(filepath.Join("testdata", "seecode"))
	t.Setenv("HARNESS_SEECODE", seecode)
	topic = filepath.Join(knowledge, "ml", "topics", "gd")
	os.MkdirAll(topic, 0o755)
	os.WriteFile(filepath.Join(knowledge, "ml", "curriculum.json"), []byte(`{"schema":1,"domain":"ml","title":"ML","topics":[{"id":"gd","title":"GD"}]}`), 0o644)
	os.WriteFile(filepath.Join(topic, "notes.md"), []byte("Gradient descent steps against the slope."), 0o644)
	os.WriteFile(filepath.Join(topic, "sources.json"), []byte(`[{"title":"DL book","url":"https://example.org/dl","publisher":"MIT Press","date":"2016"}]`), 0o644)
	h, _, _ = capturingRuntime(t)
	var mu sync.Mutex
	var got []string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		got = append(got, in.Messages[len(in.Messages)-1].Content)
		reply := replies[min(len(got), len(replies))-1]
		mu.Unlock()
		enc, _ := json.Marshal(reply)
		w.Write([]byte(`{"choices":[{"message":{"content":` + string(enc) + `}}]}`))
	}))
	t.Cleanup(mock.Close)
	if rec := serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"nvidia","model":"m","base_url":"`+mock.URL+`/v1","api_key":"sk"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	return h, topic, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

func TestComponentsModeRepairsWhatTheCompilerReports(t *testing.T) {
	h, topic, asked := explainRuntime(t, "```openui\n"+draftPage+"\n```",
		`d2 = Diagram({"type": "flowchart", "nodes": [{"id": "a", "label": "A"}]}, "Fixed.")
root = Page("Gradient descent", "Walk downhill.", [s1, s2, s3], [q1, q2, q3, q4, q5], ["s1"])`)
	rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	calls := asked()
	if len(calls) != 2 {
		t.Fatalf("want a draft and one repair, got %d calls", len(calls))
	}
	if !strings.Contains(calls[0], "openui-lang") || !strings.Contains(calls[0], "# loop") || !strings.Contains(calls[0], "- s1: DL book (MIT Press, 2016)") || !strings.Contains(calls[0], "steps against the slope") {
		t.Errorf("the first prompt lacks the language, the installed seecode types, the sources or the notes:\n%.600s", calls[0])
	}
	for _, want := range []string{"d2 [E_TYPE]", "use one of: loop, flowchart", `source "s9" is not in the SOURCES list`} {
		if !strings.Contains(calls[1], want) {
			t.Errorf("repair prompt lacks %q:\n%s", want, calls[1])
		}
	}
	var out struct {
		File   string
		Mode   string
		Rounds int
		Rubric kitRubric
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out.File != "explainer.html" || out.Mode != "components" || out.Rounds != 1 || out.Rubric.Diagrams != 2 || out.Rubric.Sources != 1 {
		t.Errorf("response %+v", out)
	}
	page, _ := os.ReadFile(filepath.Join(topic, out.File))
	for _, want := range []string{`name="harness-generated-by"`, "<h2>Step size</h2>", "<strong>downhill</strong>", "srcdoc=", `data-type=&quot;flowchart&quot;`, `data-watermark=&quot;false&quot;`, "https://example.org/dl", "<h2>Check yourself</h2>"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestComponentsModeRefusesAPageThatStaysThin(t *testing.T) {
	thin := `root = Page("GD", "x", [s1], [q1], ["s1"])
s1 = Section("Only", [p1])
p1 = Prose("Words only.")
q1 = QA("a?", "a")`
	h, topic, asked := explainRuntime(t, thin)
	rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components"}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "at least 2 diagrams") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := len(asked()); n != 1+explainerRounds {
		t.Errorf("want the draft and %d repairs, got %d calls", explainerRounds, n)
	}
	if _, err := os.Stat(filepath.Join(topic, "explainer.html")); err == nil {
		t.Error("a thin page was written")
	}
}

func TestComponentsModeNeedsNodeAndSeecode(t *testing.T) {
	h, _, asked := explainRuntime(t, draftPage)
	t.Setenv("PATH", t.TempDir())
	if rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "Node.js") {
		t.Errorf("no node: %d %s", rec.Code, rec.Body)
	}
	t.Setenv("HARNESS_SEECODE", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "seecode") {
		t.Errorf("no seecode: %d %s", rec.Code, rec.Body)
	}
	if len(asked()) != 0 {
		t.Error("the model was called without a way to draw the page")
	}
}
