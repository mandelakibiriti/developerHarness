package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/devex/harness/internal/config"
	"github.com/devex/harness/internal/gate"
	"github.com/devex/harness/internal/scaffold"
	"github.com/devex/harness/internal/storesync"
)

const briefPath = "docs/project-brief.md"

const rulesStub = `# Project rules

Rules that hold only for this project. Same shape as the packs in rules/; the id is
what a review cites. Agents may draft here; the team reviews it like any other change.

<!-- Example:
### PRJ-1  short title
Rule:     One sentence that can be checked.
Prevents: What goes wrong without it.
Detect:   The gate or review step that catches a violation.
-->
`

type gateFlags []gate.Def

func (g *gateFlags) String() string { return "" }
func (g *gateFlags) Set(s string) error {
	d, err := parseGateFlag(s)
	if err == nil {
		*g = append(*g, d)
	}
	return err
}

func parseGateFlag(s string) (gate.Def, error) {
	id, cmd, ok := strings.Cut(s, "=")
	id, cmd = strings.TrimSpace(id), strings.TrimSpace(cmd)
	if !ok || !gate.ValidID(id) || cmd == "" {
		return gate.Def{}, fmt.Errorf("want id=command, e.g. e2e=npm run e2e")
	}
	return gate.Def{ID: id, Command: cmd, Cache: true, Why: "Named by the project owner during setup."}, nil
}

type setupFlags struct {
	scope, outcomes, store, project string
	gates                           gateFlags
}

func (s *setupFlags) register(f *flag.FlagSet) {
	f.StringVar(&s.scope, "scope", "", "what this project is (skips the question)")
	f.StringVar(&s.outcomes, "outcomes", "", "key outcomes, separated by ;")
	f.Var(&s.gates, "gate", "a check that must pass, as id=command (repeatable)")
	f.StringVar(&s.store, "store", "", "URL of your standards store (default: none, nothing leaves this machine)")
	f.StringVar(&s.project, "project", "", "project name in the store (default: the folder name)")
}

func cmdSetup(args []string) {
	f := flag.NewFlagSet("setup", flag.ExitOnError)
	var s setupFlags
	s.register(f)
	configPath := f.String("config", "harness.json", "path to harness.json")
	f.Parse(args)
	_, root, cfgPath := gateProject(*configPath)
	setup(root, cfgPath, s)
}

