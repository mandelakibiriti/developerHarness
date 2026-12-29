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
	"path/filepath"
	"regexp"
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
	// Run is Command as the steps Update now runs, without a shell; Dir is
	// the checkout they run in (git checkouts only).
	Run [][]string `json:"run,omitempty"`
	Dir string     `json:"dir,omitempty"`
	// Package is the npm package or Homebrew formula, to ask this machine
	// whether it has been updated since the check.
	Package string `json:"package,omitempty"`
	// Info marks a newer version you cannot update here (the skills CLI is
	// pinned in the harness itself): shown, never counted as an update.
	Info   bool   `json:"info,omitempty"`
	latest string // full commit, to build Command
}

// upstream holds the two services asked; tests point them at a fake.
type upstream struct {
	github, npm string
	client      *http.Client
	// lock is the skills CLI's record of what it installed, at which commit.
	lock string
	// git runs git for checkouts; tests swap it.
	git func(ctx context.Context, dir string, args ...string) (string, error)
	// npmLocal is the version of a global npm package on this machine, ""
	// when it is not installed; tests swap it.
	npmLocal func(ctx context.Context, pkg string) string
}

func defaultUpstream() upstream {
	home, _ := os.UserHomeDir()
	return upstream{github: "https://api.github.com", npm: "https://registry.npmjs.org",
		client: &http.Client{Timeout: 10 * time.Second},
		lock:   filepath.Join(home, ".agents", ".skill-lock.json"), git: runGit, npmLocal: npmGlobal}
}

// npmGlobal asks npm which version of pkg is installed globally.
func npmGlobal(ctx context.Context, pkg string) string {
	npm := resolveBin("npm", installDirs())
	if npm == "" || !pkgRE.MatchString(pkg) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, npm, "ls", "-g", "--depth=0", "--json", pkg).Output() // exits 1 when missing
	var v struct {
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.Dependencies[pkg].Version
}

