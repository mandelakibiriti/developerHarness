package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/devex/harness/internal/events"
)

// --- editing what /api/craft creates: titles, documents, removal, review gates ---
//
// Folder names never change once made: a published topic's address is built
// from them. Removing moves the folder to the Trash; nothing is deleted.

const statusSchema = "topic-status@1"

// gates are the points where a person approves before the next step runs.
var gates = map[string][]string{ // gate -> the files it approves
	"plan":      {"plan.md"},
	"notes":     {"notes.md", "sources.json"},
	"explainer": nil, // the explainer version named in the decision
	"publish":   nil,
}

// docs a person may edit from the page, and which gate each belongs to.
var editable = map[string]string{"plan.md": "plan", "notes.md": "notes", "sources.json": "notes"}

type gate struct {
	State   string   `json:"state"` // review | approved | changes
	At      string   `json:"at"`
	Comment string   `json:"comment,omitempty"`
	Files   []string `json:"files,omitempty"`
}

type topicStatus struct {
	Schema       string          `json:"$schema"`
	Gates        map[string]gate `json:"gates"`
	PublishedURL string          `json:"published_url,omitempty"`
}

func readStatus(tdir string) topicStatus {
	s := topicStatus{Schema: statusSchema, Gates: map[string]gate{}}
	if b, err := os.ReadFile(filepath.Join(tdir, "status.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Gates == nil {
		s.Gates = map[string]gate{}
	}
	s.Schema = statusSchema
	return s
}

// writeAtomic replaces a file in one step, so a reader never sees half of it.
func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func writeStatus(tdir string, s topicStatus) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return writeAtomic(filepath.Join(tdir, "status.json"), append(b, '\n'))
}

// readCurriculum and writeCurriculum load and save a domain's topic list.
func readCurriculum(dir string) (curriculum, error) {
	var c curriculum
	b, err := os.ReadFile(filepath.Join(dir, "curriculum.json"))
	if err != nil {
		return c, fmt.Errorf("no curriculum.json: %w", err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("read curriculum.json: %w", err)
	}
	return c, nil
}

func writeCurriculum(dir string, c curriculum) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	return writeAtomic(filepath.Join(dir, "curriculum.json"), append(b, '\n'))
}

// editTopicDir checks the names and that the topic is in the curriculum.
func editTopicDir(root, domain, id string) (string, curriculum, int, error) {
	if !slugRE.MatchString(domain) || !slugRE.MatchString(id) {
		return "", curriculum{}, -1, errors.New("domain and topic must be lowercase letters, digits and dashes")
	}
	dir := filepath.Join(root, domain)
	c, err := readCurriculum(dir)
	if err != nil {
		return "", c, -1, err
	}
	for i, t := range c.Topics {
		if t.ID == id {
			return filepath.Join(dir, "topics", id), c, i, nil
		}
	}
	return "", c, -1, fmt.Errorf("no topic %s in %s", id, domain)
}

// trashDir is the macOS Trash, or <root>/.trash where there is none.
func trashDir(root string) string {
	if home, err := os.UserHomeDir(); err == nil {
		if fi, err := os.Stat(filepath.Join(home, ".Trash")); err == nil && fi.IsDir() {
			return filepath.Join(home, ".Trash")
		}
	}
	return filepath.Join(root, ".trash")
}

// toTrash moves dir into the Trash under a name that says what it was.
func toTrash(root, dir, name string) (string, error) {
	t := trashDir(root)
	if err := os.MkdirAll(t, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(t, name+" "+time.Now().Format("2006-01-02 15.04.05"))
	if err := os.Rename(dir, dst); err != nil {
		return "", fmt.Errorf("move to the Trash: %w", err)
	}
	return dst, nil
}

// commitGate commits the files a decision covers, and only those, in a
// domain that is a git repository. A failed commit is reported, not fatal.
func commitGate(dir string, paths []string, msg string) string {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return ""
	}
	have := []string{}
	for _, p := range paths {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
			have = append(have, p)
		}
	}
	if len(have) == 0 {
		return ""
	}
	add := exec.Command("git", append([]string{"-C", dir, "add", "--"}, have...)...)
	if out, err := add.CombinedOutput(); err != nil {
		return "not committed: " + strings.TrimSpace(string(out))
	}
	commit := exec.Command("git", append([]string{"-C", dir, "commit", "-q", "-m", msg, "--"}, have...)...)
	if out, err := commit.CombinedOutput(); err != nil {
		o := strings.TrimSpace(string(out))
		if strings.Contains(o, "nothing to commit") || strings.Contains(o, "no changes added") {
			return ""
		}
		return "not committed: " + o
	}
	return "committed"
}

