package harness

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

// Publishing a domain on your main site, in three steps:
//  1. the main site's repository, checked with your own git credentials
//     (credential helper or SSH agent; nothing is asked or stored here);
//  2. the address the domain's own pages are served from (its Vercel
//     project);
//  3. its vercel.json gets one redirect and two rewrites for /<domain>/,
//     committed and pushed from a clone the harness keeps for this.
// A status per domain says whether it is mapped, pushed, and has the
// current reader.

type siteConfig struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// siteDir holds the site settings and the harness's own clone of the site.
func siteDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "harness", "site")
}

func readSite() siteConfig {
	var c siteConfig
	b, _ := os.ReadFile(filepath.Join(siteDir(), "site.json"))
	_ = json.Unmarshal(b, &c)
	return c
}

func writeSite(c siteConfig) error {
	if err := os.MkdirAll(siteDir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(filepath.Join(siteDir(), "site.json"), b, 0o600)
}

// repoURLRE: https or ssh remotes only, never a local path, a file:// URL or
// something git would read as an option.
var repoURLRE = regexp.MustCompile(`^(https://[A-Za-z0-9.-]+(:\d+)?/[\w.~/-]+|ssh://[\w.-]+@[A-Za-z0-9.-]+(:\d+)?/[\w.~/-]+|[\w.-]+@[A-Za-z0-9.-]+:[\w.~/-]+)$`)

// allowRepo checks a pasted address; tests let a local bare repo through.
var allowRepo = repoURLRE.MatchString

var siteMu sync.Mutex

// siteGit runs git without ever waiting for a password or a passphrase: it
// uses what is already set up (gh's credential helper, the keychain, an SSH
// agent) or fails.
func siteGit(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	sub := ""
	for i := 0; i < len(args); i++ { // the subcommand, for the error
		if args[i] == "-C" || args[i] == "-c" {
			i++
			continue
		}
		sub = args[i]
		break
	}
	cmd := exec.CommandContext(ctx, gitBin, args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "GCM_INTERACTIVE=never")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", sub, clip(strings.TrimSpace(string(out)), 400))
	}
	return strings.TrimSpace(string(out)), nil
}

// testSite asks the remote for its default branch: proof the credentials on
// this machine can read it.
func testSite(ctx context.Context, repo string) (string, error) {
	out, err := siteGit(ctx, "", "ls-remote", "--symref", repo, "HEAD")
	if err != nil {
		return "", authHint(err)
	}
	if m := regexp.MustCompile(`ref: refs/heads/(\S+)\s+HEAD`).FindStringSubmatch(out); m != nil {
		return m[1], nil
	}
	return "main", nil
}

func authHint(err error) error {
	s := err.Error()
	switch {
	case strings.Contains(s, "Permission denied (publickey)") || strings.Contains(s, "Host key verification failed"):
		return fmt.Errorf("%s · SSH: add your key to the agent (ssh-add) and connect once in a terminal (ssh -T git@github.com) to trust the host", s)
	case strings.Contains(s, "could not read Username") || strings.Contains(s, "Authentication failed") || strings.Contains(s, "terminal prompts disabled"):
		return fmt.Errorf("%s · HTTPS: let git use your GitHub login with gh auth setup-git, or use the SSH address", s)
	case strings.Contains(s, "not found") || strings.Contains(s, "Repository not found"):
		return fmt.Errorf("%s · check the address, and that this account can see the private repo", s)
	}
	return err
}

// siteCheckout brings the harness's clone of the site to the remote's tip.
// The clone is the harness's own, so local changes in it are thrown away.
func siteCheckout(ctx context.Context, c siteConfig) (string, error) {
	sum := sha256.Sum256([]byte(c.Repo))
	dir := filepath.Join(siteDir(), "repo-"+hex.EncodeToString(sum[:6]))
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		os.RemoveAll(dir)
		if _, err := siteGit(ctx, "", "clone", "-q", "--branch", c.Branch, "--", c.Repo, dir); err != nil {
			return "", authHint(err)
		}
		return dir, nil
	}
	if _, err := siteGit(ctx, dir, "fetch", "-q", "origin", c.Branch); err != nil {
		return "", authHint(err)
	}
	if _, err := siteGit(ctx, dir, "checkout", "-q", "-B", c.Branch, "origin/"+c.Branch); err != nil {
		return "", err
	}
	_, err := siteGit(ctx, dir, "reset", "-q", "--hard", "origin/"+c.Branch)
	return dir, err
}

