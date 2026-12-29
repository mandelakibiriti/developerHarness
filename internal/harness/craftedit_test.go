package harness

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/events"
)

// lastRuntime is the one craftRuntime made last, for tests that need it.
var lastRuntime *Runtime

func craftRuntime(t *testing.T) (func(method, path, body string) *httptest.ResponseRecorder, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "knowledge")
	t.Setenv("HARNESS_KNOWLEDGE", root)
	t.Setenv("HOME", t.TempDir()) // the Trash lands here, not in yours
	home := t.TempDir()
	log, err := events.Open(filepath.Join(home, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	rt := New(&config.Config{Schema: config.SchemaVersion, Profile: "core", Listen: "127.0.0.1:4400"}, "core", home, log)
	if err := rt.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Stop)
	lastRuntime = rt
	h := rt.Handler()
	return func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:4400"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}, root
}

func TestTitlesEditAndRemovalGoesToTheTrash(t *testing.T) {
	do, root := craftRuntime(t)
	must := func(rec *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		t.Helper()
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return rec
	}
	must(do("POST", "/api/craft", `{"domain":"ml","title":"ML"}`))
	must(do("POST", "/api/craft/topic", `{"domain":"ml","title":"Gradient descent"}`))
	must(do("PATCH", "/api/craft", `{"domain":"ml","title":"Machine learning"}`))
	must(do("PATCH", "/api/craft/topic", `{"domain":"ml","topic":"gradient-descent","title":"Gradient descent, by hand"}`))
	c, _ := readCurriculum(filepath.Join(root, "ml"))
	if c.Title != "Machine learning" || c.Topics[0].Title != "Gradient descent, by hand" || c.Topics[0].ID != "gradient-descent" {
		t.Fatalf("%+v", c)
	}
	if do("PATCH", "/api/craft/topic", `{"domain":"ml","topic":"../x","title":"y"}`).Code != 400 {
		t.Error("a bad topic name was accepted")
	}
	rec := must(do("DELETE", "/api/craft/topic?domain=ml&topic=gradient-descent", ""))
	if _, err := os.Stat(filepath.Join(root, "ml", "topics", "gradient-descent")); !os.IsNotExist(err) {
		t.Error("topic folder still there")
	}
	var out map[string]string
	json.Unmarshal(rec.Body.Bytes(), &out)
	if !strings.Contains(out["trash"], "ml - gradient-descent") {
		t.Errorf("trash %q", out["trash"])
	}
	if c, _ := readCurriculum(filepath.Join(root, "ml")); len(c.Topics) != 0 {
		t.Error("topic still listed")
	}
	must(do("DELETE", "/api/craft?domain=ml", ""))
	if _, err := os.Stat(filepath.Join(root, "ml")); !os.IsNotExist(err) {
		t.Error("domain folder still there")
	}
}

func TestGatesRecordDecisionsAndCommitOnlyTheirFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	do, root := craftRuntime(t)
	do("POST", "/api/craft", `{"domain":"ml","title":"ML"}`)
	do("POST", "/api/craft/topic", `{"domain":"ml","title":"Loss"}`)
	dir := filepath.Join(root, "ml")
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return string(out)
	}
	git("init", "-q")
	git("config", "user.name", "t")
	git("config", "user.email", "t@example.com")
	git("add", "-A")
	git("commit", "-q", "-m", "start")
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("unrelated edit"), 0o644)

	if rec := do("PUT", "/api/craft/doc", `{"domain":"ml","topic":"loss","file":"notes.md","text":"# Loss\n\nnew notes [s1]"}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if do("PUT", "/api/craft/doc", `{"domain":"ml","topic":"loss","file":"../AGENTS.md","text":"x"}`).Code != 400 {
		t.Error("edited a file outside the list")
	}
	if do("PUT", "/api/craft/doc", `{"domain":"ml","topic":"loss","file":"sources.json","text":"not json"}`).Code != 400 {
		t.Error("accepted sources.json that is not a list")
	}
	if g := readStatus(filepath.Join(dir, "topics", "loss")).Gates["notes"]; g.State != "review" {
		t.Errorf("an edit did not ask for review: %+v", g)
	}
	rec := do("POST", "/api/craft/gate", `{"domain":"ml","topic":"loss","gate":"notes","state":"approved","comment":"good"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"git":"committed"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	files := git("show", "--name-only", "--format=%s", "HEAD")
	if !strings.Contains(files, "approve notes: loss") || !strings.Contains(files, "topics/loss/notes.md") || !strings.Contains(files, "topics/loss/status.json") || strings.Contains(files, "README.md") {
		t.Errorf("commit:\n%s", files)
	}
	// editing approved notes sends them back to review
	do("PUT", "/api/craft/doc", `{"domain":"ml","topic":"loss","file":"notes.md","text":"changed"}`)
	if g := readStatus(filepath.Join(dir, "topics", "loss")).Gates["notes"]; g.State != "review" {
		t.Errorf("approved notes changed without review: %+v", g)
	}
	if do("POST", "/api/craft/gate", `{"domain":"ml","topic":"loss","gate":"explainer","state":"approved","version":"explainer-9.html"}`).Code != 400 {
		t.Error("approved an explainer that is not there")
	}
	if do("POST", "/api/craft/gate", `{"domain":"ml","topic":"loss","gate":"publish","state":"approved","url":"javascript:alert(1)"}`).Code != 400 {
		t.Error("accepted a published address that is not https")
	}
	do("POST", "/api/craft/gate", `{"domain":"ml","topic":"loss","gate":"publish","state":"approved","url":"https://example.com/ml/loss/"}`)
	var list struct {
		Domains []domainState `json:"domains"`
	}
	json.Unmarshal(do("GET", "/api/craft", "").Body.Bytes(), &list)
	tp := list.Domains[0].Topics[0]
	if tp.PublishedURL != "https://example.com/ml/loss/" || tp.Gates["publish"].State != "approved" || tp.Gates["notes"].State != "review" {
		t.Errorf("%+v", tp)
	}
}
