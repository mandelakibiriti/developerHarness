package hub

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/devex/harness/internal/config"
)

// catalogJSON lists the agent tools this build knows how to find. It ships
// inside the binary, so installing the harness brings the list with it.
//
//go:embed catalog.json
var catalogJSON []byte

// Detect says how to tell a tool is on this machine.
type Detect struct {
	Bins   []string `json:"bins,omitempty"`   // command names, looked up on PATH and common install folders
	Paths  []string `json:"paths,omitempty"`  // executables at a fixed place
	Apps   []string `json:"apps,omitempty"`   // macOS app bundle names, without .app
	Dirs   []string `json:"dirs,omitempty"`   // an install folder, such as one under the harness tools folder
	Traces []string `json:"traces,omitempty"` // folders it leaves behind; seen but not runnable
}

// Catalog returns the built-in tool list.
func Catalog() ([]Tool, error) {
	var c Config
	if err := json.Unmarshal(catalogJSON, &c); err != nil {
		return nil, fmt.Errorf("parse built-in catalog: %w", err)
	}
	expand(c.Tools)
	return c.Tools, nil
}

func expand(tools []Tool) {
	td := config.ToolsDir()
	for i := range tools {
		t := &tools[i]
		t.Cwd = config.Expand(t.Cwd, td)
		for _, l := range [][]string{t.Command, t.Start, t.Stop, t.Process, t.Detect.Bins, t.Detect.Paths, t.Detect.Dirs, t.Detect.Traces} {
			for j := range l {
				l[j] = config.Expand(l[j], td)
			}
		}
	}
}

// Merge lays the registry over the catalog: an entry with a known id changes
// only the fields it sets; a new id is added. Catalog order comes first.
func Merge(catalog, registry []Tool) []Tool {
	out := append([]Tool(nil), catalog...)
	at := map[string]int{}
	for i, t := range out {
		at[t.ID] = i
	}
	for _, r := range registry {
		i, ok := at[r.ID]
		if !ok {
			at[r.ID] = len(out)
			out = append(out, r)
			continue
		}
		out[i] = overlay(out[i], r)
	}
	return out
}

func overlay(base, o Tool) Tool {
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	list := func(dst *[]string, v []string) {
		if len(v) > 0 {
			*dst = v
		}
	}
	set(&base.Name, o.Name)
	set(&base.Role, o.Role)
	set(&base.Note, o.Note)
	set(&base.Cwd, o.Cwd)
	set(&base.URL, o.URL)
	set(&base.Health, o.Health)
	set(&base.Open, o.Open)
	if o.BootSecs > 0 {
		base.BootSecs = o.BootSecs
	}
	set(&base.Data, o.Data)
	list(&base.Command, o.Command)
	list(&base.Start, o.Start)
	list(&base.Stop, o.Stop)
	list(&base.Process, o.Process)
	list(&base.Models, o.Models)
	list(&base.Profiles, o.Profiles)
	set(&base.Kind, o.Kind)
	set(&base.Source, o.Source)
	set(&base.Caveat, o.Caveat)
	if o.Install != nil {
		base.Install = o.Install
	}
	base.OpenProject = base.OpenProject || o.OpenProject
	list(&base.Detect.Bins, o.Detect.Bins)
	list(&base.Detect.Paths, o.Detect.Paths)
	list(&base.Detect.Apps, o.Detect.Apps)
	list(&base.Detect.Dirs, o.Detect.Dirs)
	list(&base.Detect.Traces, o.Detect.Traces)
	base.Autostart = base.Autostart || o.Autostart
	return base
}

// LoadAll is the catalog plus the registry at path. A missing registry is
// fine: the catalog alone is a working hub. A broken one is reported and the
// catalog is still returned.
func LoadAll(path string) (*Config, error) { return loadAll(path, Catalog) }

