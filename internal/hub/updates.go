package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Update says whether a pinned install has moved on upstream. Nothing here
// changes a pin: a person reads the diff, then changes it.
type Update struct {
	ID      string `json:"id"`
	What    string `json:"what"`   // skill commit, npm version, or the skills CLI
	Pinned  string `json:"pinned"` // what the catalog installs
	Latest  string `json:"latest,omitempty"`
	Behind  int    `json:"behind,omitempty"` // commits, for a skill
	Review  string `json:"review,omitempty"` // where to read what changed
	Note    string `json:"note,omitempty"`   // not pinned, or why it could not be checked
	Current bool   `json:"current"`
	// Command, when there is a newer version, installs it. For a skill it is
	// the same pinned command at the newer commit: read Review first.
	Command string `json:"command,omitempty"`
	latest  string // full commit, to build Command
}

// upstream holds the two services asked; tests point them at a fake.
type upstream struct {
	github, npm string
	client      *http.Client
}

func defaultUpstream() upstream {
	return upstream{github: "https://api.github.com", npm: "https://registry.npmjs.org",
		client: &http.Client{Timeout: 10 * time.Second}}
}

// Updates checks every pinned install in tools, plus the skills CLI itself,
// and Homebrew tools that are installed. It sends only public repository and
// package names; Homebrew is asked locally.
func Updates(ctx context.Context, tools []Tool) []Update {
	dirs := installDirs()
	return defaultUpstream().updates(ctx, tools, dirs, skillAgents(tools, dirs), brewOutdated)
}

// outdatedFunc reports, for the named Homebrew formulae, the newer version of
// each one that is outdated.
type outdatedFunc func(ctx context.Context, dirs, names []string) (map[string]string, error)

func (u upstream) updates(ctx context.Context, tools []Tool, dirs, agents []string, outdated outdatedFunc) []Update {
	var out []Update
	var brews []Tool
	skills := false
	for _, t := range tools {
		if t.Install == nil {
			continue
		}
		switch in := *t.Install; in.Manager {
		case "skill":
			skills = true
			up := u.skill(ctx, t.ID, in)
			if up.latest != "" {
				next := in
				next.Version = up.latest
				if st, err := next.steps(t.ID, agents); err == nil {
					up.Command = strings.Join(st[0], " ")
				}
			}
			out = append(out, up)
		case "npm":
			up := u.npmPackage(ctx, t.ID, "npm version", in.Package, in.Version)
			if !up.Current && up.Latest != "" && verRE.MatchString(up.Latest) {
				up.Command = "npm install -g " + in.Package + "@" + up.Latest
			}
			out = append(out, up)
		case "pipx":
			out = append(out, Update{ID: t.ID, What: "PyPI version", Pinned: in.Version, Note: "not checked yet; see pypi.org/project/" + in.Package})
		case "brew":
			brews = append(brews, t)
		}
	}
	out = append(out, u.brew(ctx, brews, dirs, outdated)...)
	if skills {
		name, version, _ := strings.Cut(SkillsCLI, "@")
		up := u.npmPackage(ctx, "skills-cli", "skills CLI (npm "+name+")", name, version)
		if !up.Current && up.Latest != "" {
			up.Note = "pinned in the harness (SkillsCLI in internal/hub/install.go); it moves with a harness update after its changes are read"
		}
		out = append(out, up)
	}
	return out
}

// brew reports Homebrew tools. They are not pinned: only installed ones are
// checked, by asking the local brew which are outdated.
func (u upstream) brew(ctx context.Context, tools []Tool, dirs []string, outdated outdatedFunc) []Update {
	var names []string
	var installed []Tool
	for _, t := range tools {
		if found, _ := find(t, dirs); found {
			names = append(names, t.Install.Package)
			installed = append(installed, t)
		}
	}
	if len(installed) == 0 {
		return nil
	}
	newer, err := outdated(ctx, dirs, names)
	var out []Update
	for _, t := range installed {
		up := Update{ID: t.ID, What: "Homebrew", Pinned: "installed"}
		switch v, ok := newer[t.Install.Package]; {
		case err != nil:
			up.Note = "could not check: " + err.Error()
		case ok:
			up.Latest, up.Command = v, "brew upgrade "+t.Install.Package
			up.Review = "https://formulae.brew.sh/formula/" + url.PathEscape(t.Install.Package)
		default:
			up.Current = true
		}
		out = append(out, up)
	}
	return out
}

// brewOutdated asks Homebrew (on this machine, no auto-update) which of
// names are outdated and what the newer version is.
func brewOutdated(ctx context.Context, dirs, names []string) (map[string]string, error) {
	brew := resolveBin("brew", dirs)
	if brew == "" {
		return nil, errors.New("brew is not installed")
	}
	for _, n := range names {
		if !pkgRE.MatchString(n) {
			return nil, fmt.Errorf("package name %q is not allowed", n)
		}
	}
	cmd := exec.CommandContext(ctx, brew, append([]string{"outdated", "--json=v2", "--formula"}, names...)...)
	cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1")
	b, err := cmd.Output()
	if err != nil && len(b) == 0 { // brew outdated exits 1 when something is outdated
		return nil, err
	}
	var v struct {
		Formulae []struct {
			Name    string `json:"name"`
			Current string `json:"current_version"`
		} `json:"formulae"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range v.Formulae {
		out[f.Name] = f.Current
	}
	return out, nil
}

func (u upstream) skill(ctx context.Context, id string, in Install) Update {
	up := Update{ID: id, What: "skill commit", Pinned: short(in.Version)}
	if !repoRE.MatchString(in.Package) || !shaRE.MatchString(in.Version) {
		up.Note = "not pinned to a commit"
		return up
	}
	var cmp struct {
		AheadBy int    `json:"ahead_by"`
		HTMLURL string `json:"html_url"`
		Commits []struct {
			SHA string `json:"sha"`
		} `json:"commits"`
	}
	if err := u.get(ctx, u.github+"/repos/"+in.Package+"/compare/"+in.Version+"...HEAD", &cmp); err != nil {
		up.Note = "could not check: " + err.Error()
		return up
	}
	up.Behind, up.Current = cmp.AheadBy, cmp.AheadBy == 0
	up.Latest = up.Pinned
	if n := len(cmp.Commits); n > 0 && cmp.AheadBy > 0 && shaRE.MatchString(cmp.Commits[n-1].SHA) {
		up.latest = cmp.Commits[n-1].SHA
		up.Latest = short(up.latest)
		up.Review = cmp.HTMLURL
	}
	return up
}

func (u upstream) npmPackage(ctx context.Context, id, what, name, pinned string) Update {
	up := Update{ID: id, What: what, Pinned: pinned}
	var v struct {
		Version string `json:"version"`
	}
	if err := u.get(ctx, u.npm+"/"+url.PathEscape(name)+"/latest", &v); err != nil {
		up.Note = "could not check: " + err.Error()
		return up
	}
	up.Latest, up.Current = v.Version, v.Version == pinned
	if !up.Current {
		up.Review = "https://www.npmjs.com/package/" + name + "?activeTab=versions"
	}
	return up
}

func (u upstream) get(ctx context.Context, target string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "harness-hub")
	resp, err := u.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
