package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// --- Research: plan -> run -> review, with a person approving each step ---
//
//	POST   /api/craft/plan             {domain, topic, provider, model, comment}  the model drafts plan.md
//	GET    /api/craft/doc?domain&topic&file=                                       read plan.md, notes.md, sources.json
//	POST   /api/craft/research         {domain, topic, tool, prompt}               start: tool is claude or deer-flow
//	GET    /api/craft/research?domain&topic                                        the run's state and log tail
//	DELETE /api/craft/research?domain&topic                                        stop it
//	POST   /api/craft/research/import  {domain, topic, text}                       a report pasted from any tool
//	GET    /api/craft/check?domain&topic                                           the notes' automatic checks
//	GET|PUT /api/craft/deerflow        {token, base_url}                           DeerFlow access (token never echoed)
//	POST   /api/craft/deerflow/connect {email, password}                           sign in once and make the token
//
// Research runs only after the plan is approved, and what it writes waits for
// review: nothing moves on to Learn by itself.

// claudeBin is the Claude Code command; tests replace it.
var claudeBin = "claude"

// claudeTools is all a research run may use: read, write and edit files in
// the topic folder, and search and read the web. No shell.
const claudeTools = "Read,Write,Edit,Glob,Grep,WebSearch,WebFetch"

type researchJob struct {
	Tool    string    `json:"tool"`
	State   string    `json:"state"` // running | done | failed | stopped
	Error   string    `json:"error,omitempty"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitempty"`
	Log     string    `json:"log,omitempty"` // the last few KB of what the tool printed
	logPath string
	cancel  context.CancelFunc
}

var research = struct {
	sync.Mutex
	jobs map[string]*researchJob
}{jobs: map[string]*researchJob{}}

func jobKey(root, domain, topic string) string { return root + "|" + domain + "|" + topic }

func (rt *Runtime) researchDir() string { return filepath.Join(rt.home, "research") }