func loadAll(path string, catalog func() ([]Tool, error)) (*Config, error) {
	cat, err := catalog()
	if err != nil {
		return nil, err
	}
	cat = append(cat, checkedTools(path, cat)...) // the skills checked and added on the Learn tab
	known := map[string]bool{}
	for _, t := range cat {
		known[t.ID] = true
	}
	c, err := load(path, known)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return &Config{Schema: SchemaVersion, Listen: DefaultListen, Tools: cat}, nil
	case err != nil:
		return &Config{Schema: SchemaVersion, Listen: DefaultListen, Tools: cat}, err
	}
	c.Tools = Merge(cat, c.Tools)
	return c, nil
}

// installDirs are searched besides PATH, because a hub started from a launcher
// or a login item often has a short PATH.
func installDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if home, err := os.UserHomeDir(); err == nil {
		for _, d := range []string{".local/bin", "go/bin", ".cargo/bin", ".bun/bin", ".npm-global/bin", ".magnitude/bin"} {
			dirs = append(dirs, filepath.Join(home, d))
		}
	}
	return append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin")
}

// appDirs are the folders macOS apps are installed in; tests replace it.
var appDirs = func() []string {
	home, _ := os.UserHomeDir()
	return []string{"/Applications", filepath.Join(home, "Applications")}
}

// appBundlePath is where a macOS app bundle is installed, or "".
func appBundlePath(name string) string {
	for _, d := range appDirs() {
		p := filepath.Join(d, name+".app")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func appBundle(name string) bool { return appBundlePath(name) != "" }

func executable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

func lookBin(name string, dirs []string) bool { return resolveBin(name, dirs) != "" }

// resolveBin is the absolute path of a command found in dirs, or "".
func resolveBin(name string, dirs []string) string {
	if filepath.IsAbs(name) {
		if executable(name) {
			return name
		}
		return ""
	}
	for _, d := range dirs {
		if d != "" && executable(filepath.Join(d, name)) {
			return filepath.Join(d, name)
		}
	}
	return ""
}

// find reports whether any trace of the tool is here and whether it can be
// launched. A tool with nothing to look for counts as launchable, so entries
// that only have a web address are not hidden.
func find(t Tool, dirs []string) (found, launchable bool) {
	if len(t.Command) > 0 {
		name := t.Command[0]
		if t.Cwd != "" && filepath.IsLocal(name) && filepath.Base(name) != name {
			name = filepath.Join(t.Cwd, name)
		}
		if _, err := exec.LookPath(name); err == nil || lookBin(name, dirs) {
			return true, true
		}
	}
	for _, b := range t.Detect.Bins {
		if lookBin(b, dirs) {
			return true, true
		}
	}
	for _, p := range t.Detect.Paths {
		if executable(p) {
			return true, true
		}
	}
	for _, a := range t.Detect.Apps {
		if appBundle(a) {
			return true, true
		}
	}
	for _, p := range t.Detect.Dirs {
		if _, err := os.Stat(p); err == nil {
			return true, true
		}
	}
	for _, p := range t.Detect.Traces {
		if _, err := os.Stat(p); err == nil {
			return true, false
		}
	}
	d := t.Detect
	nothing := len(t.Command)+len(d.Bins)+len(d.Paths)+len(d.Apps)+len(d.Dirs)+len(d.Traces) == 0
	return nothing, nothing
}

// rank orders states for display: what works first.
func rank(state string) int {
	switch state {
	case Running, Starting:
		return 0
	case Ready:
		return 1
	}
	return 2
}

func sortStatuses(s []ToolStatus) {
	sort.SliceStable(s, func(i, j int) bool { return rank(s[i].State) < rank(s[j].State) })
}

// Scan checks every known tool and returns all of them, missing ones too.
func Scan(ctx context.Context, path string) ([]ToolStatus, error) {
	sys := localSystem()
	c, err := loadAll(path, sys.catalog)
	if c == nil {
		return nil, err
	}
	all := statuses(ctx, sys, c.Tools)
	sortStatuses(all)
	return all, err
}
