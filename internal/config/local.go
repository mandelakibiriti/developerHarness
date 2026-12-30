package config

// Local remotes: where this install sends backups and agent sessions, kept out of the repo.
//
// harness.json is shared (it may be committed, and this repo is public), so a store or planner
// address in it is visible to anyone who reads the repo. The local file holds those addresses,
// project names and tokens per project folder, in the user's config folder with 0600 permissions,
// like the backup key. It overrides harness.json; environment variables override both.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LocalPath is the local remotes file: HARNESS_LOCAL_CONFIG, else <user config dir>/harness/remotes.json.
func LocalPath() string {
	if p := os.Getenv("HARNESS_LOCAL_CONFIG"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "harness", "remotes.json")
}

// Remote is one destination. Token and Bypass are secrets: they are saved here and never returned by the API.
type Remote struct {
	URL     string `json:"url"`
	Project string `json:"project"`
	Token   string `json:"token,omitempty"`
	Bypass  string `json:"bypass,omitempty"`
	// Every is how often the store gets the sealed session summary and, when anything changed, a
	// backup: a duration from 15m to 24h, or "off" for only when asked. Empty is DefaultEvery.
	Every string `json:"every,omitempty"`
}

// DefaultEvery is how often sealed sessions and backups go to the store when nothing is set.
const DefaultEvery = time.Hour

// SendEvery reads a Remote's Every: 0 for off.
func SendEvery(every string) (time.Duration, error) {
	switch every {
	case "":
		return DefaultEvery, nil
	case "off":
		return 0, nil
	}
	d, err := time.ParseDuration(every)
	if err != nil || d < 15*time.Minute || d > 24*time.Hour {
		return 0, fmt.Errorf("send every must be off, or 15m to 24h")
	}
	return d, nil
}

// LocalProject is one project folder's remotes.
type LocalProject struct {
	Store   *Remote `json:"store,omitempty"`
	Planner *Remote `json:"planner,omitempty"`
}

type localFile struct {
	Projects map[string]LocalProject `json:"projects"`
}

func readLocal() (localFile, error) {
	f := localFile{Projects: map[string]LocalProject{}}
	b, err := os.ReadFile(LocalPath())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("parse %s: %w", LocalPath(), err)
	}
	if f.Projects == nil {
		f.Projects = map[string]LocalProject{}
	}
	return f, nil
}

// projectKey is the folder harness.json is in, absolute and with links resolved, so the same project
// is found from any working directory.
func projectKey(configPath string) string {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		abs = configPath
	}
	dir := filepath.Dir(abs)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return dir
}

// LocalFor returns this project's local remotes (zero when there are none).
func LocalFor(configPath string) (LocalProject, error) {
	f, err := readLocal()
	return f.Projects[projectKey(configPath)], err
}

// SaveLocal replaces this project's local remotes, writing the file atomically with 0600 permissions.
// An empty project entry is removed.
func SaveLocal(configPath string, p LocalProject) error {
	for _, r := range []*Remote{p.Store, p.Planner} {
		if r == nil {
			continue
		}
		if err := CheckURL("url", r.URL); err != nil {
			return err
		}
		if !validProject(r.Project) {
			return fmt.Errorf("project must be 1 to 64 letters, digits, dots, dashes or underscores")
		}
		if _, err := SendEvery(r.Every); err != nil {
			return err
		}
	}
	if r := p.Store; r != nil && (strings.HasPrefix(r.Token, "hsu_") || strings.HasPrefix(r.Token, "hs1_")) {
		return fmt.Errorf("that is a planner sync token or your secret, not a store token: leave the store token blank and it is made from your secret")
	}
	if r := p.Planner; r != nil && strings.HasPrefix(r.Token, "hs1_") {
		return fmt.Errorf("that is your secret, not a planner sync token (hsu_…): never paste the secret into a token field")
	}
	f, err := readLocal()
	if err != nil {
		return err
	}
	k := projectKey(configPath)
	if p.Store == nil && p.Planner == nil {
		delete(f.Projects, k)
	} else {
		f.Projects[k] = p
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	path := LocalPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".remotes-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func validProject(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// Raw reads harness.json's own store and planner blocks, without the local file over them.
func Raw(configPath string) (*Config, error) {
	b, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	var c Config
	return &c, json.Unmarshal(b, &c)
}

// applyLocal puts the local remotes over harness.json's, and records where each came from.
func (c *Config) applyLocal(configPath string) error {
	lp, err := LocalFor(configPath)
	if err != nil {
		return err
	}
	if c.Store != nil {
		c.Store.Source = "harness.json"
	}
	if c.Planner != nil {
		c.Planner.Source = "harness.json"
	}
	if r := lp.Store; r != nil {
		c.Store = &Store{URL: r.URL, Project: r.Project, Token: r.Token, Bypass: r.Bypass, Every: r.Every, Source: "local"}
	}
	if r := lp.Planner; r != nil {
		c.Planner = &Planner{URL: r.URL, Project: r.Project, Token: r.Token, Bypass: r.Bypass, Source: "local"}
	}
	// HARNESS_STORE_URL points this terminal's harness at another deployment of the same store (a
	// preview), keeping the project name; like HARNESS_PLANNER_URL for the planner.
	if u := os.Getenv("HARNESS_STORE_URL"); u != "" && c.Store != nil {
		c.Store.URL, c.Store.Source = u, "exported"
	}
	return nil
}
