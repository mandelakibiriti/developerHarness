package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/devex/harness/internal/events"
)

// --- Autopilot: what happens between the gates, without you ---
//
// A person decides at four gates (plan, notes, explainer, publish); the
// steps between them run on their own when you approve with autopilot on:
//
//	notes approved      -> write the explainer (Components mode, the model you
//	                       chose; a figure Claude drew is placed, not redrawn)
//	                       -> the explainer gate waits for you
//	explainer changes   -> write a new version with your comment
//	explainer approved  -> the publish gate waits for you
//	publish approved    -> git push the domain repo (Vercel deploys it) and
//	                       record the page's address
//
// Nothing is published without the publish gate. Every step is one event in
// the timeline, and the model calls are in Telemetry and Trail as usual.
//
//	GET /api/craft/autopilot?domain&topic   the topic's last automatic step

// autoChoice is the model autopilot writes with, sent with your decision.
type autoChoice struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Level    string `json:"level"`
	Host     string `json:"host"` // publish: the site's Vercel address, e.g. ml.vercel.app
}

type autoJob struct {
	Step    string    `json:"step"`  // explainer | publish
	State   string    `json:"state"` // running | done | failed
	Detail  string    `json:"detail,omitempty"`
	Error   string    `json:"error,omitempty"`
	File    string    `json:"file,omitempty"`
	URL     string    `json:"url,omitempty"`
	Model   string    `json:"model,omitempty"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitempty"`
}

var autopilot = struct {
	sync.Mutex
	jobs map[string]*autoJob
}{jobs: map[string]*autoJob{}}

// autopilotRun is how a job runs; tests make it synchronous.
var autopilotRun = func(f func()) { go f() }

func (rt *Runtime) handleAutopilot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	autopilot.Lock()
	j := autopilot.jobs[jobKey(root, r.URL.Query().Get("domain"), r.URL.Query().Get("topic"))]
	var out any = map[string]string{"state": "none"}
	if j != nil {
		c := *j
		out = c
	}
	autopilot.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// afterGate runs what follows a decision, when autopilot is on for it.
func (rt *Runtime) afterGate(root, domain, topic, gateName, state, comment, version string, ap *autoChoice) {
	if ap == nil {
		return
	}
	tdir, c, i, err := editTopicDir(root, domain, topic)
	if err != nil {
		return
	}
	title := c.Topics[i].Title
	switch {
	case ap.Model == "":
		return
	case gateName == "notes" && state == "approved", gateName == "explainer" && state == "changes":
		if gateName == "notes" {
			comment = ""
		}
		rt.startAuto(root, domain, topic, "explainer", ap.Model, func(ctx context.Context, j *autoJob) error {
			return rt.autoExplainer(ctx, j, domain, topic, title, tdir, comment, ap)
		})
	case gateName == "explainer" && state == "approved":
		setGate(tdir, "publish", "review", "ready to publish "+version)
		rt.log.Append(events.Event{Ev: "autopilot-step", Tool: "learn", Data: map[string]any{"domain": domain, "topic": topic, "step": "publish-gate", "file": version}})
	case gateName == "publish" && state == "approved" && ap.Model != "": // autopilot on; a host alone only records the address
		rt.startAuto(root, domain, topic, "publish", "", func(ctx context.Context, j *autoJob) error {
			return rt.autoPublish(ctx, j, filepath.Join(root, domain), topic, tdir)
		})
	}
}

func (rt *Runtime) startAuto(root, domain, topic, step, model string, f func(context.Context, *autoJob) error) {
	key := jobKey(root, domain, topic)
	autopilot.Lock()
	if j := autopilot.jobs[key]; j != nil && j.State == "running" {
		autopilot.Unlock()
		return // one automatic step per topic at a time
	}
	j := &autoJob{Step: step, State: "running", Model: model, Started: time.Now()}
	autopilot.jobs[key] = j
	autopilot.Unlock()
	rt.log.Append(events.Event{Ev: "autopilot-started", Tool: "learn", Data: map[string]any{"domain": domain, "topic": topic, "step": step, "model": model}})
	autopilotRun(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		err := f(ctx, j)
		autopilot.Lock()
		j.Ended = time.Now()
		if err != nil {
			j.State, j.Error = "failed", err.Error()
		} else {
			j.State = "done"
		}
		snapshot := *j
		autopilot.Unlock()
		rt.log.Append(events.Event{Ev: "autopilot-" + snapshot.State, Tool: "learn", Data: map[string]any{"domain": domain, "topic": topic, "step": step,
			"file": snapshot.File, "url": snapshot.URL, "error": snapshot.Error, "duration_ms": snapshot.Ended.Sub(snapshot.Started).Milliseconds()}})
	})
}

var explainerKindRE = regexp.MustCompile(`(?mi)^#{1,3}\s*Explainer\s*$\s*^\W*(concept|system|process|machine|biology|flow)\b`)

// planKind reads the kind of explainer the approved plan chose.
func planKind(tdir string) string {
	if m := explainerKindRE.FindStringSubmatch(readCapped(filepath.Join(tdir, "plan.md"), 32<<10)); m != nil {
		return strings.ToLower(m[1])
	}
	return "concept"
}

func (rt *Runtime) autoExplainer(ctx context.Context, j *autoJob, domain, topic, title, tdir, comment string, ap *autoChoice) error {
	notes := readCapped(filepath.Join(tdir, "notes.md"), 64<<10)
	if strings.TrimSpace(notes) == "" {
		return fmt.Errorf("no notes.md for %s", title)
	}
	if g := graphDigest(tdir, title); g != "" {
		notes += "\n\n" + g
	}
	if rt.effectiveLLM(ap.Provider, ap.Model).APIKey == "" {
		return fmt.Errorf("no API key for %s: add one in Settings", ap.Provider)
	}
	kind := planKind(tdir)
	autopilot.Lock()
	j.Detail = "writing a " + kind + " explainer on " + ap.Model
	if n := len(topicFigures(tdir)); n > 0 {
		j.Detail += ", placing Claude's figure"
	}
	autopilot.Unlock()
	resp, _, err := rt.componentsExplainer(ctx, domain, topic, kind, ap.Level, ap.Provider, ap.Model, tdir, notes, comment)
	if err != nil {
		return err
	}
	file, _ := resp["file"].(string)
	autopilot.Lock()
	j.File = file
	autopilot.Unlock()
	s := readStatus(tdir)
	s.Gates["explainer"] = gate{State: "review", At: time.Now().UTC().Format(time.RFC3339), Comment: "written on autopilot by " + ap.Model, Files: []string{file}}
	return writeStatus(tdir, s)
}

var hostRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// gitBin is git; tests replace it.
var gitBin = "git"

// autoPublish pushes the domain repo; Vercel builds the site from it. The
// address was recorded with the decision.
func (rt *Runtime) autoPublish(ctx context.Context, j *autoJob, domainDir, topic, tdir string) error {
	if _, err := os.Stat(filepath.Join(domainDir, ".git")); err != nil {
		return fmt.Errorf("the domain folder is not a git repository yet: see Publish step 1")
	}
	out, err := exec.CommandContext(ctx, gitBin, "-C", domainDir, "remote").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return fmt.Errorf("the domain repository has no remote yet: see Publish step 1")
	}
	autopilot.Lock()
	j.Detail = "pushing to GitHub"
	j.URL = readStatus(tdir).PublishedURL
	autopilot.Unlock()
	cmd := exec.CommandContext(ctx, gitBin, "-C", domainDir, "push")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0") // never wait for a password
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git push failed: %s", clip(strings.TrimSpace(string(b)), 400))
	}
	return nil
}
