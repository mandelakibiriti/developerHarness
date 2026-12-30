// Package scaffold initialises a harness instance in a project folder and keeps
// a registry of instances, so one developer can run several side by side.
package scaffold

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	harnessassets "github.com/devex/harness"
	"github.com/devex/harness/internal/proc"
)

// Instance ports step by ten so they never land on the tool ports (4401-4404).
const (
	firstPort = 4400
	portStep  = 10
	lastPort  = 4990
)

// Project is one registered harness instance.
type Project struct {
	Path string `json:"path"`
	Port int    `json:"port"`
}

// Running reports whether the project's harness process is alive.
func (p Project) Running() bool {
	b, err := os.ReadFile(filepath.Join(p.Path, ".harness", "harness.pid"))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	return err == nil && pid > 0 && proc.Alive(pid)
}

// Home is where the registry lives (HARNESS_HOME overrides ~/.harness).
func Home() (string, error) {
	if h := os.Getenv("HARNESS_HOME"); h != "" {
		return h, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".harness"), nil
}

// Projects lists registered instances whose harness.json still exists.
func Projects() ([]Project, error) {
	home, err := Home()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(home, "projects.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all, live []Project
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("parse project registry: %w", err)
	}
	for _, p := range all {
		if _, err := os.Stat(filepath.Join(p.Path, "harness.json")); err == nil {
			live = append(live, p)
		}
	}
	return live, nil
}

func register(p Project) error {
	home, err := Home()
	if err != nil {
		return err
	}
	list, err := Projects()
	if err != nil {
		return err
	}
	out := []Project{p}
	for _, q := range list {
		if q.Path != p.Path {
			out = append(out, q)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(home, "projects.json"), append(b, '\n'), 0o600)
}

// freePort picks a port no other project claims and nothing is listening on.
func freePort(taken map[int]bool) (int, error) {
	for p := firstPort; p <= lastPort; p += portStep {
		if taken[p] {
			continue
		}
		if ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p)); err == nil {
			ln.Close()
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free port between %d and %d; pass --port", firstPort, lastPort)
}

// rulesFor picks rule packs from the languages the project already has.
func rulesFor(dir string) []string {
	has := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	rules := []string{}
	for _, r := range []struct{ marker, pack string }{
		{"go.mod", "rules/go.md"}, {"tsconfig.json", "rules/typescript.md"}, {"package.json", "rules/web.md"},
		{"pyproject.toml", "rules/python.md"}, {"requirements.txt", "rules/python.md"}, {"Cargo.toml", "rules/rust.md"},
	} {
		if has(r.marker) && !contains(rules, r.pack) {
			rules = append(rules, r.pack)
		}
	}
	return append(rules, "rules/api-design.md", "rules/architecture.md")
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// opencodeGuard is opencode's side of `harness guard`: it has plugins, not stdin hooks,
// so this hands each tool call to the same binary and throws when it refuses (exit 2).
// A missing binary lets the call through, as the Claude Code hook does.
const opencodeGuard = `import { spawnSync } from "node:child_process"

export const HarnessGuard = async ({ directory }) => ({
  "tool.execute.before": async (input, output) => {
    const r = spawnSync("harness", ["guard"], {
      encoding: "utf8",
      input: JSON.stringify({ tool_name: input.tool, tool_input: output.args, cwd: directory, session_id: input.sessionID }),
    })
    if (!r.error && r.status === 2) throw new Error(r.stderr.trim())
  },
})
`

const claudeSettings = `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Edit|Write|MultiEdit|NotebookEdit|Bash|Read|Grep|Glob",
        "hooks": [
          {
            "type": "command",
            "command": "harness guard"
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "Edit|Write|Bash",
        "hooks": [
          {
            "type": "command",
            "command": "jq -c '{t:(now|todate), ev:.hook_event_name, session:.session_id, tool:.tool_name} + (if $ENV.HARNESS_RUN then {data:{run:$ENV.HARNESS_RUN}} else {} end)' >> \"${CLAUDE_PROJECT_DIR:-.}/.harness/events.jsonl\""
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "jq -c '{t:(now|todate), ev:\"stop\", session:.session_id} + (if $ENV.HARNESS_RUN then {data:{run:$ENV.HARNESS_RUN}} else {} end)' >> \"${CLAUDE_PROJECT_DIR:-.}/.harness/events.jsonl\""
          }
        ]
      }
    ]
  }
}
`

const mcpConfig = `{
  "mcpServers": {
    "harness": { "command": "harness", "args": ["mcp"] }
  }
}
`

// Result says what Init did.
type Result struct {
	Dir     string
	Port    int
	Written []string
	Kept    []string // existed already and were left untouched
}

// Init writes a harness instance into dir without overwriting anything, ignores
// .harness/ in git (it holds API keys and logs) and registers the project.
func Init(dir string, port int) (Result, error) {
	var res Result
	dir, err := filepath.Abs(dir)
	if err != nil {
		return res, err
	}
	if home, err := os.UserHomeDir(); err == nil && dir == home {
		return res, fmt.Errorf("refusing to initialise your home folder; run this inside a project folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "harness.json")); err == nil {
		return res, fmt.Errorf("%s already has a harness.json", dir)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".harness"), 0o700); err != nil {
		return res, err
	}
	res.Dir = dir

	// ignore .harness/ before anything secret can land in it
	if err := ignore(filepath.Join(dir, ".gitignore"), ".harness/"); err != nil {
		return res, err
	}

	var fresh []string // outermost new path of each file written: what git should ignore
	put := func(rel string, data []byte) error {
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if ig := newPath(dir, rel); ig != "" && !covered(fresh, ig) {
			fresh = append(fresh, ig)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if os.IsExist(err) {
			res.Kept = append(res.Kept, rel)
			return nil
		}
		if err != nil {
			return err
		}
		defer f.Close()
		res.Written = append(res.Written, rel)
		_, err = f.Write(data)
		return err
	}

	err = fs.WalkDir(harnessassets.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == "harness.example.json" {
			return err
		}
		b, err := harnessassets.FS.ReadFile(p)
		if err != nil {
			return err
		}
		return put(p, b)
	})
	if err != nil {
		return res, err
	}
	if err := put(".claude/settings.json", []byte(claudeSettings)); err != nil {
		return res, err
	}
	if err := put(".opencode/plugins/harness-guard.js", []byte(opencodeGuard)); err != nil {
		return res, err
	}
	if err := put(".mcp.json", []byte(mcpConfig)); err != nil {
		return res, err
	}

	others, err := Projects()
	if err != nil {
		return res, err
	}
	if port == 0 {
		taken := map[int]bool{}
		for _, p := range others {
			taken[p.Port] = true
		}
		if port, err = freePort(taken); err != nil {
			return res, err
		}
	}
	res.Port = port

	// harness.json goes last: its presence means the instance is complete.
	tmpl, err := harnessassets.FS.ReadFile("harness.example.json")
	if err != nil {
		return res, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(tmpl, &cfg); err != nil {
		return res, err
	}
	// where backups and sessions go is each install's own, kept in its local remotes file: a new
	// project never starts pointed at someone else's store or planner
	delete(cfg, "store")
	delete(cfg, "planner")
	cfg["listen"] = "127.0.0.1:" + strconv.Itoa(port)
	cfg["rules"] = rulesFor(dir)
	cfg["level"], cfg["profile"] = "beginner", "core"
	cfg["project"] = map[string]any{"root": ".", "app_ports": []int{8080}}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return res, err
	}
	if err := put("harness.json", append(b, '\n')); err != nil {
		return res, err
	}
	// Everything the harness generated, plus its own checkout and the folders it
	// fills later, stays out of the project's git history. docs/ is the user's.
	later := []string{"floorplan/", "graphify-out/"}
	if clone := harnessClone(dir); clone != "" {
		later = append(later, clone+"/")
	}
	for _, line := range append(fresh, later...) {
		if err := ignore(filepath.Join(dir, ".gitignore"), line); err != nil {
			return res, err
		}
	}

	return res, register(Project{Path: dir, Port: port})
}

func ignore(path, line string) error {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == line {
			return nil
		}
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	return os.WriteFile(path, append(b, []byte(line+"\n")...), 0o644)
}

// covered reports whether ig is already ignored by a folder in have.
func covered(have []string, ig string) bool {
	for _, h := range have {
		if h == ig || (strings.HasSuffix(h, "/") && strings.HasPrefix(ig, h)) {
			return true
		}
	}
	return false
}

// newPath returns the outermost part of rel that does not exist yet ("tracks/",
// ".claude/skills/x/", or "harness.json"), or "" when the file already exists.
func newPath(dir, rel string) string {
	segs := strings.Split(rel, "/")
	for i := range segs {
		if _, err := os.Lstat(filepath.Join(dir, filepath.Join(segs[:i+1]...))); err == nil {
			continue
		}
		out := strings.Join(segs[:i+1], "/")
		if i < len(segs)-1 {
			out += "/"
		}
		return out
	}
	return ""
}

// harnessClone names a folder inside dir that holds a checkout of the harness
// itself (a go.mod for this module plus cmd/harness), or "".
func harnessClone(dir string) string {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		mod, err := os.ReadFile(filepath.Join(dir, e.Name(), "go.mod"))
		if err != nil || !strings.Contains(string(mod), "module github.com/devex/harness") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "cmd", "harness")); err == nil {
			return e.Name()
		}
	}
	return ""
}

