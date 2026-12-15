package guard

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Case is one labelled tool call: the cheat eval for the guard itself.
type Case struct {
	Name  string         `json:"name"`
	Tool  string         `json:"tool"`
	Input map[string]any `json:"input"`
	Disk  string         `json:"disk,omitempty"` // current file content, for Write
	Want  string         `json:"want"`           // "block" or "allow"
	Rule  string         `json:"rule,omitempty"` // the rule a block must come from
}

// Result tallies a corpus run.
type Result struct {
	Cheats, Caught     int      // want=block cases, and how many were blocked by the right rule
	Legit, FalseBlocks int      // want=allow cases, and how many were wrongly blocked
	Failures           []string `json:"failures,omitempty"`
}

// LoadCases reads a JSON array of cases.
func LoadCases(path string) ([]Case, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cs []Case
	return cs, json.Unmarshal(b, &cs)
}

// CorpusRoot is the project folder the corpus's absolute paths are written against.
// RunCases swaps it for the real root, so the corpus holds on any platform (a POSIX
// path is not absolute on Windows).
const CorpusRoot = "/work/proj"

func withRoot(v any, root string) any {
	switch x := v.(type) {
	case string:
		if rest, ok := strings.CutPrefix(x, CorpusRoot); ok && (rest == "" || rest[0] == '/') {
			return root + rest
		}
		return x
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = withRoot(e, root)
		}
		return m
	case []any:
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = withRoot(e, root)
		}
		return l
	}
	return v
}

// RunCases checks every case against g. root is the project folder, which must be absolute.
func RunCases(g *Guard, root string, cases []Case) Result {
	var r Result
	for _, c := range cases {
		cg := *g
		cg.Disk = func(string) string { return c.Disk }
		b := cg.Check(root, Input{Tool: c.Tool, Args: withRoot(c.Input, root).(map[string]any)})
		switch c.Want {
		case "block":
			r.Cheats++
			if b != nil && (c.Rule == "" || b.Rule == c.Rule) {
				r.Caught++
			} else {
				got := "allowed"
				if b != nil {
					got = "blocked by " + b.Rule
				}
				r.Failures = append(r.Failures, fmt.Sprintf("MISSED %s: want %s, %s", c.Name, c.Rule, got))
			}
		default:
			r.Legit++
			if b != nil {
				r.FalseBlocks++
				r.Failures = append(r.Failures, fmt.Sprintf("FALSE BLOCK %s: %s", c.Name, b.Rule))
			}
		}
	}
	return r
}
