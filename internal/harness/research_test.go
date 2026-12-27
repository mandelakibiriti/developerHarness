package harness

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const goodNotes = `# Gradient descent

## What it is
An algorithm that walks downhill on a loss surface, one step at a time, against the gradient, until the slope is close to zero [s1].

## Why it matters
Almost every neural network is trained by some form of it, so knowing how the step size behaves explains most training failures [s2].

## Prerequisites
Derivatives.

## Core ideas
- The gradient points uphill.

## Common mistakes
A learning rate that is too big makes the steps overshoot the minimum and the loss grow instead of shrink, every single step [s2].

## One worked example
f(x) = x², x = 2, rate 0.1: the next x is 2 - 0.1 * 4 = 1.6.

## Check yourself
1. Which way does the gradient point?
2. What does the learning rate set?
3. What happens if it is too big?
4. When do you stop?
5. Why square the error?

## Further reading
- Ruder (2016).
`

const goodSources = `[{"id":"s1","title":"An overview of gradient descent","url":"https://example.org/a"},{"id":"s2","title":"Deep Learning, ch. 4","url":"https://example.org/b"},{"id":"s3","title":"CS231n notes","url":"https://example.org/c"}]`

func researchTopic(t *testing.T) (func(method, path, body string) *httptest.ResponseRecorder, string) {
	t.Helper()
	do, root := craftRuntime(t)
	for _, c := range [][2]string{{"/api/craft", `{"domain":"ml","title":"ML"}`}, {"/api/craft/topic", `{"domain":"ml","title":"Gradient descent"}`}} {
		if rec := do("POST", c[0], c[1]); rec.Code != 200 {
			t.Fatalf("%s: %d %s", c[0], rec.Code, rec.Body)
		}
	}
	return do, filepath.Join(root, "ml", "topics", "gradient-descent")
}

