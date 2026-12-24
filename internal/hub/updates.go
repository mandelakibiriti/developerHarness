package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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

// Updates checks every pinned install in tools, plus the skills CLI itself.
// It sends only public repository and package names.
func Updates(ctx context.Context, tools []Tool) []Update {
	return defaultUpstream().updates(ctx, tools)
}

func (u upstream) updates(ctx context.Context, tools []Tool) []Update {
	var out []Update
	skills := false
	for _, t := range tools {
		if t.Install == nil {
			continue
		}
		switch in := *t.Install; in.Manager {
		case "skill":
			skills = true
			out = append(out, u.skill(ctx, t.ID, in))
		case "npm":
			out = append(out, u.npmPackage(ctx, t.ID, "npm version", in.Package, in.Version))
		case "pipx":
			out = append(out, Update{ID: t.ID, What: "PyPI version", Pinned: in.Version, Note: "not checked yet; see pypi.org/project/" + in.Package})
		case "brew":
			out = append(out, Update{ID: t.ID, What: "Homebrew", Pinned: "latest", Current: true, Note: "not pinned: brew upgrade " + in.Package + " moves it"})
		}
	}
	if skills {
		name, version, _ := strings.Cut(SkillsCLI, "@")
		out = append(out, u.npmPackage(ctx, "skills-cli", "skills CLI (npm "+name+")", name, version))
	}
	return out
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
	if n := len(cmp.Commits); n > 0 && cmp.AheadBy > 0 {
		up.Latest = short(cmp.Commits[n-1].SHA)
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
