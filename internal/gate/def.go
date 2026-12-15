package gate

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Dir holds a project's gates, one markdown file each. The status is in the file
// name: <id>.md is approved and runs, <id>.proposed.md waits for a human.
const Dir = "standards/gates"

const (
	approvedExt = ".md"
	proposedExt = ".proposed.md"

	defaultTimeout = 10 * time.Minute
)

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Def is one gate: a shell command whose exit code is the verdict, and what its
// verdict depends on.
type Def struct {
	ID        string
	Command   string        // run with `sh -c` in Cwd
	Cwd       string        // relative to the project root; default the root
	Inputs    []string      // git globs the verdict depends on; empty = every file
	Toolchain string        // command whose output joins the key, e.g. `go version`
	Cache     bool          // false for checks that read the network or are flaky
	Timeout   time.Duration // verdict is unknown after this
	Why       string        // markdown body: the outcome this gate protects
}

// ValidID reports whether id is safe to use as a gate file name.
func ValidID(id string) bool { return idRe.MatchString(id) }

// Parse reads a gate file: `key: value` lines between --- fences, then markdown.
// An unknown key is an error, so a typo cannot silently weaken a gate.
func Parse(id, text string) (Def, error) {
	d := Def{ID: id, Cache: true, Timeout: defaultTimeout}
	if !ValidID(id) {
		return d, fmt.Errorf("gate id %q: use lowercase letters, digits and dashes", id)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	head, body, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---")
	if !ok || !strings.HasPrefix(text, "---\n") {
		return d, fmt.Errorf("gate %s: must start with a --- block", id)
	}
	d.Why = strings.TrimSpace(body)
	sc := bufio.NewScanner(strings.NewReader(head))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return d, fmt.Errorf("gate %s: %q is not `key: value`", id, line)
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "command":
			d.Command = v
		case "cwd":
			if !filepath.IsLocal(v) {
				return d, fmt.Errorf("gate %s: cwd %q must stay inside the project", id, v)
			}
			d.Cwd = v
		case "inputs":
			for _, g := range strings.Split(v, ",") {
				if g = strings.TrimSpace(g); g != "" {
					d.Inputs = append(d.Inputs, g)
				}
			}
		case "toolchain":
			d.Toolchain = v
		case "cache":
			if v != "true" && v != "false" {
				return d, fmt.Errorf("gate %s: cache must be true or false", id)
			}
			d.Cache = v == "true"
		case "timeout":
			t, err := time.ParseDuration(v)
			if err != nil || t <= 0 {
				return d, fmt.Errorf("gate %s: timeout %q is not a duration like 10m", id, v)
			}
			d.Timeout = t
		default:
			return d, fmt.Errorf("gate %s: unknown key %q", id, strings.TrimSpace(k))
		}
	}
	if d.Command == "" {
		return d, fmt.Errorf("gate %s: no command", id)
	}
	return d, nil
}

// Markdown renders d as a gate file; Parse reads it back.
func (d Def) Markdown() string {
	var b strings.Builder
	line := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	b.WriteString("---\n")
	line("command", d.Command)
	line("cwd", d.Cwd)
	line("inputs", strings.Join(d.Inputs, ", "))
	line("toolchain", d.Toolchain)
	if !d.Cache {
		line("cache", "false")
	}
	if d.Timeout != 0 && d.Timeout != defaultTimeout {
		line("timeout", d.Timeout.String())
	}
	b.WriteString("---\n")
	if d.Why != "" {
		b.WriteString("\n" + d.Why + "\n")
	}
	return b.String()
}

// Sum identifies what the gate checks. The prose is left out: rewording it does
// not change the verdict.
func (d Def) Sum() string {
	j, _ := json.Marshal([]any{d.Command, d.Cwd, d.Inputs, d.Toolchain})
	s := sha256.Sum256(j)
	return hex.EncodeToString(s[:8])
}

func file(root, id, ext string) string {
	return filepath.Join(root, filepath.FromSlash(Dir), id+ext)
}

// List returns the approved or the proposed gates, sorted by id. One unreadable
// file is an error: a gate that silently drops out is a gate nobody runs.
func List(root string, proposed bool) ([]Def, error) {
	ents, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(Dir)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Def
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, approvedExt) || strings.HasSuffix(n, proposedExt) != proposed {
			continue
		}
		ext := approvedExt
		if proposed {
			ext = proposedExt
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(Dir), n))
		if err != nil {
			return nil, err
		}
		d, err := Parse(strings.TrimSuffix(n, ext), string(b))
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Propose writes d for a human to approve. It never touches the approved gate,
// and reports false when that gate already says the same thing.
func Propose(root string, d Def) (bool, error) {
	if strings.ContainsAny(d.Command+d.Cwd+d.Toolchain+strings.Join(d.Inputs, ""), "\r\n") {
		return false, fmt.Errorf("gate %s: values must be single-line", d.ID) // a newline would add or replace a key
	}
	md := d.Markdown()
	if _, err := Parse(d.ID, md); err != nil {
		return false, err
	}
	if cur, err := os.ReadFile(file(root, d.ID, approvedExt)); err == nil && string(cur) == md {
		return false, nil
	}
	p := file(root, d.ID, proposedExt)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(p, []byte(md), 0o644)
}

// Approve makes the proposal the gate that runs. The caller must have asked a human.
func Approve(root, id string) error {
	if !ValidID(id) {
		return fmt.Errorf("bad gate id %q", id)
	}
	return os.Rename(file(root, id, proposedExt), file(root, id, approvedExt))
}
