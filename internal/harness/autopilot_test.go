package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The whole chain with autopilot on: notes approved -> the explainer is
// written and waits for review -> approved -> the publish gate waits ->
// approved -> the repo is pushed and the address recorded.
func TestAutopilotRunsTheStepsBetweenTheGates(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	page := `root = Page("Gradient descent", "Walk downhill.", [s1, s2, s3], [q1, q2, q3, q4, q5], ["s1"])
s1 = Section("What it is", [p1, d1])
p1 = Prose("Step downhill.")
d1 = Diagram({"type": "loop", "steps": ["Measure", "Step", "Repeat"], "motion": "loop"}, "One step.")
s2 = Section("Step size", [p2, d2])
p2 = Prose("Alpha sets the step.")
d2 = Diagram({"type": "flowchart", "nodes": [{"id": "a", "label": "A"}]}, "Decide.")
s3 = Section("Example", [t1])
t1 = Table(["t", "x"], [[0, 2], [1, 1.6]])
q1 = QA("a?", "a")
q2 = QA("b?", "b")
q3 = QA("c?", "c")
q4 = QA("d?", "d")
q5 = QA("e?", "e")`
	h, topic, asked := explainRuntime(t, page)
	old := autopilotRun
	autopilotRun = func(f func()) { f() } // run each step before the decision returns
	t.Cleanup(func() { autopilotRun = old })
	os.WriteFile(filepath.Join(topic, "plan.md"), []byte("## Goal\nx\n\n## Explainer\nprocess: the loop is the idea.\n"), 0o644)

	// the domain is a git repo with a remote, so publishing can push
	domain := filepath.Dir(filepath.Dir(topic))
	remote := filepath.Join(t.TempDir(), "remote.git")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.test")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.test")
	for _, args := range [][]string{{"init", "-q", "--bare", remote}, {"-C", domain, "init", "-q", "-b", "main"}, {"-C", domain, "add", "-A"},
		{"-C", domain, "commit", "-q", "-m", "start"}, {"-C", domain, "remote", "add", "origin", remote}, {"-C", domain, "push", "-q", "-u", "origin", "main"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}

	ap := `"autopilot":{"provider":"nvidia","model":"m","host":"ml.vercel.app"}`
	gateReq := func(body string) {
		t.Helper()
		if rec := serveJSON(h, http.MethodPost, "/api/craft/gate", body); rec.Code != 200 {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	job := func() autoJob {
		var j autoJob
		json.Unmarshal(serveJSON(h, http.MethodGet, "/api/craft/autopilot?domain=ml&topic=gd", "").Body.Bytes(), &j)
		return j
	}

	gateReq(`{"domain":"ml","topic":"gd","gate":"notes","state":"approved",` + ap + `}`)
	j := job()
	if j.State != "done" || j.File != "explainer.html" {
		t.Fatalf("explainer step: %+v", j)
	}
	if calls := asked(); len(calls) != 1 || !strings.Contains(calls[0], "# loop") {
		t.Errorf("the explainer was not written as the plan's kind (process)")
	}
	if g := readStatus(topic).Gates["explainer"]; g.State != "review" || len(g.Files) != 1 || g.Files[0] != "explainer.html" {
		t.Fatalf("explainer gate %+v", g)
	}

	gateReq(`{"domain":"ml","topic":"gd","gate":"explainer","state":"approved","version":"explainer.html",` + ap + `}`)
	if g := readStatus(topic).Gates["publish"]; g.State != "review" {
		t.Fatalf("publish gate %+v", g)
	}

	gateReq(`{"domain":"ml","topic":"gd","gate":"publish","state":"approved",` + ap + `}`)
	if j := job(); j.Step != "publish" || j.State != "done" {
		t.Fatalf("publish step: %+v", j)
	}
	if u := readStatus(topic).PublishedURL; u != "https://ml.vercel.app/topics/gd/explainer.html" {
		t.Errorf("published_url %q", u)
	}
	// the approved page reached the remote
	if out, _ := exec.Command("git", "--git-dir", remote, "log", "--oneline", "main").Output(); !strings.Contains(string(out), "approve explainer: gd") {
		t.Errorf("remote log:\n%s", out)
	}
}

func TestWithoutAutopilotADecisionStartsNothing(t *testing.T) {
	h, topic, asked := explainRuntime(t, "unused")
	serveJSON(h, http.MethodPost, "/api/craft/gate", `{"domain":"ml","topic":"gd","gate":"notes","state":"approved"}`)
	if len(asked()) != 0 || readStatus(topic).Gates["explainer"].State != "" {
		t.Error("an explainer was started without autopilot")
	}
	// autopilot off but the site known: the address is recorded, nothing is pushed
	os.WriteFile(filepath.Join(topic, "explainer.html"), []byte("<!DOCTYPE html>"), 0o644)
	serveJSON(h, http.MethodPost, "/api/craft/gate", `{"domain":"ml","topic":"gd","gate":"explainer","state":"approved","version":"explainer.html"}`)
	if rec := serveJSON(h, http.MethodPost, "/api/craft/gate", `{"domain":"ml","topic":"gd","gate":"publish","state":"approved","autopilot":{"host":"ml.vercel.app"}}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	var j autoJob
	json.Unmarshal(serveJSON(h, http.MethodGet, "/api/craft/autopilot?domain=ml&topic=gd", "").Body.Bytes(), &j)
	if j.Step != "" || readStatus(topic).PublishedURL != "https://ml.vercel.app/topics/gd/explainer.html" {
		t.Errorf("job %+v, url %q", j, readStatus(topic).PublishedURL)
	}
}