type editRequest struct {
	Domain  string `json:"domain"`
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	File    string `json:"file"`
	Text    string `json:"text"`
	Gate    string `json:"gate"`
	State   string `json:"state"`
	Comment string `json:"comment"`
	Version string `json:"version"` // explainer gate: which page
	URL     string `json:"url"`     // publish gate: where it went
	// Autopilot, when set, runs the step that follows the decision with this model.
	Autopilot *autoChoice `json:"autopilot,omitempty"`
}

// handleCraftEdit serves
//
//	PATCH  /api/craft        {domain, title}            domain title
//	PATCH  /api/craft/topic  {domain, topic, title}     topic title
//	DELETE /api/craft?domain=  /api/craft/topic?domain=&topic=   to the Trash
//	PUT    /api/craft/doc    {domain, topic, file, text}         plan, notes, sources
//	POST   /api/craft/gate   {domain, topic, gate, state, …}     a decision
func (rt *Runtime) handleCraftEdit(w http.ResponseWriter, r *http.Request) {
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var req editRequest
	if r.Method == http.MethodDelete {
		q := r.URL.Query()
		req.Domain, req.Topic = q.Get("domain"), q.Get("topic")
	} else if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	out := map[string]any{}
	status := http.StatusOK
	err = func() error {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/api/craft":
			if !slugRE.MatchString(req.Domain) || req.Title == "" || len(req.Title) > 80 {
				return errors.New("give the domain a title (up to 80 characters)")
			}
			dir := filepath.Join(root, req.Domain)
			c, err := readCurriculum(dir)
			if err != nil {
				return err
			}
			c.Title = req.Title
			return writeCurriculum(dir, c)
		case r.Method == http.MethodPatch && r.URL.Path == "/api/craft/topic":
			if req.Title == "" || len(req.Title) > 80 {
				return errors.New("give the topic a title (up to 80 characters)")
			}
			_, c, i, err := editTopicDir(root, req.Domain, req.Topic)
			if err != nil {
				return err
			}
			c.Topics[i].Title = req.Title
			return writeCurriculum(filepath.Join(root, req.Domain), c)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/craft":
			if !slugRE.MatchString(req.Domain) {
				return errors.New("no such domain")
			}
			dir := filepath.Join(root, req.Domain)
			if _, err := readCurriculum(dir); err != nil {
				return err
			}
			dst, err := toTrash(root, dir, req.Domain)
			out["trash"] = homeRel(dst)
			return err
		case r.Method == http.MethodDelete && r.URL.Path == "/api/craft/topic":
			tdir, c, i, err := editTopicDir(root, req.Domain, req.Topic)
			if err != nil {
				return err
			}
			if _, err := os.Stat(tdir); err == nil {
				dst, err := toTrash(root, tdir, req.Domain+" - "+req.Topic)
				if err != nil {
					return err
				}
				out["trash"] = homeRel(dst)
			}
			c.Topics = append(c.Topics[:i], c.Topics[i+1:]...)
			return writeCurriculum(filepath.Join(root, req.Domain), c)
		case r.Method == http.MethodPut && r.URL.Path == "/api/craft/doc":
			g, ok := editable[req.File]
			if !ok {
				return errors.New("only plan.md, notes.md and sources.json can be edited here")
			}
			if req.File == "sources.json" {
				var list []json.RawMessage
				if json.Unmarshal([]byte(req.Text), &list) != nil {
					return errors.New("sources.json must be a JSON list")
				}
			}
			tdir, _, _, err := editTopicDir(root, req.Domain, req.Topic)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(tdir, 0o755); err != nil {
				return err
			}
			if err := writeAtomic(filepath.Join(tdir, req.File), []byte(req.Text)); err != nil {
				return err
			}
			// a change after approval needs approving again
			s := readStatus(tdir)
			if cur, ok := s.Gates[g]; !ok || cur.State == "approved" {
				s.Gates[g] = gate{State: "review", At: time.Now().UTC().Format(time.RFC3339)}
				if err := writeStatus(tdir, s); err != nil {
					return err
				}
			}
			out["gates"] = s.Gates
			return nil
		case r.Method == http.MethodPost && r.URL.Path == "/api/craft/gate":
			files, ok := gates[req.Gate]
			if !ok {
				return errors.New("gate is plan, notes, explainer or publish")
			}
			if req.State != "review" && req.State != "approved" && req.State != "changes" {
				return errors.New("state is review, approved or changes")
			}
			if len(req.Comment) > 4000 {
				return errors.New("keep the comment under 4000 characters")
			}
			tdir, _, _, err := editTopicDir(root, req.Domain, req.Topic)
			if err != nil {
				return err
			}
			if req.Gate == "explainer" && req.State == "approved" {
				if !explainerRE.MatchString(req.Version) {
					return errors.New("name the explainer page being approved, e.g. explainer-2.html")
				}
				if _, err := os.Stat(filepath.Join(tdir, req.Version)); err != nil {
					return fmt.Errorf("no %s in this topic", req.Version)
				}
				files = []string{req.Version}
			}
			s := readStatus(tdir)
			if req.Gate == "publish" && req.State == "approved" && req.URL == "" && req.Autopilot != nil && req.Autopilot.Host != "" {
				// the address of the approved page on the site Vercel builds
				host := strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(req.Autopilot.Host, "https://"), "http://"), "/"))
				if !hostRE.MatchString(host) {
					return errors.New("the site address should look like ml.vercel.app")
				}
				page := "explainer.html"
				if f := s0Files(tdir, "explainer"); len(f) > 0 {
					page = f[0]
				}
				req.URL = "https://" + host + "/topics/" + req.Topic + "/" + page
			}
			if req.Gate == "publish" && req.State == "approved" && req.URL != "" {
				u, err := url.Parse(req.URL)
				if err != nil || u.Scheme != "https" || u.Host == "" {
					return errors.New("the published address must be an https URL")
				}
				s.PublishedURL = u.String()
			}
			s.Gates[req.Gate] = gate{State: req.State, At: time.Now().UTC().Format(time.RFC3339), Comment: strings.TrimSpace(req.Comment), Files: files}
			if err := writeStatus(tdir, s); err != nil {
				return err
			}
			if req.State == "approved" || req.State == "changes" {
				paths := []string{"topics/" + req.Topic + "/status.json"}
				if req.State == "approved" {
					for _, f := range files {
						paths = append(paths, "topics/"+req.Topic+"/"+f)
					}
				}
				verb := map[string]string{"approved": "approve", "changes": "request changes to"}[req.State]
				if c := commitGate(filepath.Join(root, req.Domain), paths, verb+" "+req.Gate+": "+req.Topic); c != "" {
					out["git"] = c
				}
			}
			out["gates"] = s.Gates
			out["published_url"] = s.PublishedURL
			rt.log.Append(events.Event{Ev: "gate-decided", Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic, "gate": req.Gate, "state": req.State, "autopilot": req.Autopilot != nil}})
			rt.afterGate(root, req.Domain, req.Topic, req.Gate, req.State, req.Comment, req.Version, req.Autopilot)
			out["autopilot"] = req.Autopilot != nil
			return nil
		}
		status = http.StatusMethodNotAllowed
		return errors.New("method not allowed")
	}()
	if err != nil {
		if status == http.StatusOK {
			status = http.StatusBadRequest
		}
		http.Error(w, err.Error(), status)
		return
	}
	if r.Method != http.MethodPost {
		rt.log.Append(events.Event{Ev: "craft-edited", Tool: "learn", Data: map[string]any{"domain": req.Domain, "topic": req.Topic, "method": r.Method, "file": req.File}})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// s0Files is the files a gate approved, from status.json.
func s0Files(tdir, name string) []string { return readStatus(tdir).Gates[name].Files }