type researchRequest struct {
	Domain   string `json:"domain"`
	Topic    string `json:"topic"`
	Tool     string `json:"tool"`
	Prompt   string `json:"prompt"`
	Text     string `json:"text"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Comment  string `json:"comment"`
	Token    string `json:"token"`
	BaseURL  string `json:"base_url"`
	Email    string `json:"email"`    // Connect only: used once, never stored
	Password string `json:"password"` // Connect only: used once, never stored or logged
}

func (rt *Runtime) handleResearch(w http.ResponseWriter, r *http.Request) {
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var req researchRequest
	if r.Method == http.MethodGet || r.Method == http.MethodDelete {
		q := r.URL.Query()
		req.Domain, req.Topic = q.Get("domain"), q.Get("topic")
	} else if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if r.URL.Path == "/api/craft/deerflow" {
		rt.handleDeerFlowConfig(w, r, req)
		return
	}
	if r.URL.Path == "/api/craft/deerflow/connect" {
		rt.handleDeerFlowConnect(w, r, req)
		return
	}
	tdir, c, i, err := editTopicDir(root, req.Domain, req.Topic)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	title := c.Topics[i].Title
	key := jobKey(root, req.Domain, req.Topic)
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case r.URL.Path == "/api/craft/doc" && r.Method == http.MethodGet:
		f := r.URL.Query().Get("file")
		if _, ok := editable[f]; !ok && f != "build/README.md" {
			http.Error(w, "only plan.md, notes.md, sources.json and build/README.md", http.StatusBadRequest)
			return
		}
		b, err := os.ReadFile(filepath.Join(tdir, filepath.FromSlash(f)))
		if errors.Is(err, os.ErrNotExist) {
			reply(map[string]any{"file": f, "text": "", "exists": false, "path": homeRel(filepath.Join(tdir, f))})
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		reply(map[string]any{"file": f, "text": string(b), "exists": true, "path": homeRel(filepath.Join(tdir, f))})

	case r.URL.Path == "/api/craft/plan" && r.Method == http.MethodPost:
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		prev, _ := os.ReadFile(filepath.Join(tdir, "plan.md"))
		msg := planPrompt(req.Domain, title, rt.cfg.Level, string(prev), req.Comment)
		if g := graphDigest(tdir, title); g != "" {
			msg += "\n\n" + g + "\nPlan questions about this code where the topic is about it, and list its files as sources of the kind \"code\"."
		}
		text, err := rt.chat(ctx, "research-plan", req.Provider, req.Model, compiler.Request{}, []llm.Message{{Role: "user", Content: msg}})
		if err != nil {
			http.Error(w, "the model could not draft the plan: "+err.Error(), http.StatusBadGateway)
			return
		}
		text = strings.TrimSpace(fenceRE.ReplaceAllString(text, "")) + "\n"
		if err := writeAtomic(filepath.Join(tdir, "plan.md"), []byte(text)); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		setGate(tdir, "plan", "review", "drafted by the model")
		rt.log.Append(events.Event{Ev: "research-plan", Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic}})
		reply(map[string]any{"text": text})

	case r.URL.Path == "/api/craft/research" && r.Method == http.MethodGet:
		research.Lock()
		j := research.jobs[key]
		var out researchJob
		if j != nil {
			out = *j
		}
		research.Unlock()
		if j == nil {
			reply(map[string]any{"state": "none"})
			return
		}
		out.Log = tail(out.logPath, 4<<10)
		reply(out)

	case r.URL.Path == "/api/craft/research" && r.Method == http.MethodDelete:
		research.Lock()
		j := research.jobs[key]
		if j != nil && j.State == "running" {
			j.cancel()
			j.State = "stopped"
		}
		research.Unlock()
		reply(map[string]any{"ok": j != nil})

	case r.URL.Path == "/api/craft/research" && r.Method == http.MethodPost:
		if g := readStatus(tdir).Gates["plan"]; g.State != "approved" {
			http.Error(w, "approve the plan first: research follows plan.md", http.StatusConflict)
			return
		}
		if strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > 64<<10 {
			http.Error(w, "the prompt is empty or longer than 64 KB", http.StatusBadRequest)
			return
		}
		if g := graphDigest(tdir, title); g != "" && !strings.Contains(req.Prompt, "=== Code graph:") {
			req.Prompt += "\n\n" + g // every research tool gets the code the topic is linked to
		}
		research.Lock()
		if j := research.jobs[key]; j != nil && j.State == "running" {
			research.Unlock()
			http.Error(w, "research for this topic is already running", http.StatusConflict)
			return
		}
		research.Unlock()
		var run func(ctx context.Context, log io.Writer) (string, error)
		switch req.Tool {
		case "claude":
			if _, err := exec.LookPath(claudeBin); err != nil {
				http.Error(w, "Claude Code (claude) is not installed on this machine", http.StatusBadRequest)
				return
			}
			model, err := claudeModel(req.Model)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			run = func(ctx context.Context, log io.Writer) (string, error) {
				return "", runClaude(ctx, tdir, req.Prompt, model, log)
			}
		case "deer-flow":
			df := rt.deerFlow()
			if df.Token == "" {
				http.Error(w, "add a DeerFlow access token first", http.StatusBadRequest)
				return
			}
			run = func(ctx context.Context, log io.Writer) (string, error) { return df.research(ctx, req.Prompt, log) }
		default:
			http.Error(w, "tool is claude or deer-flow; for other tools paste the report into Import", http.StatusBadRequest)
			return
		}
		if err := os.MkdirAll(rt.researchDir(), 0o755); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		logPath := filepath.Join(rt.researchDir(), req.Domain+"--"+req.Topic+".log")
		lf, err := os.Create(logPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		j := &researchJob{Tool: req.Tool, State: "running", Started: time.Now(), logPath: logPath, cancel: cancel}
		research.Lock()
		research.jobs[key] = j
		research.Unlock()
		rt.log.Append(events.Event{Ev: "research-started", Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic, "tool": req.Tool}})
		before := fileStamp(filepath.Join(tdir, "notes.md"))
		go func() {
			defer cancel()
			defer lf.Close()
			report, err := run(ctx, lf)
			if err == nil && report != "" {
				err = importReport(tdir, report)
			}
			if err == nil && fileStamp(filepath.Join(tdir, "notes.md")) == before {
				err = errors.New("the run ended without writing notes.md")
			}
			if err == nil {
				err = notesWritten(tdir)
			}
			research.Lock()
			defer research.Unlock()
			j.Ended = time.Now()
			switch {
			case j.State == "stopped":
			case err != nil:
				j.State, j.Error = "failed", err.Error()
			default:
				j.State = "done"
				setGate(tdir, "notes", "review", "researched with "+toolName(req.Tool))
			}
			rt.log.Append(events.Event{Ev: "research-" + j.State, Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic, "tool": req.Tool, "error": j.Error,
				"duration_ms": j.Ended.Sub(j.Started).Milliseconds()}})
		}()
		reply(map[string]any{"state": "running"})

	case r.URL.Path == "/api/craft/research/import" && r.Method == http.MethodPost:
		if strings.TrimSpace(req.Text) == "" {
			http.Error(w, "paste the report first", http.StatusBadRequest)
			return
		}
		if err := importReport(tdir, req.Text); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		setGate(tdir, "notes", "review", "imported")
		rt.log.Append(events.Event{Ev: "research-imported", Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic}})
		reply(map[string]any{"ok": true})

	case r.URL.Path == "/api/craft/check" && r.Method == http.MethodGet:
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		reply(map[string]any{"checks": checkNotes(ctx, tdir, r.URL.Query().Get("links") != "0")})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func toolName(id string) string {
	return map[string]string{"claude": "Claude Code", "deer-flow": "DeerFlow"}[id]
}

// setGate records a step waiting for (or changed by) a person, unless it is
// already in that state.
func setGate(tdir, name, state, comment string) {
	s := readStatus(tdir)
	s.Gates[name] = gate{State: state, At: time.Now().UTC().Format(time.RFC3339), Comment: comment, Files: gates[name]}
	_ = writeStatus(tdir, s)
}

func fileStamp(p string) string {
	fi, err := os.Stat(p)
	if err != nil {
		return ""
	}
	return fmt.Sprint(fi.Size(), fi.ModTime().UnixNano())
}

// notesWritten checks that a run left real notes and a sources list.
func notesWritten(tdir string) error {
	n, err := os.ReadFile(filepath.Join(tdir, "notes.md"))
	if err != nil || len(strings.TrimSpace(string(n))) < 200 {
		return errors.New("notes.md is missing or still the empty starter")
	}
	var list []json.RawMessage
	b, err := os.ReadFile(filepath.Join(tdir, "sources.json"))
	if err != nil || json.Unmarshal(b, &list) != nil {
		return errors.New("sources.json is missing or not a JSON list")
	}
	return nil
}

func tail(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > n {
		_, _ = f.Seek(-n, io.SeekEnd)
	}
	b, _ := io.ReadAll(f)
	return string(b)
}

func planPrompt(domain, title, level, previous, comment string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Write plan.md: the research plan for the topic %q in the %q domain, for a %s learner.\n\n", title, domain, level)
	b.WriteString("Use exactly these sections, in markdown, under 400 words in all:\n")
	b.WriteString("## Goal\nOne sentence: what the learner can do afterwards.\n")
	b.WriteString("## Audience and depth\nWho it is for and how deep to go.\n")
	b.WriteString("## Questions to answer\n5 to 8 numbered questions the notes must answer.\n")
	b.WriteString("## Sources wanted\n4 to 10 kinds of source, primary first (papers, textbooks, official documentation), with a named example where you know one.\n")
	b.WriteString("## Out of scope\nWhat to leave out.\n")
	b.WriteString("## Explainer\nOne of concept, system, process, machine, biology or flow, and one line on why.\n\n")
	b.WriteString("Reply with the markdown only. Do not invent references: name a source only if you are sure it exists.")
	if strings.TrimSpace(previous) != "" && strings.TrimSpace(comment) != "" {
		fmt.Fprintf(&b, "\n\nThis is a revision. The current plan:\n\n%s\n\nThe reviewer asked: %s\nKeep what they did not ask to change.", previous, comment)
	}
	return b.String()
}

// runClaude runs Claude Code headless in the topic folder with the prompt on
// stdin: it may edit files there and use the web, nothing else.
func runClaude(ctx context.Context, dir, prompt, model string, log io.Writer) error {
	cmd := exec.CommandContext(ctx, claudeBin, "-p", "--model", model, "--permission-mode", "acceptEdits",
		"--allowedTools", claudeTools, "--disallowedTools", "Bash", "--output-format", "text")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("stopped")
		}
		return fmt.Errorf("Claude Code exited: %w", err)
	}
	return nil
}

// defaultClaudeModel is what Claude Code runs on unless you pick another:
// Sonnet costs a fraction of Opus and does research and figures well.
const defaultClaudeModel = "sonnet"

var claudeModelRE = regexp.MustCompile(`^(sonnet|opus|haiku|fable|claude-[a-z0-9.-]{1,60})$`)

// claudeModel checks a model name for claude --model: an alias or a full id.
func claudeModel(m string) (string, error) {
	if m == "" {
		return defaultClaudeModel, nil
	}
	if !claudeModelRE.MatchString(m) {
		return "", fmt.Errorf("%q is not a Claude model: use sonnet, opus, haiku, fable or a claude-… id", m)
	}
	return m, nil
}

var (
	jsonFenceRE = regexp.MustCompile("(?s)```json\\s*\\n(.*?)\\n```")
	mdLinkRE    = regexp.MustCompile(`\[([^\]\n]{2,200})\]\((https?://[^)\s]+)\)`)
)

// importReport turns a report from any tool into notes.md and sources.json.
// A ```json block holding a list is the sources; without one, the report's
// links become the sources. The report itself is the notes.
func importReport(tdir, text string) error {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var sources []map[string]any
	notes := text
	if ms := jsonFenceRE.FindAllStringSubmatchIndex(text, -1); len(ms) > 0 {
		m := ms[len(ms)-1]
		if json.Unmarshal([]byte(text[m[2]:m[3]]), &sources) == nil {
			notes = strings.TrimSpace(text[:m[0]] + text[m[1]:])
		} else {
			sources = nil
		}
	}
	if sources == nil {
		seen := map[string]bool{}
		for _, m := range mdLinkRE.FindAllStringSubmatch(text, -1) {
			if !seen[m[2]] {
				seen[m[2]] = true
				sources = append(sources, map[string]any{"id": fmt.Sprintf("s%d", len(sources)+1), "title": m[1], "url": m[2]})
			}
		}
	}
	if len(strings.TrimSpace(notes)) < 200 {
		return errors.New("the report is too short to be notes (under 200 characters)")
	}
	if sources == nil {
		sources = []map[string]any{}
	}
	sb, _ := json.MarshalIndent(sources, "", "  ")
	if err := writeAtomic(filepath.Join(tdir, "sources.json"), append(sb, '\n')); err != nil {
		return err
	}
	return writeAtomic(filepath.Join(tdir, "notes.md"), []byte(strings.TrimSpace(notes)+"\n"))
}

// ---- DeerFlow ----

type deerFlowConfig struct {
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
	http    *http.Client
}

func (rt *Runtime) deerFlowPath() string { return filepath.Join(rt.home, "deerflow.json") }

func (rt *Runtime) deerFlow() deerFlowConfig {
	c := deerFlowConfig{BaseURL: "http://localhost:2026"}
	if b, err := os.ReadFile(rt.deerFlowPath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	if c.BaseURL == "" {
		c.BaseURL = "http://localhost:2026"
	}
	c.http = &http.Client{Timeout: 50 * time.Minute}
	return c
}

func (rt *Runtime) handleDeerFlowConfig(w http.ResponseWriter, r *http.Request, req researchRequest) {
	c := rt.deerFlow()
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		if req.BaseURL != "" {
			u, err := url.Parse(req.BaseURL)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || (u.Scheme == "http" && !loopbackHost(u.Hostname())) {
				http.Error(w, "DeerFlow's address must be http on this machine, or https", http.StatusBadRequest)
				return
			}
			c.BaseURL = strings.TrimRight(req.BaseURL, "/")
		}
		if t := strings.TrimSpace(req.Token); t != "" {
			if !strings.HasPrefix(t, "dfp_") {
				http.Error(w, "a DeerFlow access token starts with dfp_", http.StatusBadRequest)
				return
			}
			c.Token = t
		}
		b, _ := json.MarshalIndent(c, "", "  ")
		if err := os.MkdirAll(rt.home, 0o700); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := os.WriteFile(rt.deerFlowPath(), b, 0o600); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"base_url": c.BaseURL, "has_token": c.Token != ""})
}

