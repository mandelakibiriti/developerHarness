// Package qe is the quality view: tests proposed before the code exists, and what
// running the project's tests says as it gets built. Proposals are plain markdown
// in standards/tests/; results come from `go test -json` and are never trusted
// from the agent's own words.
package qe

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Proposal is a test someone wants, before it is written. The ID is the Go test
// name it will have, which is how a later run is matched back to it.
type Proposal struct {
	ID     string `json:"id"`
	What   string `json:"what"`   // what the test checks, in plain words
	Covers string `json:"covers"` // the doc or outcome it protects
	Kind   string `json:"kind"`   // unit | integration | e2e
}

var idRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,79}$`)

func dir(root string) string { return filepath.Join(root, "standards", "tests") }

// Save writes a proposal; an existing one is never replaced.
func Save(root string, p Proposal) error {
	if !idRE.MatchString(p.ID) {
		return fmt.Errorf("bad test id %q: letters, digits and _ only", p.ID)
	}
	if strings.TrimSpace(p.What) == "" {
		return errors.New("a proposed test needs a description")
	}
	if err := os.MkdirAll(dir(root), 0o755); err != nil {
		return err
	}
	var head strings.Builder
	if p.Covers != "" {
		head.WriteString("covers: " + oneLine(p.Covers) + "\n")
	}
	if p.Kind != "" {
		head.WriteString("kind: " + oneLine(p.Kind) + "\n")
	}
	var b strings.Builder
	if head.Len() > 0 {
		b.WriteString("---\n" + head.String() + "---\n\n")
	}
	b.WriteString(strings.TrimSpace(p.What) + "\n")
	f, err := os.OpenFile(filepath.Join(dir(root), p.ID+".md"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(b.String())
	return err
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// LoadProposals reads standards/tests/*.md, sorted by id. A missing folder is none.
func LoadProposals(root string) ([]Proposal, error) {
	files, err := filepath.Glob(filepath.Join(dir(root), "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	out := []Proposal{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		id := strings.TrimSuffix(filepath.Base(f), ".md")
		if !idRE.MatchString(id) {
			continue
		}
		p := Proposal{ID: id}
		body := string(raw)
		if rest, ok := strings.CutPrefix(body, "---\n"); ok {
			head, after, found := strings.Cut(rest, "\n---\n")
			if empty, ok := strings.CutPrefix(rest, "---\n"); ok { // a header with nothing in it
				body = empty
			} else if found {
				for _, l := range strings.Split(head, "\n") {
					k, v, _ := strings.Cut(l, ":")
					switch strings.TrimSpace(k) {
					case "covers":
						p.Covers = strings.TrimSpace(v)
					case "kind":
						p.Kind = strings.TrimSpace(v)
					}
				}
				body = after
			}
		}
		p.What = strings.TrimSpace(body)
		out = append(out, p)
	}
	return out, nil
}

func latestPath(root string) string { return filepath.Join(root, ".harness", "qe", "latest.json") }

// WriteLatest keeps the last run's full test list; the event log only gets the counts.
func WriteLatest(root string, r Result) error {
	if err := os.MkdirAll(filepath.Dir(latestPath(root)), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(latestPath(root), b, 0o644)
}

// ReadLatest returns the last run, or false when there has not been one.
func ReadLatest(root string) (Result, bool) {
	b, err := os.ReadFile(latestPath(root))
	if err != nil {
		return Result{}, false
	}
	var r Result
	if json.Unmarshal(b, &r) != nil {
		return Result{}, false
	}
	return r, true
}

// Point is the part of a run that goes in the event log: enough to draw progress.
func (r Result) Point() map[string]any {
	return map[string]any{"total": r.Total, "passed": r.Passed, "failed": r.Failed,
		"skipped": r.Skipped, "coverage": r.Coverage, "modules": r.Modules}
}
