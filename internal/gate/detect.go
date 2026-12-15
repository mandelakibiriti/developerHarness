package gate

import (
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Detect proposes gates from the modules a project already has, at any depth: one
// gate per Go, Python and Rust stack covering all its modules, and one per package.json
// script. Inputs stay empty (the whole tree): a too-narrow guess would serve a stale pass.
func Detect(root string) []Def {
	mods := map[string][]string{} // marker file → folders holding it, slash-separated
	for _, f := range projectFiles(root) {
		d, n := path.Split(f)
		if d = path.Clean(d); !skipDir.MatchString(d) {
			mods[n] = append(mods[n], d)
		}
	}
	for _, ds := range mods {
		sort.Strings(ds)
	}
	read := func(parts ...string) string {
		b, _ := os.ReadFile(filepath.Join(append([]string{root}, parts...)...)) // missing reads as empty
		return string(b)
	}
	var out []Def
	if ds := mods["go.mod"]; len(ds) > 0 {
		cmd := "go vet ./... && go test -race ./..."
		if work := read("go.work"); work != "" && !allListed(work, ds) {
			cmd = "export GOWORK=off; " + cmd // go refuses to build a module its go.work leaves out
		}
		out = append(out, stack("go-test", cmd, "go version", "The code vets clean and every test passes under the race detector.", ds))
	}
	for _, d := range mods["package.json"] {
		var p struct{ Scripts map[string]string }
		_ = json.Unmarshal([]byte(read(d, "package.json")), &p) // a broken package.json just yields no proposals
		prefix, cwd := "js-", ""
		if d != "." {
			prefix, cwd = "js-"+slug(d)+"-", d
		}
		add := func(name, cmd, why string) {
			if id := prefix + name; ValidID(id) {
				out = append(out, Def{ID: id, Command: cmd, Cwd: cwd, Toolchain: "node --version", Cache: true, Why: why})
			}
		}
		for _, s := range []struct{ name, why string }{
			{"typecheck", "The types hold across the whole package."},
			{"lint", "The linter finds nothing."},
			{"test", "Every JavaScript/TypeScript test passes."},
		} {
			if v := p.Scripts[s.name]; v != "" && !strings.Contains(v, "no test specified") {
				add(s.name, "npm run --silent "+s.name, s.why)
			}
		}
		if p.Scripts["typecheck"] == "" && read(d, "tsconfig.json") != "" {
			add("typecheck", "npx --no-install tsc --noEmit", "The types hold across the whole package.")
		}
	}
	if ds := union(mods["pyproject.toml"], mods["requirements.txt"]); len(ds) > 0 {
		cmd := "python3 -m pytest -q"
		for _, d := range ds {
			if strings.Contains(read(d, "pyproject.toml"), "[tool.uv") || read(d, "uv.lock") != "" {
				cmd = "uv run pytest -q"
			}
		}
		out = append(out, stack("python-test", cmd, strings.Split(cmd, " ")[0]+" --version", "Every Python test passes.", ds))
	}
	if ds := mods["Cargo.toml"]; len(ds) > 0 {
		if ds[0] == "." {
			ds = ds[:1] // a root manifest covers its workspace members
		}
		out = append(out, stack("rust-test", "cargo clippy -- -D warnings && cargo test", "cargo --version", "No compiler or clippy warning survives, and every test passes.", ds))
	}
	return out
}

var (
	skipDir = regexp.MustCompile(`(^|/)(testdata|vendor|node_modules)(/|$)`)
	slugRe  = regexp.MustCompile(`[^a-z0-9]+`)
)

// projectFiles lists what git tracks or would track, so ignored folders and nested
// checkouts are left out; without git it is just the top level.
func projectFiles(root string) []string {
	b, err := exec.Command("git", "-C", root, "ls-files", "-z", "-co", "--exclude-standard").Output()
	var out []string
	if err != nil {
		ents, _ := os.ReadDir(root)
		for _, e := range ents {
			out = append(out, e.Name())
		}
		return out
	}
	for _, f := range strings.Split(string(b), "\x00") {
		if _, err := os.Stat(filepath.Join(root, f)); f != "" && err == nil { // deleted but not yet committed
			out = append(out, f)
		}
	}
	return out
}

// stack is one gate over every module in dirs. All modules run even when one
// fails, so one run shows every failure.
func stack(id, cmd, toolchain, why string, dirs []string) Def {
	d := Def{ID: id, Command: cmd, Toolchain: toolchain, Cache: true, Why: why}
	switch {
	case len(dirs) > 1:
		q := make([]string, len(dirs))
		for i, m := range dirs {
			q[i] = "'" + strings.ReplaceAll(m, "'", `'\''`) + "'"
		}
		d.Command = "rc=0; for m in " + strings.Join(q, " ") + `; do echo "== $m"; (cd "$m" && ` + cmd + ") || rc=1; done; exit $rc"
	case dirs[0] != ".":
		d.Cwd = dirs[0]
	}
	return d
}

func allListed(work string, dirs []string) bool {
	listed := map[string]bool{}
	for _, f := range strings.Fields(work) {
		listed[path.Clean(strings.Trim(f, `"`))] = true
	}
	for _, d := range dirs {
		if !listed[d] {
			return false
		}
	}
	return true
}

func slug(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range append(append([]string{}, a...), b...) {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}