// deerFlowScopes are all a research run needs: make a thread, run it, read it.
var deerFlowScopes = []string{"threads:read", "threads:write", "runs:create", "runs:read"}

// handleDeerFlowConnect makes the access token for you: it signs in to
// DeerFlow with the email and password you type, creates a personal access
// token with only deerFlowScopes, signs out, and keeps the token alone.
// The password goes to DeerFlow and nowhere else.
func (rt *Runtime) handleDeerFlowConnect(w http.ResponseWriter, r *http.Request, req researchRequest) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if strings.TrimSpace(req.Email) == "" || req.Password == "" {
		http.Error(w, "type the email and password you sign in to DeerFlow with", http.StatusBadRequest)
		return
	}
	c := rt.deerFlow()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	tok, exp, err := c.connect(ctx, strings.TrimSpace(req.Email), req.Password)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	c.Token = tok
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := os.MkdirAll(rt.home, 0o700); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := os.WriteFile(rt.deerFlowPath(), b, 0o600); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rt.log.Append(events.Event{Ev: "deerflow-connected", Tool: "learn", Data: map[string]any{"base_url": c.BaseURL, "expires_at": exp}})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"base_url": c.BaseURL, "has_token": true, "expires_at": exp})
}

func (c deerFlowConfig) connect(ctx context.Context, email, password string) (token, expires string, err error) {
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Timeout: 20 * time.Second, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, path, ctype string, body io.Reader, csrf bool) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
		if err != nil {
			return 0, nil, err
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if csrf { // DeerFlow's double-submit check: the csrf_token cookie, echoed in a header
			u, _ := url.Parse(c.BaseURL)
			for _, k := range jar.Cookies(u) {
				if k.Name == "csrf_token" {
					req.Header.Set("X-CSRF-Token", k.Value)
				}
			}
		}
		resp, err := hc.Do(req)
		if err != nil {
			return 0, nil, fmt.Errorf("DeerFlow is not answering at %s: start it from the hub first", c.BaseURL)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, b, nil
	}
	form := url.Values{"username": {email}, "password": {password}}
	code, b, err := do(http.MethodPost, "/api/v1/auth/login/local", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), false)
	switch {
	case err != nil:
		return "", "", err
	case code == http.StatusUnauthorized:
		return "", "", errors.New("DeerFlow says the email or password is wrong")
	case code == http.StatusTooManyRequests:
		return "", "", errors.New("DeerFlow has paused sign-ins after several failures: wait a few minutes")
	case code >= 300:
		return "", "", fmt.Errorf("DeerFlow's sign-in answered %d: %s", code, truncateStr(string(b), 200))
	}
	defer do(http.MethodPost, "/api/v1/auth/logout", "", nil, true) // end the session; the token stays
	u, _ := url.Parse(c.BaseURL)
	hasCSRF := false
	for _, k := range jar.Cookies(u) {
		hasCSRF = hasCSRF || k.Name == "csrf_token"
	}
	if !hasCSRF { // some versions set it on the first authenticated read
		_, _, _ = do(http.MethodGet, "/api/v1/auth/me", "", nil, false)
	}
	body, _ := json.Marshal(map[string]any{"name": "developer-harness", "scopes": deerFlowScopes, "expires_in_days": 365})
	code, b, err = do(http.MethodPost, "/api/v1/auth/pats", "application/json", bytes.NewReader(body), true)
	if err != nil {
		return "", "", err
	}
	if code >= 300 {
		return "", "", fmt.Errorf("DeerFlow would not create the token (%d): %s", code, truncateStr(string(b), 200))
	}
	var out struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if json.Unmarshal(b, &out) != nil || !strings.HasPrefix(out.Token, "dfp_") {
		return "", "", errors.New("DeerFlow answered without a token")
	}
	return out.Token, out.ExpiresAt, nil
}