// brewLocal is the installed version of a Homebrew formula, "" if none.
func brewLocal(ctx context.Context, pkg string) string {
	brew := resolveBin("brew", installDirs())
	if brew == "" || !pkgRE.MatchString(pkg) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, brew, "list", "--versions", pkg)
	cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1")
	b, _ := cmd.Output()
	f := strings.Fields(string(b)) // "rtk 0.9.1 0.9.0": newest last
	if len(f) < 2 {
		return ""
	}
	return f[len(f)-1]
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
			if dir := checkoutDir(t); dir != "" && u.git != nil {
				out = append(out, u.checkout(ctx, t.ID, dir))
			}
			continue
		}
		switch in := *t.Install; in.Manager {
		case "skill":
			skills = true
			// what is installed, not what the catalog pins: after an update
			// the newer commit is the one to compare from
			if c := u.installedSkill(t.ID, in.Package); c != "" {
				in.Version = c
			}
			up := u.skill(ctx, t.ID, in)
			if up.latest != "" {
				next := in
				next.Version = up.latest
				if st, err := next.steps(t.ID, agents); err == nil {
					up.Command, up.Run = strings.Join(st[0], " "), st[:1]
				}
			}
			out = append(out, up)
		case "npm":
			// what is installed, not what the catalog pins, as for skills
			pin := in.Version
			if u.npmLocal != nil {
				if v := u.npmLocal(ctx, in.Package); v != "" {
					pin = v
				}
			}
			up := u.npmPackage(ctx, t.ID, "npm version", in.Package, pin)
			if !up.Current && up.Latest != "" && verRE.MatchString(up.Latest) {
				up.Package = in.Package
				up.Command = "npm install -g " + in.Package + "@" + up.Latest
				up.Run = [][]string{{"npm", "install", "-g", in.Package + "@" + up.Latest}}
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
			up.Info = true
			up.Note = "pinned in the harness (SkillsCLI in internal/hub/install.go); it moves with a harness update after its changes are read, nothing to do here"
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
			up.Latest, up.Command, up.Package = v, "brew upgrade "+t.Install.Package, t.Install.Package
			up.Run = [][]string{{"brew", "upgrade", t.Install.Package}}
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

// installedSkill is the commit the skills CLI installed for a skill from
// repo, from its lock file; "" when it has no record.
func (u upstream) installedSkill(id, repo string) string {
	if u.lock == "" {
		return ""
	}
	b, err := os.ReadFile(u.lock)
	if err != nil {
		return ""
	}
	var lock struct {
		Skills map[string]struct {
			Commit string `json:"commit"`
			Source string `json:"source"`
		} `json:"skills"`
	}
	if json.Unmarshal(b, &lock) != nil {
		return ""
	}
	e, ok := lock.Skills[id]
	if !ok || !strings.EqualFold(e.Source, repo) || !shaRE.MatchString(e.Commit) {
		return ""
	}
	return e.Commit
}

// installedSkillAny is the commit the skills CLI installed for a skill,
// from whichever repo.
func (u upstream) installedSkillAny(id string) string {
	b, err := os.ReadFile(u.lock)
	if err != nil {
		return ""
	}
	var lock struct {
		Skills map[string]struct {
			Commit string `json:"commit"`
		} `json:"skills"`
	}
	if json.Unmarshal(b, &lock) != nil || !shaRE.MatchString(lock.Skills[id].Commit) {
		return ""
	}
	return lock.Skills[id].Commit
}

// checkoutDir is the git checkout a tool runs from (its cwd, install folder
// or process path), "" when it has none.
func checkoutDir(t Tool) string {
	for _, d := range append(append([]string{t.Cwd}, t.Detect.Dirs...), t.Process...) {
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		d = filepath.Clean(d)
		if fi, err := os.Stat(filepath.Join(d, ".git")); err == nil && (fi.IsDir() || fi.Mode().IsRegular()) {
			return d
		}
	}
	return ""
}

// checkout fetches a tool's git checkout from its own remote and says how far
// behind it is. The command pulls, then starts it again with its start.sh.
func (u upstream) checkout(ctx context.Context, id, dir string) Update {
	up := Update{ID: id, What: "git checkout", Dir: dir}
	head, err := u.git(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		up.Note = "could not read the checkout: " + err.Error()
		return up
	}
	up.Pinned = short(head)
	if _, err := u.git(ctx, dir, "fetch", "--quiet"); err != nil {
		up.Note = "could not fetch: " + err.Error()
		return up
	}
	tip, err := u.git(ctx, dir, "rev-parse", "@{u}")
	if err != nil {
		up.Note = "the branch tracks no remote branch"
		return up
	}
	n, _ := u.git(ctx, dir, "rev-list", "--count", "HEAD..@{u}")
	fmt.Sscan(n, &up.Behind)
	up.Latest, up.Current = short(tip), up.Behind == 0
	if up.Current {
		return up
	}
	cd := dir
	if home, _ := os.UserHomeDir(); home != "" && strings.HasPrefix(dir, home+string(filepath.Separator)) {
		cd = "~" + dir[len(home):]
	}
	up.Command = "cd " + shellQuote(cd) + " && git pull"
	// Update now pulls only what fast-forwards: a checkout with its own
	// commits is left for you to merge
	up.Run = [][]string{{"git", "pull", "--ff-only"}}
	if fi, err := os.Stat(filepath.Join(dir, "start.sh")); err == nil && fi.Mode()&0o111 != 0 {
		up.Command += " && ./start.sh"
	}
	if remote, err := u.git(ctx, dir, "remote", "get-url", "origin"); err == nil {
		if m := githubRE.FindStringSubmatch(remote); m != nil {
			up.Review = "https://github.com/" + m[1] + "/compare/" + head + "..." + tip
		}
	}
	return up
}

var githubRE = regexp.MustCompile(`^(?:https://github\.com/|git@github\.com:)([\w.-]+/[\w.-]+?)(?:\.git)?/?$`)

// shellQuote leaves a plain path (the ~ too) as it is and quotes the rest.
func shellQuote(s string) string {
	if regexp.MustCompile(`^[\w./~-]+$`).MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("%s", strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