// setup turns the project's scope into standards: a brief the agents read, its own
// rule pack, and proposed gates. At a terminal it asks; otherwise it uses the flags
// and leaves every gate as a proposal. It never overwrites a brief or a rule pack.
func setup(root, cfgPath string, s setupFlags) {
	in := bufio.NewReader(os.Stdin)
	tty := isTerminal()

	added, err := scaffold.AddMissingSkills(root)
	fatal(err)
	for _, a := range added {
		fmt.Println("added", a)
	}
	if !scaffold.HasGuardHook(root) {
		if tty {
			a := ask(in, "Let `harness guard` check every agent tool call (adds a hook to .claude/settings.json)? [y/N]")
			if strings.EqualFold(a, "y") || strings.EqualFold(a, "yes") {
				fatal(scaffold.AddGuardHook(root))
			}
		}
		if !scaffold.HasGuardHook(root) {
			fmt.Println("note: the guard hook is not in .claude/settings.json, so agents are not stopped from editing gates")
		}
	}

	brief := filepath.Join(root, filepath.FromSlash(briefPath))
	docs := projectDocs(root)
	if _, err := os.Stat(brief); os.IsNotExist(err) {
		if len(docs) > 0 {
			fmt.Printf("found %d document(s) in docs/: using them as the project's scope\n", len(docs))
		} else if tty {
			if s.scope == "" {
				s.scope = ask(in, "What are you building, and for whom?")
			}
			if s.outcomes == "" {
				s.outcomes = ask(in, "Key outcomes that mean it works (separate with ;):")
			}
		}
		if s.scope != "" || s.outcomes != "" || len(docs) > 0 {
			fatal(os.MkdirAll(filepath.Dir(brief), 0o755))
			fatal(os.WriteFile(brief, []byte(briefText(s.scope, s.outcomes, docs)), 0o644))
			fmt.Println("wrote", briefPath)
		} else {
			fmt.Println("no scope given: add documents to docs/, or run `harness setup` in a terminal")
		}
	}

	rules := filepath.Join(root, filepath.FromSlash(storesync.ProjectRules))
	if _, err := os.Stat(rules); os.IsNotExist(err) {
		fatal(os.MkdirAll(filepath.Dir(rules), 0o755))
		fatal(os.WriteFile(rules, []byte(rulesStub), 0o644))
	}

	defs := append(gate.Detect(root), s.gates...)
	if tty {
		for _, d := range defs {
			fmt.Printf("  gate %s: %s\n", d.ID, d.Command)
		}
		for {
			a := ask(in, "Another check that must pass, as id=command (Enter when done):")
			if a == "" {
				break
			}
			d, err := parseGateFlag(a)
			if err != nil {
				fmt.Println(" ", err)
				continue
			}
			defs = append(defs, d)
		}
	}
	live, err := gate.List(root, false)
	fatal(err)
	for _, d := range defs {
		known := false
		for _, l := range live {
			known = known || l.ID == d.ID // an approved gate may have been tuned; do not propose undoing that
		}
		if !known {
			_, err := gate.Propose(root, d)
			fatal(err)
		}
	}

	cfg, err := config.Load(cfgPath)
	fatal(err)
	if tty && s.store == "" && cfg.Store == nil {
		s.store = ask(in, "Standards store URL, to share gates, rules and verdicts (Enter for none):")
	}
	if s.project == "" {
		abs, err := filepath.Abs(root)
		fatal(err)
		s.project = filepath.Base(abs)
	}
	fatal(editConfig(cfgPath))
	if s.store != "" {
		// the store's address is this install's own: it goes in the local remotes file, not harness.json
		lp, err := config.LocalFor(cfgPath)
		fatal(err)
		r := &config.Remote{URL: s.store, Project: s.project}
		if lp.Store != nil {
			r.Token, r.Bypass = lp.Store.Token, lp.Store.Bypass
		}
		lp.Store = r
		fatal(config.SaveLocal(cfgPath, lp))
	}
	cfg, err = config.Load(cfgPath)
	fatal(err)

	if tty {
		approveGates(cfg, root, cfgPath, in, nil)
	}
	if cfg.Store != nil {
		fmt.Printf("gates, rules and verdicts sync to %s in the background (token from `harness remote set store --token -` or %s); see `harness store status`\n", cfg.Store.URL, storesync.TokenEnv)
		syncInBackground(cfg, cfgPath)
	}
	fmt.Println("standards are in standards/. To derive project-specific gates and rules from the docs, tell your agent: use the project-standards skill")
	if pending, err := gate.List(root, true); err == nil && len(pending) > 0 {
		fmt.Printf("%d gate(s) wait for you: harness gate approve\n", len(pending))
	}
}

// projectDocs lists the markdown files already in docs/, relative to it.
func projectDocs(root string) []string {
	var out []string
	dir := filepath.Join(root, "docs")
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error { // no docs/ is simply no documents
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".md") {
			if rel, err := filepath.Rel(dir, p); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return out
}

func briefText(scope, outcomes string, docs []string) string {
	var b strings.Builder
	b.WriteString("# Project brief\n")
	if scope != "" {
		fmt.Fprintf(&b, "\n## Scope\n\n%s\n", scope)
	}
	if outcomes != "" {
		b.WriteString("\n## Key outcomes\n\n")
		for _, o := range strings.Split(outcomes, ";") {
			if o = strings.TrimSpace(o); o != "" {
				fmt.Fprintf(&b, "- %s\n", o)
			}
		}
	}
	if len(docs) > 0 {
		b.WriteString("\n## Source documents\n\n")
		for _, d := range docs {
			fmt.Fprintf(&b, "- [%s](<%s>)\n", d, d)
		}
	}
	return b.String()
}

// editConfig adds the project's rule pack.
func editConfig(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	changed := false
	rules, _ := m["rules"].([]any)
	has := false
	for _, r := range rules {
		has = has || r == storesync.ProjectRules
	}
	if !has {
		m["rules"], changed = append(rules, storesync.ProjectRules), true
	}
	if !changed {
		return nil
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}
