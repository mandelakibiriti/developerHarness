package harness

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/devex/harness/internal/events"
)

// --- /api/craft: knowledge domains ("crafts") on this machine ---
//
// A domain is a folder under the knowledge root (default ~/knowledge) that is
// meant to become one private GitHub repository, published as a site at
// <your domain>/<domain>/. The browser only sends names; every path is built
// here and must stay inside the root.

const craftSchema = "craft@1"

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

type curriculum struct {
	Schema string  `json:"$schema"`
	Domain string  `json:"domain"`
	Title  string  `json:"title"`
	Topics []topic `json:"topics"`
}

type topic struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// knowledgeRoot is where domains live. HARNESS_KNOWLEDGE overrides it.
func knowledgeRoot() (string, error) {
	if d := os.Getenv("HARNESS_KNOWLEDGE"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return filepath.Join(home, "knowledge"), nil
}

// slugify turns a title into a folder name, or "" if nothing usable is left.
func slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if !slugRE.MatchString(s) {
		return ""
	}
	return s
}

var errExists = errors.New("already exists")

// createDomain writes the starter files for a new domain. It never overwrites.
func createDomain(root, domain, title string) error {
	if !slugRE.MatchString(domain) {
		return fmt.Errorf("domain %q must be lowercase letters, digits and dashes", domain)
	}
	dir := filepath.Join(root, domain)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("domain %s: %w", domain, errExists)
	}
	if title == "" {
		title = domain
	}
	cur, _ := json.MarshalIndent(curriculum{Schema: craftSchema, Domain: domain, Title: title, Topics: []topic{}}, "", "  ")
	files := map[string]string{
		"curriculum.json": string(cur) + "\n",
		"README.md":       fmt.Sprintf(craftReadme, title, domain, domain),
		"AGENTS.md":       strings.ReplaceAll(craftAgents, "{{domain}}", domain),
		".gitignore":      ".DS_Store\nnode_modules/\n_site/\n.vercel/\n",
		"publish.sh":      craftPublish,
		"vercel.json":     craftVercel,
		"topics/.gitkeep": "",
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return writeKit(dir, title)
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// createTopic adds a topic folder and its curriculum entry. It never overwrites.
func createTopic(root, domain, title string) (string, error) {
	if !slugRE.MatchString(domain) {
		return "", fmt.Errorf("domain %q is not valid", domain)
	}
	id := slugify(title)
	if id == "" {
		return "", errors.New("the topic needs a name with letters or digits in it")
	}
	dir := filepath.Join(root, domain)
	curPath := filepath.Join(dir, "curriculum.json")
	b, err := os.ReadFile(curPath)
	if err != nil {
		return "", fmt.Errorf("domain %s has no curriculum.json: %w", domain, err)
	}
	var c curriculum
	if err := json.Unmarshal(b, &c); err != nil {
		return "", fmt.Errorf("read %s: %w", curPath, err)
	}
	for _, t := range c.Topics {
		if t.ID == id {
			return "", fmt.Errorf("topic %s: %w", id, errExists)
		}
	}
	tdir := filepath.Join(dir, "topics", id)
	if err := os.MkdirAll(filepath.Join(tdir, "build"), 0o755); err != nil {
		return "", err
	}
	files := map[string]string{
		"notes.md":       fmt.Sprintf("# %s\n\nDomain: %s\n\n<!-- Written from the research step. Every claim cites an entry in sources.json; mark anything you could not source as UNSOURCED. -->\n", title, domain),
		"sources.json":   "[]\n",
		"build/.gitkeep": "",
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(tdir, filepath.FromSlash(rel)), []byte(body), 0o644); err != nil {
			return "", err
		}
	}
	c.Topics = append(c.Topics, topic{ID: id, Title: title})
	out, _ := json.MarshalIndent(c, "", "  ")
	if err := os.WriteFile(curPath, append(out, '\n'), 0o644); err != nil {
		return "", err
	}
	return id, nil
}

type topicState struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Notes     bool   `json:"notes"`   // notes.md has more than the stub
	Sources   int    `json:"sources"` // entries in sources.json
	Explainer bool   `json:"explainer"`
	Build     bool   `json:"build"` // build/ has something besides .gitkeep
	// Explainers lists every version, oldest first: explainer.html, explainer-2.html, ...
	Explainers []string `json:"explainers"`
	Plan       bool     `json:"plan"` // plan.md is there
	// Figures are the skill-drawn figures in figures/, e.g. figures/concept.html.
	Figures []string `json:"figures"`
	// Gates are the review decisions from status.json; PublishedURL is where
	// the publish step put it.
	Gates        map[string]gate `json:"gates"`
	PublishedURL string          `json:"published_url,omitempty"`
}

