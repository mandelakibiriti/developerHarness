package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBrowserMain stands in for headless Chrome: it writes a small PNG where
// --screenshot= asks, after checking the page it was given exists.
func fakeBrowserMain(args []string) int {
	var out, page string
	for _, a := range args {
		if strings.HasPrefix(a, "--screenshot=") {
			out = strings.TrimPrefix(a, "--screenshot=")
		}
		if strings.HasPrefix(a, "file://") {
			page = strings.SplitN(strings.TrimPrefix(a, "file://"), "#", 2)[0]
		}
	}
	if _, err := os.Stat(filepath.FromSlash(strings.TrimPrefix(page, "/"))); err != nil {
		if _, err := os.Stat(filepath.FromSlash(page)); err != nil {
			return 3
		}
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 200)...)
	if os.WriteFile(out, png, 0o600) != nil {
		return 2
	}
	return 0
}

// With a vision model chosen, each figure of a clean page is photographed and
// shown to it with the caption; what it sees goes back for one repair round.
func TestTheImageCheckSendsWhatItSeesBackForRepair(t *testing.T) {
	exe, _ := os.Executable()
	t.Setenv("HARNESS_BROWSER", exe)
	t.Setenv("FAKE_BROWSER", "1")
	fixed := `f1 = Figure("descent-bench", "Learning rate 0.1 from x = 0, with the ball in front.", {"f": "(x-2)^2", "from": -1, "to": 5, "x0": 0, "rate": 0.1})`
	h, topic, asked := explainRuntime(t, reusePage,
		`{"problems": ["the ball is hidden behind the curve"]}`, `{"problems": []}`, fixed)
	if rec := serveJSON(h, http.MethodPut, "/api/llm/vision", `{"provider":"nvidia","model":"vl-model"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"model":"vl-model"`) {
		t.Fatalf("vision: %d %s", rec.Code, rec.Body)
	}
	rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components","kind":"concept"}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	calls := asked()
	// draft, then one look per figure (the bench and the loop diagram), then the repair
	if len(calls) != 4 {
		t.Fatalf("%d calls", len(calls))
	}
	if !strings.Contains(calls[1], `"type":"image_url"`) || !strings.Contains(calls[1], "data:image/png;base64,") || !strings.Contains(calls[1], "Learning rate 0.1 from x = 0.") {
		t.Errorf("the figure was not shown to the vision model with its caption:\n%.300s", calls[1])
	}
	if !strings.Contains(calls[3], "[image-check]") || !strings.Contains(calls[3], "the ball is hidden behind the curve") {
		t.Errorf("the repair did not carry what was seen:\n%s", calls[3])
	}
	var out struct {
		File       string
		ImageCheck map[string]any `json:"image_check"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if out.ImageCheck["repaired"] != true || out.ImageCheck["figures"] != float64(2) {
		t.Errorf("image_check %v", out.ImageCheck)
	}
	b, _ := os.ReadFile(filepath.Join(topic, out.File))
	if !strings.Contains(string(b), "with the ball in front") {
		t.Error("the repaired page was not the one saved")
	}
}

// Without a vision model the check never runs.
func TestTheImageCheckIsOffUntilAModelIsChosen(t *testing.T) {
	h, _, asked := explainRuntime(t, reusePage)
	if rec := serveJSON(h, http.MethodPost, "/api/craft/explain", `{"domain":"ml","topic":"gd","mode":"components","kind":"concept"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if len(asked()) != 1 {
		t.Errorf("%d calls, want only the draft", len(asked()))
	}
	if rec := serveJSON(h, http.MethodPut, "/api/llm/vision", `{"provider":"nope","model":"x"}`); rec.Code != 400 {
		t.Errorf("unknown provider: %d", rec.Code)
	}
}

// When the chosen vision model fails, Claude looks instead: Claude direct with
// a Claude key, else Claude Haiku on OpenCode Go with the OpenCode key.
func TestTheImageCheckFallsBackToClaude(t *testing.T) {
	rt := &Runtime{llmKeys: map[string]string{"opencode": "test-key"}}
	if p, m := rt.visionFallback(visionChoice{"nvidia", "vl"}); p != "opencode-go" || m != "claude-haiku-5-5" {
		t.Errorf("with an OpenCode key: %s %s", p, m)
	}
	if rt.keyFor("opencode-go") != "test-key" {
		t.Error("OpenCode Go does not use the OpenCode key")
	}
	rt.llmKeys["claude"] = "test-key"
	if p, _ := rt.visionFallback(visionChoice{"nvidia", "vl"}); p != "claude" {
		t.Errorf("with a Claude key: %s", p)
	}
	if p, _ := rt.visionFallback(visionChoice{"claude", "claude-haiku-5-5"}); p != "opencode-go" {
		t.Errorf("Claude failing falls back to itself: %s", p)
	}
	if p, _ := (&Runtime{}).visionFallback(visionChoice{"nvidia", "vl"}); p != "" {
		t.Errorf("no key, no fallback: %s", p)
	}
}
