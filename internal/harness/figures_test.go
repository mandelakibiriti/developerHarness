package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reusePage = `root = Page("Gradient descent", "Walk downhill.", [s1, s2, s3], [q1, q2, q3, q4, q5], ["s1"])
s1 = Section("The bench", [p1, f1])
p1 = Prose("The ball stands for x.")
f1 = Figure("descent-bench", "Learning rate 0.1 from x = 0.", {"f": "(x-2)^2", "from": -1, "to": 5, "x0": 0, "rate": 0.1})
s2 = Section("Steps", [p2, d1])
p2 = Prose("Each step is the same loop.")
d1 = Diagram({"type": "loop", "steps": ["Measure", "Step", "Repeat"], "motion": "loop"}, "One step.")
s3 = Section("Example", [t1])
t1 = Table(["t", "x"], [[0, 0], [1, 0.4]])
q1 = QA("a?", "a")
q2 = QA("b?", "b")
q3 = QA("c?", "c")
q4 = QA("d?", "d")
q5 = QA("e?", "e")`

// Any model gets a figure Claude built: the prompt lists it with its props
// schema, a wrong prop goes back for repair, and the figure is drawn from the
// corrected numbers into a sandboxed frame. It stands in for the isometric
// Diagram the concept kind otherwise requires.
func TestComponentsModeDrawsAReusableFigureFromProps(t *testing.T) {
	bad := strings.Replace(reusePage, `"rate": 0.1}`, `"rate": "0.1"}`, 1)
	h, topic, asked := explainRuntime(t, bad, `f1 = Figure("descent-bench", "Learning rate 0.1 from x = 0.", {"f": "(x-2)^2", "from": -1, "to": 5, "x0": 0, "rate": 0.1})`)
	rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components","kind":"concept"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	calls := asked()
	if len(calls) != 2 {
		t.Fatalf("%d calls, want a draft and one repair", len(calls))
	}
	for _, want := range []string{"## REUSABLE FIGURES", "### descent-bench: Descent bench", "### profile-gauge", "### exploded-mechanism", `"rate":{"description"`} {
		if !strings.Contains(calls[0], want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if !strings.Contains(calls[1], "[figure-props]") || !strings.Contains(calls[1], "props.rate should be a number") {
		t.Errorf("repair did not name the wrong prop:\n%s", calls[1])
	}
	var out struct {
		File   string
		Reused []string
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	b, _ := os.ReadFile(filepath.Join(topic, out.File))
	page := string(b)
	if !strings.Contains(page, `sandbox="allow-scripts"`) || !strings.Contains(page, "Step ▸") || !strings.Contains(page, "learning rate α = 0.1") {
		t.Errorf("the descent bench was not drawn into the page")
	}
	if len(out.Reused) != 1 || out.Reused[0] != "descent-bench" {
		t.Errorf("reused %v", out.Reused)
	}
}

// A domain's own figure, in <domain>/figures/<name>/, wins over the
// harness's figure of the same name.
func TestADomainFigureWinsOverTheHarnessOne(t *testing.T) {
	h, topic, _ := explainRuntime(t, reusePage)
	domain := filepath.Dir(filepath.Dir(topic))
	dom := filepath.Join(domain, "figures", "descent-bench")
	os.MkdirAll(dom, 0o755)
	os.WriteFile(filepath.Join(dom, "figure.json"), []byte(`{"name":"descent-bench","title":"Our bench","description":"d","kinds":["concept"],"props":{"type":"object","properties":{"f":{"type":"string"},"from":{"type":"number"},"to":{"type":"number"},"x0":{"type":"number"},"rate":{"type":"number"}}}}`), 0o644)
	os.WriteFile(filepath.Join(dom, "figure.mjs"), []byte(`export function render(p, kit) { return kit.page({ title: "ours", body: "<svg></svg><p>DOMAIN BENCH " + p.rate + "</p>", script: "1" }); }`), 0o644)
	for _, f := range reusableFigures(domain, "concept") {
		if f.Name == "descent-bench" && f.From != "domain" {
			t.Errorf("descent-bench comes from %s", f.From)
		}
	}
	rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components","kind":"concept"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct{ File string }
	json.Unmarshal(rec.Body.Bytes(), &out)
	b, _ := os.ReadFile(filepath.Join(topic, out.File))
	if !strings.Contains(string(b), "DOMAIN BENCH 0.1") {
		t.Error("the domain's figure was not used")
	}
}

func TestFiguresAreListedPreviewedAndTheKitCopied(t *testing.T) {
	h, topic, _ := explainRuntime(t, reusePage)
	var list struct{ Figures []reusableFigure }
	json.Unmarshal(serveJSON(h, http.MethodGet, "/api/craft/figures?domain=ml", "").Body.Bytes(), &list)
	if len(list.Figures) != 3 || list.Figures[0].Name != "descent-bench" || list.Figures[0].From != "harness" {
		t.Fatalf("figures %+v", list.Figures)
	}
	rec := serveJSON(h, http.MethodGet, "/api/craft/figures/preview?domain=ml&name=profile-gauge", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Training loss") || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("preview %d %.200s", rec.Code, rec.Body)
	}
	if rec := serveJSON(h, http.MethodGet, "/api/craft/figures/preview?domain=ml&name=../../etc", ""); rec.Code != 404 {
		t.Errorf("unknown figure: %d", rec.Code)
	}
	if rec := serveJSON(h, http.MethodGet, "/api/craft/figures?domain=../x", ""); rec.Code != 400 {
		t.Errorf("bad domain: %d", rec.Code)
	}
	if rec := serveJSON(h, http.MethodPost, "/api/craft/figures/kit", `{"domain":"ml"}`); rec.Code != 200 {
		t.Fatalf("kit %d %s", rec.Code, rec.Body)
	}
	kitDst := filepath.Join(filepath.Dir(filepath.Dir(topic)), "figures")
	for _, f := range figureKitFiles {
		b, err := os.ReadFile(filepath.Join(kitDst, f))
		if want := "// Copied by the harness"; f == "LICENSE" {
			if err != nil || !strings.HasPrefix(string(b), "MIT License") {
				t.Errorf("LICENSE not copied")
			}
		} else if err != nil || !strings.HasPrefix(string(b), want) {
			t.Errorf("%s not copied", f)
		}
	}
	if figs := reusableFigures(filepath.Dir(kitDst), ""); len(figs) != 3 {
		t.Errorf("the kit files were taken for figures: %d", len(figs))
	}
}