type domainState struct {
	Domain string       `json:"domain"`
	Title  string       `json:"title"`
	Path   string       `json:"path"`
	Git    bool         `json:"git"`
	Remote string       `json:"remote,omitempty"` // e.g. github.com/you/machine-learning
	Reader bool         `json:"reader"`           // index.html is the reader kit
	Topics []topicState `json:"topics"`
}

var remoteRE = regexp.MustCompile(`(?m)^\[remote "origin"\][^\[]*?url\s*=\s*(\S+)`)

// gitRemote reads origin's address from .git/config without running git.
func gitRemote(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		return ""
	}
	m := remoteRE.FindSubmatch(b)
	if m == nil {
		return ""
	}
	u := strings.TrimSuffix(string(m[1]), ".git")
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "git@")
	return strings.Replace(u, ":", "/", 1)
}

func listDomains(root string) []domainState {
	out := []domainState{}
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() || !slugRE.MatchString(e.Name()) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "curriculum.json"))
		if err != nil {
			continue
		}
		var c curriculum
		if json.Unmarshal(b, &c) != nil {
			continue
		}
		_, gitErr := os.Stat(filepath.Join(dir, ".git"))
		idx, _ := os.ReadFile(filepath.Join(dir, "index.html"))
		d := domainState{Domain: e.Name(), Title: c.Title, Path: homeRel(dir), Git: gitErr == nil, Remote: gitRemote(dir),
			Reader: strings.Contains(string(idx), "kit/reader.js"), Topics: []topicState{}}
		for _, t := range c.Topics {
			if !slugRE.MatchString(t.ID) {
				continue
			}
			td := filepath.Join(dir, "topics", t.ID)
			st := topicState{ID: t.ID, Title: t.Title}
			if n, err := os.ReadFile(filepath.Join(td, "notes.md")); err == nil && len(strings.TrimSpace(string(n))) > 200 {
				st.Notes = true
			}
			if s, err := os.ReadFile(filepath.Join(td, "sources.json")); err == nil {
				var list []json.RawMessage
				if json.Unmarshal(s, &list) == nil {
					st.Sources = len(list)
				}
			}
			st.Explainers = explainerVersions(td)
			st.Figures = []string{}
			if fs, _ := filepath.Glob(filepath.Join(td, "figures", "*.html")); len(fs) > 0 {
				for _, f := range fs {
					st.Figures = append(st.Figures, "figures/"+filepath.Base(f))
				}
			}
			if _, err := os.Stat(filepath.Join(td, "plan.md")); err == nil {
				st.Plan = true
			}
			ts := readStatus(td)
			st.Gates, st.PublishedURL = ts.Gates, ts.PublishedURL
			st.Explainer = len(st.Explainers) > 0
			if bs, err := os.ReadDir(filepath.Join(td, "build")); err == nil {
				for _, f := range bs {
					if f.Name() != ".gitkeep" {
						st.Build = true
					}
				}
			}
			d.Topics = append(d.Topics, st)
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Domain < out[j].Domain })
	return out
}

func (rt *Runtime) handleCraft(w http.ResponseWriter, r *http.Request) {
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	switch {
	case r.Method == http.MethodPatch || r.Method == http.MethodDelete:
		rt.handleCraftEdit(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/craft":
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"root": homeRel(root), "domains": listDomains(root)})
	case r.Method == http.MethodPost && (r.URL.Path == "/api/craft" || r.URL.Path == "/api/craft/topic"):
		var req struct {
			Domain string `json:"domain"`
			Title  string `json:"title"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		var id string
		if r.URL.Path == "/api/craft" {
			req.Domain = slugify(req.Domain)
			err = createDomain(root, req.Domain, strings.TrimSpace(req.Title))
			id = req.Domain
		} else {
			id, err = createTopic(root, req.Domain, strings.TrimSpace(req.Title))
		}
		switch {
		case errors.Is(err, errExists):
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case err != nil:
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rt.log.Append(events.Event{Ev: "craft-created", Tool: "learn", Data: map[string]any{"id": id}})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// homeRel shows a path under the user's home folder as ~/..., with forward
// slashes, so explainers and copied commands read the same on every machine
// (the shell expands ~ when a command runs).
func homeRel(p string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	rel, err := filepath.Rel(home, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return p
	}
	if rel == "." {
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}