type vercelRoute struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Permanent   *bool  `json:"permanent,omitempty"`
}

func domainRoutes(dn, host string) (redirect vercelRoute, rewrites []vercelRoute) {
	f := false
	return vercelRoute{"/" + dn, "/" + dn + "/", &f}, []vercelRoute{
		{"/" + dn + "/", "https://" + host + "/", nil},
		{"/" + dn + "/:path*", "https://" + host + "/:path*", nil},
	}
}

// mapDomain adds the domain's redirect and two rewrites to a vercel.json,
// first in their lists so a catch-all rewrite cannot shadow them. Every
// other key, entry and the key order are kept. changed is false when the
// three are already there for this host. mapped reports the host they point
// at now, if any.
func mapDomain(raw []byte, dn, host string) (out []byte, changed bool, now string, err error) {
	keys, vals, err := orderedObject(raw)
	if err != nil {
		return nil, false, "", fmt.Errorf("vercel.json is not a JSON object: %w", err)
	}
	red, rew := domainRoutes(dn, host)
	ours := map[string]bool{red.Source: true, rew[0].Source: true, rew[1].Source: true}
	strip := func(key string, add []vercelRoute) (int, error) {
		var list []json.RawMessage
		if v, ok := vals[key]; ok {
			if err := json.Unmarshal(v, &list); err != nil {
				return 0, fmt.Errorf("%s in vercel.json is not a list", key)
			}
		}
		found := 0
		kept := []json.RawMessage{}
		for _, e := range list {
			var r vercelRoute
			if json.Unmarshal(e, &r) == nil && ours[r.Source] {
				for _, a := range add {
					if a.Source == r.Source && a.Destination == r.Destination {
						found++
					}
				}
				if strings.HasPrefix(r.Destination, "https://") && now == "" {
					now = strings.SplitN(strings.TrimPrefix(r.Destination, "https://"), "/", 2)[0]
				}
				continue
			}
			kept = append(kept, e)
		}
		next := make([]json.RawMessage, 0, len(kept)+len(add))
		for _, a := range add {
			b, _ := json.Marshal(a)
			next = append(next, b)
		}
		next = append(next, kept...)
		b, _ := json.Marshal(next)
		if _, ok := vals[key]; !ok {
			keys = append(keys, key)
		}
		vals[key] = b
		return found, nil
	}
	nr, err := strip("redirects", []vercelRoute{red})
	if err != nil {
		return nil, false, "", err
	}
	nw, err := strip("rewrites", rew)
	if err != nil {
		return nil, false, "", err
	}
	if nr == 1 && nw == 2 {
		return raw, false, now, nil
	}
	var b bytes.Buffer
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteString(":")
		b.Write(vals[k])
	}
	b.WriteString("}")
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, b.Bytes(), "", "  "); err != nil {
		return nil, false, "", err
	}
	pretty.WriteString("\n")
	return pretty.Bytes(), true, now, nil
}

// orderedObject reads a JSON object's keys in order with their raw values.
func orderedObject(raw []byte) ([]string, map[string]json.RawMessage, error) {
	vals := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, vals, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, nil, errors.New("expected {")
	}
	var keys []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if _, dup := vals[k]; !dup {
			keys = append(keys, k)
		}
		vals[k] = v
	}
	return keys, vals, nil
}

// domainGit is what is left to push in a domain's own repository.
type domainGit struct {
	Repo    bool   `json:"repo"`
	Remote  string `json:"remote,omitempty"`
	Changes int    `json:"changes"` // files changed and not committed
	Ahead   int    `json:"ahead"`   // commits not pushed; -1: never pushed
}