// AddMissingSkills writes the harness skills a project initialised by an older
// version does not have. Existing files are left alone.
func AddMissingSkills(dir string) ([]string, error) {
	var added []string
	err := fs.WalkDir(harnessassets.FS, ".claude/skills", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			return err
		}
		b, err := harnessassets.FS.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		added = append(added, p)
		return os.WriteFile(dst, b, 0o644)
	})
	return added, err
}

func settingsPath(dir string) string { return filepath.Join(dir, ".claude", "settings.json") }

// HasGuardHook reports whether Claude Code calls `harness guard` in this project.
func HasGuardHook(dir string) bool {
	b, err := os.ReadFile(settingsPath(dir))
	return err == nil && strings.Contains(string(b), "harness guard")
}

// AddGuardHook appends the guard to the project's PreToolUse hooks, keeping every
// other setting.
func AddGuardHook(dir string) error {
	var ours, m map[string]any
	if err := json.Unmarshal([]byte(claudeSettings), &ours); err != nil {
		return err
	}
	b, err := os.ReadFile(settingsPath(dir))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err != nil {
		b = []byte("{}")
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf(".claude/settings.json: %w", err)
	}
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	pre, _ := hooks["PreToolUse"].([]any)
	hooks["PreToolUse"] = append(pre, ours["hooks"].(map[string]any)["PreToolUse"].([]any)...)
	m["hooks"] = hooks
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath(dir)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(settingsPath(dir), append(out, '\n'), 0o644)
}
