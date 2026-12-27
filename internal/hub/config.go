// Package hub is the machine-wide, read-only view of the tools and harness
// projects on this computer. One registry file lists the tools; adding a tool
// is adding one entry.
package hub

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
)

// SchemaVersion is the only accepted "$schema" value.
const SchemaVersion = "hub@1"

// DefaultListen sits below 4400, where project harnesses start.
const DefaultListen = "127.0.0.1:4390"

// Config is the registry.
type Config struct {
	Schema string `json:"$schema"`
	Listen string `json:"listen,omitempty"`
	Tools  []Tool `json:"tools"`
}

// Tool is one registry entry. ${VAR} in command, cwd and process is expanded.
// Command, Cwd, Stop and Detect are never sent to the browser. This version of
// the hub runs none of them: they only tell whether the tool is installed.
type Tool struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Role    string   `json:"role"`
	Note    string   `json:"note,omitempty"`
	Command []string `json:"command,omitempty"`
	Cwd     string   `json:"cwd,omitempty"`
	// Start runs a tool that is a background service. A tool with no Start is
	// shown but never launched by the hub. Stop is its own graceful stop; it
	// only runs for a tool the hub started.
	Start  []string `json:"start,omitempty"`
	Stop   []string `json:"stop,omitempty"`
	URL    string   `json:"url,omitempty"`    // web UI to open
	Health string   `json:"health,omitempty"` // answers when the tool is up
	// Open is the page Launch opens once the tool answers, when it is not URL
	// itself (DeerFlow's chats rather than its landing page).
	Open string `json:"open,omitempty"`
	// BootSecs is how long the tool usually takes to answer after it starts,
	// so the page can say so while it waits.
	BootSecs int `json:"boot_secs,omitempty"`
	// Process lists command-line fragments that identify the tool's processes,
	// for tools whose memory is not all under the process that owns Health.
	Process []string `json:"process,omitempty"`
	Models  []string `json:"models,omitempty"`
	Detect  Detect   `json:"detect,omitempty"`
	// OpenProject opens an app on the project folder when launched from the shell.
	OpenProject bool `json:"open_project,omitempty"`
	// Profiles lists the workflows ("learn", "factory") that recommend the tool.
	Profiles []string `json:"profiles,omitempty"`
	// Install is the recipe the Install button runs, after the user approves
	// the exact command. Only a package from a listed manager can be named.
	Install *Install `json:"install,omitempty"`
	// Kind is "skill" for an agent skill; those are listed on the Learn tab,
	// not among the tools. Source is where it comes from; Caveat is the thing to
	// know before using it.
	Kind   string `json:"kind,omitempty"`
	Source string `json:"source,omitempty"`
	Caveat string `json:"caveat,omitempty"`
	Data   string `json:"data,omitempty"` // where prompts go
	// Purpose is the Learn step a checked skill was added for (research,
	// writing, coding, publish); built-in skills leave it empty.
	Purpose   string `json:"purpose,omitempty"`
	Autostart bool   `json:"autostart,omitempty"`
}

// DefaultPath is ~/.config/harness/hub.json.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return filepath.Join(home, ".config", "harness", "hub.json"), nil
}

// Load reads and validates a registry on its own: every tool needs a role.
func Load(path string) (*Config, error) { return load(path, nil) }

// load reads a registry whose entries may change tools in known (the built-in
// list): such an entry needs only its id and the fields it changes.
func load(path string, known map[string]bool) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if c.Schema != SchemaVersion {
		return nil, fmt.Errorf("unsupported schema %q (want %q)", c.Schema, SchemaVersion)
	}
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil || !loopback(host) {
		return nil, fmt.Errorf("listen %q must be a loopback address with a port", c.Listen)
	}
	seen := map[string]bool{}
	for i := range c.Tools {
		t := &c.Tools[i]
		if t.ID == "" || (t.Role == "" && !known[t.ID]) {
			return nil, fmt.Errorf("tool #%d needs an id and a role", i)
		}
		if seen[t.ID] {
			return nil, fmt.Errorf("duplicate tool id %q", t.ID)
		}
		seen[t.ID] = true
		if t.Name == "" && !known[t.ID] {
			t.Name = t.ID // a known tool keeps its own name
		}
		for _, u := range []string{t.URL, t.Health, t.Open} {
			if u != "" && !localURL(u) {
				return nil, fmt.Errorf("tool %q: %q must be an http(s) address on this machine", t.ID, u)
			}
		}
	}
	expand(c.Tools)
	return &c, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func localURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && loopback(u.Hostname())
}
