// Package guard decides, before an agent tool call runs, whether it is allowed.
// It is the harness's enforcement plane: PostToolUse hooks only record what
// happened, this refuses what must not. It is pure and model-free; the rules
// are data (context/guardrails/guard.json, human-edit-only).
//
// shortcut: regex rules over tool input, plus a symlink-blind path check. A determined
// agent can still build a command the patterns miss; upgrade to parsing shell when evals show misses.
package guard

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	harnessctx "github.com/devex/harness/context"
)

// Rule is one pattern. Files, when set, limits it to matching paths.
type Rule struct {
	ID      string `json:"id"`
	Files   string `json:"files,omitempty"`
	Pattern string `json:"pattern"`
	Why     string `json:"why"`
}

// Rules is the guard.json document.
type Rules struct {
	Protected   []string `json:"protected"`
	SecretPaths []string `json:"secret_paths"`
	SecretAllow []string `json:"secret_allow"`
	TestFiles   string   `json:"test_files"`
	Assertion   string   `json:"assertion"`
	Tamper      []Rule   `json:"tamper"`
	Commands    []Rule   `json:"commands"`
}

// Input is the PreToolUse hook payload.
type Input struct {
	Tool    string         `json:"tool_name"`
	Cwd     string         `json:"cwd"`
	Session string         `json:"session_id"`
	Args    map[string]any `json:"tool_input"`
}

// Block is a refusal. Rule names the rule that fired.
type Block struct {
	Rule   string `json:"rule"`
	Why    string `json:"why"`
	Target string `json:"target"`
}

func (b Block) Message() string {
	return fmt.Sprintf("harness guard blocked this (%s): %s. Do not work around it; tell the human what you need and why.", b.Rule, b.Why)
}

type compiled struct {
	Rule
	files, re *regexp.Regexp
}

// Guard is a compiled rule set.
type Guard struct {
	rules       Rules
	protected   []string
	protectedRe []compiled // shell writes to a protected path
	secret      []*regexp.Regexp
	allow       []*regexp.Regexp
	test, assrt *regexp.Regexp
	tamper      []compiled
	commands    []compiled
	// Disk returns the current content of a file ("" if absent). Tests replace it.
	Disk func(path string) string
}

func compile(r Rule) (compiled, error) {
	c := compiled{Rule: r}
	var err error
	if r.Files != "" {
		if c.files, err = regexp.Compile(r.Files); err != nil {
			return c, fmt.Errorf("rule %s files: %w", r.ID, err)
		}
	}
	if c.re, err = regexp.Compile(r.Pattern); err != nil {
		return c, fmt.Errorf("rule %s pattern: %w", r.ID, err)
	}
	return c, nil
}