func readDomainGit(ctx context.Context, dir string) domainGit {
	g := domainGit{Remote: gitRemote(dir)}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return g
	}
	g.Repo = true
	if out, err := siteGit(ctx, dir, "status", "--porcelain"); err == nil && out != "" {
		g.Changes = len(strings.Split(out, "\n"))
	}
	if out, err := siteGit(ctx, dir, "rev-list", "--count", "@{u}..HEAD"); err == nil {
		fmt.Sscan(out, &g.Ahead)
	} else {
		g.Ahead = -1
	}
	return g
}

// kitCurrent says whether a domain has the reader, and the newest one.
func kitCurrent(dir, title string) (installed, current bool) {
	current = true
	for rel, src := range kitFiles {
		have, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return rel != "index.html" || installed, false
		}
		want, _ := siteKit.ReadFile(src)
		w := string(want)
		if rel == "index.html" {
			w = strings.ReplaceAll(w, "{{title}}", htmlEscape(title))
			installed = strings.Contains(string(have), "kit/reader.js")
		}
		if string(have) != w {
			current = false
		}
	}
	return installed, current
}

// /api/craft/site GET: the main site's repo; POST test {repo}: check and keep
// it. /api/craft/site/map POST {domain, host, apply}: preview, or apply and
// push, the domain's entries. /api/craft/site/status GET ?domain&host.
// /api/craft/site/push POST {domain}: commit and push the domain repo.
func (rt *Runtime) handleSite(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	fail := func(code int, err error) { http.Error(w, err.Error(), code) }
	var req struct {
		Repo, Domain, Host string
		Apply              bool
	}
	if r.Method == http.MethodPost && json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
		fail(http.StatusBadRequest, errors.New("bad json"))
		return
	}
	if r.Method == http.MethodGet {
		req.Domain, req.Host = r.URL.Query().Get("domain"), r.URL.Query().Get("host")
	}
	req.Repo = strings.TrimSpace(req.Repo)
	req.Host = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(req.Host), "https://"), "http://"), "/"))
	domainDir := func() (string, string, error) {
		root, err := knowledgeRoot()
		if err != nil {
			return "", "", err
		}
		if !slugRE.MatchString(req.Domain) {
			return "", "", errors.New("name a domain")
		}
		dir := filepath.Join(root, req.Domain)
		c, err := readCurriculum(dir)
		if err != nil {
			return "", "", errors.New("no such domain")
		}
		return dir, orDefault(c.Title, req.Domain), nil
	}
	ctx := r.Context()
	switch {
	case r.URL.Path == "/api/craft/site" && r.Method == http.MethodGet:
		reply(readSite())

	case r.URL.Path == "/api/craft/site" && r.Method == http.MethodPost:
		if !allowRepo(req.Repo) {
			fail(http.StatusBadRequest, errors.New("paste the repository's https:// or git@ address"))
			return
		}
		branch, err := testSite(ctx, req.Repo)
		if err != nil {
			reply(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		via := "HTTPS (your git credentials)"
		if !strings.HasPrefix(req.Repo, "https://") {
			via = "SSH (your keys)"
		}
		if err := writeSite(siteConfig{Repo: req.Repo, Branch: branch}); err != nil {
			fail(http.StatusInternalServerError, err)
			return
		}
		rt.log.Append(events.Event{Ev: "site-connected", Tool: "learn", Data: map[string]any{"branch": branch}})
		reply(map[string]any{"ok": true, "branch": branch, "via": via})

	case r.URL.Path == "/api/craft/site/map" && r.Method == http.MethodPost:
		c := readSite()
		if c.Repo == "" {
			fail(http.StatusConflict, errors.New("test the connection to your main site's repo first (step 1)"))
			return
		}
		if _, _, err := domainDir(); err != nil {
			fail(http.StatusBadRequest, err)
			return
		}
		if !hostRE.MatchString(req.Host) {
			fail(http.StatusBadRequest, errors.New("paste the address the domain is served from, e.g. ml-notes.vercel.app (step 2)"))
			return
		}
		siteMu.Lock()
		defer siteMu.Unlock()
		dir, err := siteCheckout(ctx, c)
		if err != nil {
			fail(http.StatusBadGateway, err)
			return
		}
		p := filepath.Join(dir, "vercel.json")
		before, _ := os.ReadFile(p)
		after, changed, now, err := mapDomain(before, req.Domain, req.Host)
		if err != nil {
			fail(http.StatusUnprocessableEntity, err)
			return
		}
		red, rew := domainRoutes(req.Domain, req.Host)
		out := map[string]any{"changed": changed, "mapped_to": now, "redirect": red, "rewrites": rew, "branch": c.Branch, "exists": len(before) > 0}
		if !changed || !req.Apply {
			reply(out)
			return
		}
		if err := os.WriteFile(p, after, 0o644); err != nil {
			fail(http.StatusInternalServerError, err)
			return
		}
		msg := "Serve /" + req.Domain + "/ from " + req.Host
		for _, step := range [][]string{{"add", "vercel.json"}, {"commit", "-q", "-m", msg}, {"push", "-q", "origin", "HEAD:" + c.Branch}} {
			if _, err := siteGit(ctx, dir, step...); err != nil {
				fail(http.StatusBadGateway, authHint(err))
				return
			}
		}
		sha, _ := siteGit(ctx, dir, "rev-parse", "--short", "HEAD")
		rt.log.Append(events.Event{Ev: "site-mapped", Tool: "learn", Data: map[string]any{"domain": req.Domain, "host": req.Host, "commit": sha}})
		out["pushed"], out["commit"] = true, sha
		reply(out)

	case r.URL.Path == "/api/craft/site/status" && r.Method == http.MethodGet:
		dir, title, err := domainDir()
		if err != nil {
			fail(http.StatusBadRequest, err)
			return
		}
		installed, current := kitCurrent(dir, title)
		out := map[string]any{"domain": readDomainGit(ctx, dir), "reader": map[string]bool{"installed": installed, "current": current}}
		c := readSite()
		site := map[string]any{"configured": c.Repo != ""}
		if c.Repo != "" && hostRE.MatchString(req.Host) {
			siteMu.Lock()
			d, err := siteCheckout(ctx, c)
			if err == nil {
				b, _ := os.ReadFile(filepath.Join(d, "vercel.json"))
				_, changed, now, err2 := mapDomain(b, req.Domain, req.Host)
				site["mapped"], site["mapped_to"] = err2 == nil && !changed, now
			} else {
				site["error"] = err.Error()
			}
			siteMu.Unlock()
		}
		out["site"] = site
		reply(out)

	case r.URL.Path == "/api/craft/site/push" && r.Method == http.MethodPost:
		dir, _, err := domainDir()
		if err != nil {
			fail(http.StatusBadRequest, err)
			return
		}
		g := readDomainGit(ctx, dir)
		if !g.Repo || g.Remote == "" {
			fail(http.StatusConflict, errors.New("the domain folder is not a repository with a remote yet: gh repo create "+req.Domain+" --private --source . --push"))
			return
		}
		if g.Changes > 0 {
			if _, err := siteGit(ctx, dir, "add", "-A"); err != nil {
				fail(http.StatusInternalServerError, err)
				return
			}
			if _, err := siteGit(ctx, dir, "commit", "-q", "-m", "Publish "+req.Domain); err != nil {
				fail(http.StatusInternalServerError, err)
				return
			}
		}
		args := []string{"push", "-q"}
		if g.Ahead < 0 {
			args = append(args, "-u", "origin", "HEAD")
		}
		if _, err := siteGit(ctx, dir, args...); err != nil {
			fail(http.StatusBadGateway, authHint(err))
			return
		}
		rt.log.Append(events.Event{Ev: "domain-pushed", Tool: "learn", Data: map[string]any{"domain": req.Domain, "files": g.Changes}})
		reply(map[string]any{"pushed": true, "domain": readDomainGit(ctx, dir)})

	default:
		fail(http.StatusMethodNotAllowed, errors.New("method not allowed"))
	}
}