func loopbackHost(h string) bool {
	ip := net.ParseIP(h)
	return h == "localhost" || (ip != nil && ip.IsLoopback())
}

func (c deerFlowConfig) call(ctx context.Context, method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("DeerFlow is not answering at %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, errors.New("DeerFlow refused the access token (401): create a new one in DeerFlow with threads and runs scopes")
	case resp.StatusCode == http.StatusForbidden:
		return nil, errors.New("DeerFlow's token lacks a scope (403): it needs threads:read, threads:write, runs:create and runs:read")
	case resp.StatusCode >= 300:
		return nil, fmt.Errorf("DeerFlow %s %s answered %d: %s", method, path, resp.StatusCode, truncateStr(string(b), 200))
	}
	return b, nil
}

func truncateStr(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// research runs the prompt in a new DeerFlow thread, waits for it to finish
// and returns its final answer.
func (c deerFlowConfig) research(ctx context.Context, prompt string, log io.Writer) (string, error) {
	b, err := c.call(ctx, http.MethodPost, "/api/threads", map[string]any{"metadata": map[string]any{"origin": "developer-harness"}})
	if err != nil {
		return "", err
	}
	var th struct {
		ThreadID string `json:"thread_id"`
	}
	if json.Unmarshal(b, &th) != nil || th.ThreadID == "" {
		return "", errors.New("DeerFlow did not return a thread")
	}
	fmt.Fprintf(log, "DeerFlow thread %s: running…\n", th.ThreadID)
	body := map[string]any{
		"assistant_id":  "lead_agent",
		"input":         map[string]any{"messages": []map[string]any{{"role": "user", "content": prompt}}},
		"config":        map[string]any{"recursion_limit": 100},
		"on_disconnect": "continue",
	}
	b, err = c.call(ctx, http.MethodPost, "/api/threads/"+url.PathEscape(th.ThreadID)+"/runs/wait", body)
	if err != nil {
		return "", err
	}
	text := lastAIText(b)
	if text == "" { // a status-only answer: read the thread's state
		if sb, err := c.call(ctx, http.MethodGet, "/api/threads/"+url.PathEscape(th.ThreadID)+"/state", nil); err == nil {
			text = lastAIText(sb)
		}
	}
	if text == "" {
		return "", fmt.Errorf("DeerFlow finished without an answer: %s", truncateStr(string(b), 200))
	}
	fmt.Fprintf(log, "DeerFlow answered with %d characters.\n", len(text))
	return text, nil
}

// lastAIText finds the last assistant message in a LangGraph state, whether
// the messages sit at the top or under "values", and their content is a
// string or a list of text parts.
func lastAIText(b []byte) string {
	var top struct {
		Messages []json.RawMessage `json:"messages"`
		Values   struct {
			Messages []json.RawMessage `json:"messages"`
		} `json:"values"`
	}
	if json.Unmarshal(b, &top) != nil {
		return ""
	}
	msgs := top.Messages
	if len(msgs) == 0 {
		msgs = top.Values.Messages
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		var m struct {
			Type    string          `json:"type"`
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(msgs[i], &m) != nil || (m.Type != "ai" && m.Role != "assistant") {
			continue
		}
		var s string
		if json.Unmarshal(m.Content, &s) == nil && strings.TrimSpace(s) != "" {
			return s
		}
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(m.Content, &parts) == nil {
			var out strings.Builder
			for _, p := range parts {
				if p.Type == "text" {
					out.WriteString(p.Text)
				}
			}
			if strings.TrimSpace(out.String()) != "" {
				return out.String()
			}
		}
	}
	return ""
}

// ---- checks on the notes ----

type check struct {
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

var noteSections = []string{"What it is", "Why it matters", "Prerequisites", "Core ideas", "Common mistakes", "worked example", "Check yourself", "Further reading"}

var (
	citeRE    = regexp.MustCompile(`\[(s?\d{1,3})\]|\]\(https?://`)
	headingRE = regexp.MustCompile(`(?m)^#{1,6}\s+(.+)$`)
	itemRE    = regexp.MustCompile(`(?m)^\s*(\d+[.)]|[-*+])\s+\S`)
)

func checkNotes(ctx context.Context, tdir string, links bool) []check {
	out := []check{}
	nb, _ := os.ReadFile(filepath.Join(tdir, "notes.md"))
	notes := string(nb)
	lower := strings.ToLower(notes)
	heads := map[string]bool{}
	for _, m := range headingRE.FindAllStringSubmatch(notes, -1) {
		heads[strings.ToLower(strings.TrimSpace(m[1]))] = true
	}
	missing := []string{}
	for _, s := range noteSections {
		found := false
		for h := range heads {
			if strings.Contains(h, strings.ToLower(s)) {
				found = true
			}
		}
		if !found {
			missing = append(missing, s)
		}
	}
	out = append(out, check{Label: "Every section is there", OK: len(missing) == 0, Detail: detailList("missing: ", missing)})

	var sources []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		URL   string `json:"url"`
	}
	sb, err := os.ReadFile(filepath.Join(tdir, "sources.json"))
	srcOK := err == nil && json.Unmarshal(sb, &sources) == nil
	out = append(out, check{Label: "sources.json lists at least 3 sources", OK: srcOK && len(sources) >= 3,
		Detail: map[bool]string{true: fmt.Sprintf("%d sources", len(sources)), false: "missing or not a JSON list"}[srcOK]})

	// paragraphs of the body that make claims should name a source
	uncited := 0
	sec := ""
	for _, para := range strings.Split(notes, "\n\n") {
		p := strings.TrimSpace(para)
		if m := headingRE.FindStringSubmatch(p); m != nil {
			sec = strings.ToLower(m[1])
			p = strings.TrimSpace(headingRE.ReplaceAllString(p, ""))
		}
		if len(p) < 120 || strings.Contains(sec, "check yourself") || strings.Contains(sec, "further reading") || strings.HasPrefix(p, "<!--") {
			continue
		}
		if citeRE.MatchString(p) || mentionsSource(strings.ToLower(p), sources) {
			continue
		}
		uncited++
	}
	out = append(out, check{Label: "Every claim cites a source", OK: uncited == 0, Detail: map[bool]string{true: "", false: map[bool]string{true: "1 paragraph names no source", false: fmt.Sprintf("%d paragraphs name no source", uncited)}[uncited == 1]}[uncited == 0]})

	n := strings.Count(notes, "UNSOURCED")
	out = append(out, check{Label: "No UNSOURCED left", OK: n == 0, Detail: map[bool]string{true: "", false: fmt.Sprintf("%d marked UNSOURCED", n)}[n == 0]})

	qs := 0
	if i := strings.Index(lower, "check yourself"); i >= 0 {
		rest := notes[i:]
		if nl := strings.Index(rest, "\n"); nl >= 0 {
			rest = rest[nl:]
		}
		if j := regexp.MustCompile(`(?m)^#{1,2}\s`).FindStringIndex(rest); j != nil {
			rest = rest[:j[0]]
		}
		qs = len(itemRE.FindAllString(rest, -1))
		if q := strings.Count(rest, "?"); q > qs {
			qs = q
		}
	}
	out = append(out, check{Label: "5 check-yourself questions", OK: qs >= 5, Detail: fmt.Sprintf("%d found", qs)})

	if links && srcOK && len(sources) > 0 {
		ok, tried := reachable(ctx, sources)
		out = append(out, check{Label: "Sources answer", OK: tried > 0 && ok == tried, Detail: fmt.Sprintf("%d of %d answered", ok, tried)})
	}
	return out
}

func detailList(prefix string, xs []string) string {
	if len(xs) == 0 {
		return ""
	}
	return prefix + strings.Join(xs, ", ")
}

func mentionsSource(p string, sources []struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}) bool {
	for _, s := range sources {
		if t := strings.ToLower(strings.TrimSpace(s.Title)); len(t) >= 8 && strings.Contains(p, t) {
			return true
		}
		if s.ID != "" && strings.Contains(p, "["+strings.ToLower(s.ID)+"]") {
			return true
		}
	}
	return false
}

// reachable asks each source's address whether it is there (HEAD, then GET
// if HEAD is refused), at most 20, only on the public internet: an address
// on this machine or a private network is never contacted.
func reachable(ctx context.Context, sources []struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}) (ok, tried int) {
	client := &http.Client{Timeout: 6 * time.Second, Transport: &http.Transport{DialContext: publicDial}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, s := range sources {
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			continue
		}
		if tried >= 20 {
			break
		}
		tried++
		wg.Add(1)
		go func(link string) {
			defer wg.Done()
			for _, m := range []string{http.MethodHead, http.MethodGet} {
				req, err := http.NewRequestWithContext(ctx, m, link, nil)
				if err != nil {
					return
				}
				req.Header.Set("User-Agent", "harness-source-check")
				resp, err := client.Do(req)
				if err != nil {
					return
				}
				resp.Body.Close()
				if resp.StatusCode < 400 || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
					mu.Lock()
					ok++ // it answered; a 403 or 429 is a site refusing robots, not a missing page
					mu.Unlock()
					return
				}
				if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusNotImplemented {
					return
				}
			}
		}(s.URL)
	}
	wg.Wait()
	return ok, tried
}

// publicDial connects only to public addresses.
func publicDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if ip.IP.IsLoopback() || ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsLinkLocalMulticast() || ip.IP.IsUnspecified() || ip.IP.IsMulticast() {
			continue
		}
		var d net.Dialer
		return d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
	}
	return nil, fmt.Errorf("%s is not a public address", host)
}