func waitResearch(t *testing.T, do func(string, string, string) *httptest.ResponseRecorder) researchJob {
	t.Helper()
	for i := 0; i < 100; i++ {
		var j researchJob
		json.Unmarshal(do("GET", "/api/craft/research?domain=ml&topic=gradient-descent", "").Body.Bytes(), &j)
		if j.State != "running" {
			return j
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("research still running")
	return researchJob{}
}

func approvePlan(t *testing.T, do func(string, string, string) *httptest.ResponseRecorder, tdir string) {
	t.Helper()
	os.WriteFile(filepath.Join(tdir, "plan.md"), []byte("## Goal\nLearn it.\n"), 0o644)
	if rec := do("POST", "/api/craft/gate", `{"domain":"ml","topic":"gradient-descent","gate":"plan","state":"approved"}`); rec.Code != 200 {
		t.Fatalf("approve plan: %d %s", rec.Code, rec.Body)
	}
}

func TestResearchWaitsForThePlanThenRunsClaudeCodeInTheTopicFolder(t *testing.T) {
	do, tdir := researchTopic(t)
	body := `{"domain":"ml","topic":"gradient-descent","tool":"claude","prompt":"Research it."}`
	if rec := do("POST", "/api/craft/research", body); rec.Code != http.StatusConflict {
		t.Fatalf("research ran before the plan was approved: %d", rec.Code)
	}
	approvePlan(t, do, tdir)

	fakeClaude(t, "write")

	if rec := do("POST", "/api/craft/research", body); rec.Code != 200 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	if j := waitResearch(t, do); j.State != "done" {
		t.Fatalf("state %s: %s\n%s", j.State, j.Error, j.Log)
	}
	args, _ := os.ReadFile(filepath.Join(tdir, "args.txt"))
	for _, want := range []string{"-p", "--allowedTools " + claudeTools, "--disallowedTools Bash", "--model sonnet"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("claude was run without %q: %s", want, args)
		}
	}
	if p, _ := os.ReadFile(filepath.Join(tdir, "prompt.txt")); string(p) != "Research it." {
		t.Errorf("prompt on stdin = %q", p)
	}
	if s := readStatus(tdir); s.Gates["notes"].State != "review" {
		t.Errorf("notes gate = %+v, want review", s.Gates["notes"])
	}
	var c struct{ Checks []check }
	json.Unmarshal(do("GET", "/api/craft/check?domain=ml&topic=gradient-descent&links=0", "").Body.Bytes(), &c)
	for _, k := range c.Checks {
		if !k.OK {
			t.Errorf("check %q failed: %s", k.Label, k.Detail)
		}
	}
}

func TestResearchFailsWhenTheToolWritesNoNotes(t *testing.T) {
	do, tdir := researchTopic(t)
	approvePlan(t, do, tdir)
	fakeClaude(t, "nothing")
	do("POST", "/api/craft/research", `{"domain":"ml","topic":"gradient-descent","tool":"claude","prompt":"x"}`)
	if j := waitResearch(t, do); j.State != "failed" || !strings.Contains(j.Error, "notes.md") {
		t.Fatalf("%+v", j)
	}
	if s := readStatus(tdir); s.Gates["notes"].State != "" {
		t.Errorf("a failed run asked for review: %+v", s.Gates["notes"])
	}
}

func TestDeerFlowRunsThroughItsAPIWithTheToken(t *testing.T) {
	do, tdir := researchTopic(t)
	approvePlan(t, do, tdir)
	report := goodNotes + "\n```json\n" + goodSources + "\n```\n"
	var paths []string
	df := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dfp_test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		paths = append(paths, r.Method+" "+r.URL.Path)
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/api/threads":
			io.WriteString(w, `{"thread_id":"th1"}`)
		case "/api/threads/th1/runs/wait":
			if !strings.Contains(string(b), "Research it.") || !strings.Contains(string(b), `"lead_agent"`) {
				t.Errorf("run body %s", b)
			}
			out, _ := json.Marshal(map[string]any{"messages": []any{
				map[string]any{"type": "human", "content": "Research it."},
				map[string]any{"type": "ai", "content": []any{map[string]any{"type": "text", "text": report}}},
			}})
			w.Write(out)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer df.Close()

	body := `{"domain":"ml","topic":"gradient-descent","tool":"deer-flow","prompt":"Research it."}`
	if rec := do("POST", "/api/craft/research", body); rec.Code != 400 {
		t.Fatalf("ran with no token: %d", rec.Code)
	}
	if rec := do("PUT", "/api/craft/deerflow", `{"token":"not-a-token"}`); rec.Code != 400 {
		t.Error("accepted a token that is not dfp_")
	}
	if rec := do("PUT", "/api/craft/deerflow", `{"base_url":"http://example.com"}`); rec.Code != 400 {
		t.Error("accepted plain http off this machine")
	}
	rec := do("PUT", "/api/craft/deerflow", `{"token":"dfp_test-key","base_url":"`+df.URL+`"}`)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "dfp_") || !strings.Contains(rec.Body.String(), `"has_token":true`) {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if rec := do("POST", "/api/craft/research", body); rec.Code != 200 {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	if j := waitResearch(t, do); j.State != "done" {
		t.Fatalf("%s: %s\n%s", j.State, j.Error, j.Log)
	}
	if strings.Join(paths, ",") != "POST /api/threads,POST /api/threads/th1/runs/wait" {
		t.Errorf("calls %v", paths)
	}
	notes, _ := os.ReadFile(filepath.Join(tdir, "notes.md"))
	src, _ := os.ReadFile(filepath.Join(tdir, "sources.json"))
	if strings.Contains(string(notes), "```json") || !strings.Contains(string(notes), "## Check yourself") {
		t.Errorf("notes.md:\n%s", notes)
	}
	var list []map[string]any
	if json.Unmarshal(src, &list) != nil || len(list) != 3 {
		t.Errorf("sources.json: %s", src)
	}
}

func TestImportUsesTheLinksWhenThereIsNoSourcesBlock(t *testing.T) {
	do, tdir := researchTopic(t)
	text := strings.Replace(goodNotes, "Ruder (2016).", "[Ruder 2016](https://example.org/ruder) and [CS231n](https://example.org/cs231n)", 1)
	if rec := do("POST", "/api/craft/research/import", `{"domain":"ml","topic":"gradient-descent","text":`+jsonString(text)+`}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	src, _ := os.ReadFile(filepath.Join(tdir, "sources.json"))
	if !strings.Contains(string(src), "https://example.org/cs231n") {
		t.Errorf("sources.json: %s", src)
	}
	if rec := do("POST", "/api/craft/research/import", `{"domain":"ml","topic":"gradient-descent","text":"too short"}`); rec.Code != 400 {
		t.Error("a two-word report became notes")
	}
	// two sources only, and an uncited paragraph: the checks say so
	os.WriteFile(filepath.Join(tdir, "notes.md"), []byte(strings.Replace(goodNotes, " [s2].\n\n## Prerequisites", ".\n\n## Prerequisites", 1)+"\nUNSOURCED\n"), 0o644)
	var c struct{ Checks []check }
	json.Unmarshal(do("GET", "/api/craft/check?domain=ml&topic=gradient-descent&links=0", "").Body.Bytes(), &c)
	failed := map[string]bool{}
	for _, k := range c.Checks {
		if !k.OK {
			failed[k.Label] = true
		}
	}
	for _, want := range []string{"sources.json lists at least 3 sources", "Every claim cites a source", "No UNSOURCED left"} {
		if !failed[want] {
			t.Errorf("%q passed", want)
		}
	}
}

func TestLastAITextReadsBothShapes(t *testing.T) {
	if s := lastAIText([]byte(`{"values":{"messages":[{"type":"ai","content":"first"},{"type":"human","content":"q"},{"role":"assistant","content":"last"}]}}`)); s != "last" {
		t.Errorf("%q", s)
	}
	if s := lastAIText([]byte(`{"status":"success"}`)); s != "" {
		t.Errorf("%q", s)
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

// fakeClaude makes this test binary stand in for claude (see TestMain), so the
// test runs on Windows too.
func fakeClaude(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CLAUDE", mode)
	old := claudeBin
	claudeBin = exe
	t.Cleanup(func() { claudeBin = old })
}

// fakeClaudeMain records its arguments and stdin; in "write" mode it writes
// the notes and sources the way a research run does.
func fakeClaudeMain(mode string, args []string) int {
	in, _ := io.ReadAll(os.Stdin)
	if mode != "write" {
		println("nothing to do")
		return 0
	}
	os.WriteFile("args.txt", []byte(strings.Join(args, " ")), 0o644)
	os.WriteFile("prompt.txt", in, 0o644)
	os.WriteFile("notes.md", []byte(goodNotes), 0o644)
	os.WriteFile("sources.json", []byte(goodSources), 0o644)
	println("done")
	return 0
}

func TestConnectDeerFlowSignsInMakesATokenAndKeepsOnlyTheToken(t *testing.T) {
	do, _ := researchTopic(t)
	var made, loggedOut bool
	df := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login/local":
			r.ParseForm()
			if r.Form.Get("username") != "me@example.test" || r.Form.Get("password") != "test-pass" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "session_cookie", Value: "s1", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "csrf_token", Value: "c1", Path: "/"})
			io.WriteString(w, `{"expires_in":1}`)
		case "/api/v1/auth/pats":
			sc, _ := r.Cookie("session_cookie")
			cc, _ := r.Cookie("csrf_token")
			if sc == nil || cc == nil || r.Header.Get("X-CSRF-Token") != cc.Value {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			var body struct{ Scopes []string }
			json.NewDecoder(r.Body).Decode(&body)
			if strings.Join(body.Scopes, " ") != "threads:read threads:write runs:create runs:read" {
				t.Errorf("scopes %v", body.Scopes)
			}
			made = true
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"token":"dfp_made-here","expires_at":"2027-12-28T00:00:00Z"}`)
		case "/api/v1/auth/logout":
			loggedOut = true
		}
	}))
	defer df.Close()
	if rec := do("PUT", "/api/craft/deerflow", `{"base_url":"`+df.URL+`"}`); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := do("POST", "/api/craft/deerflow/connect", `{"email":"me@example.test","password":"wrong"}`); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "wrong") {
		t.Fatalf("bad password: %d %s", rec.Code, rec.Body)
	}
	rec := do("POST", "/api/craft/deerflow/connect", `{"email":"me@example.test","password":"test-pass"}`)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "dfp_") || !made || !loggedOut {
		t.Fatalf("%d %s made=%v loggedOut=%v", rec.Code, rec.Body, made, loggedOut)
	}
	var got struct {
		HasToken bool `json:"has_token"`
	}
	json.Unmarshal(do("GET", "/api/craft/deerflow", "").Body.Bytes(), &got)
	if !got.HasToken {
		t.Error("no token saved")
	}
	// deerFlowConfig has only base_url and token, so the email and password
	// cannot be written to deerflow.json
	b, _ := json.Marshal(deerFlowConfig{BaseURL: "x", Token: "dfp_y"})
	if strings.Contains(string(b), "pass") || strings.Contains(string(b), "mail") {
		t.Errorf("deerflow.json would hold %s", b)
	}
}