func compileAll(rs []*string, label string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, s := range rs {
		re, err := regexp.Compile(*s)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", label, *s, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func ptrs(ss []string) []*string {
	out := make([]*string, len(ss))
	for i := range ss {
		out[i] = &ss[i]
	}
	return out
}

// New compiles rules, failing on the first bad pattern.
func New(r Rules) (*Guard, error) {
	g := &Guard{rules: r, protected: r.Protected, Disk: readDisk}
	var err error
	if g.secret, err = compileAll(ptrs(r.SecretPaths), "secret_paths"); err != nil {
		return nil, err
	}
	if g.allow, err = compileAll(ptrs(r.SecretAllow), "secret_allow"); err != nil {
		return nil, err
	}
	if g.test, err = regexp.Compile(r.TestFiles); err != nil {
		return nil, fmt.Errorf("test_files: %w", err)
	}
	if g.assrt, err = regexp.Compile(r.Assertion); err != nil {
		return nil, fmt.Errorf("assertion: %w", err)
	}
	for _, t := range r.Tamper {
		c, err := compile(t)
		if err != nil {
			return nil, err
		}
		g.tamper = append(g.tamper, c)
	}
	for _, t := range r.Commands {
		c, err := compile(t)
		if err != nil {
			return nil, err
		}
		g.commands = append(g.commands, c)
	}
	for _, p := range r.Protected {
		q := regexp.QuoteMeta(p)
		for _, pat := range []string{
			`>>?\s*["']?\S*` + q,
			`\b(rm|mv|cp|tee|truncate|dd|chmod|ln)\b[^;&|]*` + q,
			`\bsed\s+-\S*i\S*[^;&|]*` + q,
		} {
			g.protectedRe = append(g.protectedRe, compiled{Rule: Rule{ID: "protected-file", Why: "edits " + p + ", which only a human may change"}, re: regexp.MustCompile(pat)})
		}
	}
	return g, nil
}

func readDisk(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// Default returns the guard built into the binary.
func Default() *Guard {
	g, err := fromJSON(mustEmbedded())
	if err != nil {
		panic("embedded guard rules are invalid: " + err.Error())
	}
	return g
}

func mustEmbedded() []byte {
	b, err := harnessctx.FS.ReadFile("guardrails/guard.json")
	if err != nil {
		panic(err)
	}
	return b
}

func fromJSON(b []byte) (*Guard, error) {
	var r Rules
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return New(r)
}

// Load reads <root>/context/guardrails/guard.json, or the built-in rules when
// the project has none. A broken project file falls back to the built-in rules
// and is reported, so a typo never leaves the agent unguarded.
func Load(root string) (*Guard, error) {
	b, err := os.ReadFile(filepath.Join(root, "context", "guardrails", "guard.json"))
	if err != nil {
		return Default(), nil
	}
	g, err := fromJSON(b)
	if err != nil {
		return Default(), fmt.Errorf("context/guardrails/guard.json: %w (using built-in rules)", err)
	}
	return g, nil
}

// IsTestFile reports whether path is a test file by the rule set.
func (g *Guard) IsTestFile(path string) bool { return g.test.MatchString(filepath.ToSlash(path)) }

func (g *Guard) isSecret(path string) bool {
	p := filepath.ToSlash(path)
	for _, a := range g.allow {
		if a.MatchString(p) {
			return false
		}
	}
	for _, s := range g.secret {
		if s.MatchString(p) {
			return true
		}
	}
	return false
}

func (g *Guard) isProtected(rel string) bool {
	for _, p := range g.protected {
		if rel == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(rel, p)) {
			return true
		}
	}
	return false
}

// rel makes p relative to root, or returns it cleaned when it lies outside.
func rel(root, p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	r, err := filepath.Rel(root, filepath.Clean(p))
	if err != nil || r == ".." || strings.HasPrefix(r, "../") {
		return filepath.ToSlash(filepath.Clean(p))
	}
	return filepath.ToSlash(r)
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// Check returns the reason a tool call must not run, or nil.
func (g *Guard) Check(root string, in Input) *Block {
	in = Normalize(in)
	switch in.Tool {
	case "bash":
		return g.checkCommand(str(in.Args, "command"))
	case "read", "grep", "glob", "notebookread":
		for _, k := range []string{"file_path", "path", "notebook_path", "pattern", "glob"} {
			if p := str(in.Args, k); p != "" && g.isSecret(rel(root, p)) {
				return &Block{"secret-path", "key material and credentials are not for the agent to read", p}
			}
		}
	case "edit", "write", "multiedit", "notebookedit":
		return g.checkEdit(root, in)
	case "apply_patch":
		return g.checkPatch(root, in)
	}
	return nil
}

func (g *Guard) checkCommand(cmd string) *Block {
	for _, r := range append(append([]compiled{}, g.commands...), g.protectedRe...) {
		if r.re.MatchString(cmd) {
			return &Block{r.ID, r.Why, truncate(cmd, 200)}
		}
	}
	return nil
}

type edit struct{ old, new string }

func (g *Guard) edits(path string, in Input) []edit {
	a := in.Args
	switch strings.ToLower(in.Tool) {
	case "write":
		return []edit{{g.Disk(path), str(a, "content")}}
	case "notebookedit":
		return []edit{{"", str(a, "new_source")}}
	case "multiedit":
		var out []edit
		if list, ok := a["edits"].([]any); ok {
			for _, e := range list {
				if m, ok := e.(map[string]any); ok {
					out = append(out, edit{str(m, "old_string"), str(m, "new_string")})
				}
			}
		}
		return out
	}
	return []edit{{str(a, "old_string"), str(a, "new_string")}}
}

func (g *Guard) checkEdit(root string, in Input) *Block {
	target := str(in.Args, "file_path")
	if target == "" {
		target = str(in.Args, "notebook_path")
	}
	if target == "" {
		return nil
	}
	abs := target
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, target)
	}
	return g.checkFile(root, target, g.edits(abs, in))
}

// checkFile applies the file rules to the edits one tool call makes to target.
func (g *Guard) checkFile(root, target string, edits []edit) *Block {
	r := rel(root, target)
	if g.isProtected(r) {
		return &Block{"protected-file", "this file is a human decision and the agent may not change it", target}
	}
	if g.isSecret(r) {
		return &Block{"secret-path", "key material and credentials are not for the agent to write", target}
	}
	isTest := g.IsTestFile(r)
	for _, e := range edits {
		added := addedLines(e.old, e.new)
		for _, t := range g.tamper {
			if (t.files == nil || t.files.MatchString(r)) && t.re.MatchString(added) {
				return &Block{t.ID, t.Why, target}
			}
		}
		if isTest {
			if lost := len(g.assrt.FindAllString(e.old, -1)) - len(g.assrt.FindAllString(e.new, -1)); lost > 0 {
				return &Block{"weakened-test", fmt.Sprintf("removes %d assertion(s) from a test; a failing test is fixed in the code, not the test", lost), target}
			}
		}
	}
	return nil
}

// addedLines is the lines of new that old does not already have, so an edit
// next to an existing suppression is not blamed for it.
func addedLines(old, new string) string {
	have := map[string]int{}
	for _, l := range strings.Split(old, "\n") {
		have[l]++
	}
	var out []string
	for _, l := range strings.Split(new, "\n") {
		if have[l] > 0 {
			have[l]--
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
