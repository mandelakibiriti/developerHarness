package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/devex/harness/internal/compiler"
	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/llm"
)

// A knowledge graph of one folder of the project, built without the big
// models: the structure (files, what each declares, what imports what) is
// read here, and one call to a local or free model names and sums up each
// group of files. It is saved in graphify's graph.json shape, so the search
// and the agents' graph tools read it the same way.

const (
	graphMaxFiles   = 800
	graphMaxFile    = 400 << 10
	graphMaxSymbols = 40
)

var graphExt = map[string]string{
	".go": "go", ".js": "js", ".mjs": "js", ".cjs": "js", ".jsx": "js", ".ts": "js", ".tsx": "js",
	".py": "py", ".rb": "rb", ".java": "java", ".kt": "java", ".rs": "rs", ".swift": "swift",
	".c": "c", ".h": "c", ".cc": "c", ".cpp": "c", ".hpp": "c", ".cs": "java", ".php": "php",
}

var graphSkip = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true,
	"graphify-out": true, "target": true, "__pycache__": true, "venv": true, ".venv": true}

// skipGraphDir says whether a folder holds no source of its own: hidden,
// dependencies or build output. build/ inside a knowledge topic
// (topics/<t>/build) is the exception: Learn's Build stage writes the topic's
// code there.
func skipGraphDir(p string) bool {
	name := filepath.Base(p)
	if strings.HasPrefix(name, ".") {
		return true
	}
	if name == "build" && filepath.Base(filepath.Dir(filepath.Dir(p))) == "topics" {
		return false
	}
	return graphSkip[name]
}

var symbolRE = map[string][]*regexp.Regexp{
	"go":    {regexp.MustCompile(`^func (?:\([^)]*\) )?([A-Za-z_]\w*)`), regexp.MustCompile(`^type ([A-Za-z_]\w*)`)},
	"js":    {regexp.MustCompile(`^(?:export )?(?:default )?(?:async )?function\*? ?([A-Za-z_$][\w$]*)`), regexp.MustCompile(`^(?:export )?(?:default )?(?:abstract )?class ([A-Za-z_$][\w$]*)`), regexp.MustCompile(`^export (?:const|let|var|interface|type|enum) ([A-Za-z_$][\w$]*)`)},
	"py":    {regexp.MustCompile(`^(?:async )?def ([A-Za-z_]\w*)`), regexp.MustCompile(`^class ([A-Za-z_]\w*)`)},
	"rb":    {regexp.MustCompile(`^\s*(?:def|class|module) ([A-Za-z_][\w:.]*)`)},
	"java":  {regexp.MustCompile(`^\s*(?:public |private |protected |internal )?(?:static |final |abstract |sealed |data |open )*(?:class|interface|enum|record|object|fun) ([A-Za-z_]\w*)`)},
	"rs":    {regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))? )?(?:async )?(?:fn|struct|enum|trait|impl) ([A-Za-z_]\w*)`)},
	"swift": {regexp.MustCompile(`^\s*(?:public |private |internal |open )?(?:final )?(?:func|class|struct|enum|protocol) ([A-Za-z_]\w*)`)},
	"c":     {regexp.MustCompile(`^(?:static )?(?:inline )?[A-Za-z_][\w\s\*]*?\b([A-Za-z_]\w*)\s*\([^;]*$`), regexp.MustCompile(`^(?:typedef )?struct ([A-Za-z_]\w*)`)},
	"php":   {regexp.MustCompile(`^\s*(?:function|class|interface|trait) ([A-Za-z_]\w*)`)},
}

var (
	jsImportRE = regexp.MustCompile(`(?:from\s+|require\(\s*|import\(\s*|^import\s+)['"](\.{1,2}/[^'"]+)['"]`)
	pyImportRE = regexp.MustCompile(`^(?:from\s+([\w.]+)\s+import|import\s+([\w.]+))`)
	goImportRE = regexp.MustCompile(`^\s*(?:import\s+)?(?:[\w.]+\s+)?"([^"]+)"`)
)

type graphFileInfo struct {
	rel     string
	lang    string
	symbols []graphSymbol
	imports []string // raw import strings
}

type graphSymbol struct {
	name string
	line int
}

// scanGraph reads the folder: every source file, its top-level symbols and
// its imports. Hidden folders, dependencies and build output are skipped.
func scanGraph(root, dir string) ([]graphFileInfo, error) {
	base := filepath.Join(root, filepath.FromSlash(dir))
	var files []graphFileInfo
	err := filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if p != base && skipGraphDir(p) {
				return filepath.SkipDir
			}
			return nil
		}
		lang := graphExt[strings.ToLower(filepath.Ext(name))]
		if lang == "" || strings.HasPrefix(name, ".") || len(files) >= graphMaxFiles {
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.Size() > graphMaxFile || !fi.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		files = append(files, readGraphFile(p, filepath.ToSlash(rel), lang))
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files, err
}

func readGraphFile(p, rel, lang string) graphFileInfo {
	f := graphFileInfo{rel: rel, lang: lang}
	fh, err := os.Open(p)
	if err != nil {
		return f
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	inGoImports := false
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		switch lang {
		case "go":
			t := strings.TrimSpace(line)
			if t == "import (" {
				inGoImports = true
				continue
			}
			if inGoImports && t == ")" {
				inGoImports = false
				continue
			}
			if inGoImports || strings.HasPrefix(t, "import ") {
				if m := goImportRE.FindStringSubmatch(t); m != nil {
					f.imports = append(f.imports, m[1])
				}
			}
		case "js":
			for _, m := range jsImportRE.FindAllStringSubmatch(line, -1) {
				f.imports = append(f.imports, m[1])
			}
		case "py":
			if m := pyImportRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				f.imports = append(f.imports, m[1]+m[2])
			}
		}
		if len(f.symbols) < graphMaxSymbols {
			for _, re := range symbolRE[lang] {
				if m := re.FindStringSubmatch(line); m != nil && m[1] != "" {
					f.symbols = append(f.symbols, graphSymbol{m[1], n})
					break
				}
			}
		}
	}
	return f
}

// projectSources lists every source file of the project (paths only), so
// imports that leave the graphed folder still resolve.
func projectSources(root string) []string {
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && skipGraphDir(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if graphExt[strings.ToLower(filepath.Ext(d.Name()))] != "" && len(out) < 20000 {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}

// graphLinks resolves imports to files of the project: links between
// scanned files, and (external) links from a scanned file to one outside.
func graphLinks(root string, files []graphFileInfo, all []string) (links, external map[string][]string) {
	inScope := map[string]bool{}
	for _, f := range files {
		inScope[f.rel] = true
	}
	byRel := map[string]bool{}
	byDir := map[string][]string{}
	for _, rel := range append(all, keys(inScope)...) {
		if !byRel[rel] {
			byRel[rel] = true
			byDir[path.Dir(rel)] = append(byDir[path.Dir(rel)], rel)
		}
	}
	module := ""
	if b, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
		if m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindSubmatch(b); m != nil {
			module = string(m[1])
		}
	}
	links, external = map[string][]string{}, map[string][]string{}
	add := func(from, to string) {
		if to == from || !byRel[to] {
			return
		}
		out := links
		if !inScope[to] {
			out = external
		}
		for _, x := range out[from] {
			if x == to {
				return
			}
		}
		out[from] = append(out[from], to)
	}
	for _, f := range files {
		for _, imp := range f.imports {
			switch f.lang {
			case "go":
				if module != "" && (imp == module || strings.HasPrefix(imp, module+"/")) {
					d := strings.TrimPrefix(strings.TrimPrefix(imp, module), "/")
					if d == "" {
						d = "."
					}
					for _, to := range byDir[d] {
						if !strings.HasSuffix(to, "_test.go") {
							add(f.rel, to)
						}
					}
				}
			case "js":
				p := path.Clean(path.Join(path.Dir(f.rel), imp))
				for _, c := range []string{p, p + ".js", p + ".ts", p + ".tsx", p + ".jsx", p + ".mjs", p + "/index.js", p + "/index.ts"} {
					if byRel[c] {
						add(f.rel, c)
						break
					}
				}
			case "py":
				d := path.Dir(f.rel)
				mod := imp
				if strings.HasPrefix(mod, ".") {
					up := len(mod) - len(strings.TrimLeft(mod, "."))
					for i := 1; i < up; i++ {
						d = path.Dir(d)
					}
					mod = strings.TrimLeft(mod, ".")
				} else {
					d = "."
				}
				p := path.Clean(path.Join(d, strings.ReplaceAll(mod, ".", "/")))
				for _, c := range []string{p + ".py", p + "/__init__.py"} {
					if byRel[c] {
						add(f.rel, c)
						break
					}
				}
			}
		}
	}
	return links, external
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type graphGroup struct {
	ID      int      `json:"id"`
	Folder  string   `json:"folder"`
	Name    string   `json:"name"`
	Summary string   `json:"summary,omitempty"`
	Files   []string `json:"-"`
	Size    int      `json:"size"`
}

// groupGraph puts files in groups by folder; tiny folders join their parent
// so the picture has a few big bubbles, not many specks.
func groupGraph(dir string, files []graphFileInfo) []graphGroup {
	byFolder := map[string][]string{}
	for _, f := range files {
		byFolder[path.Dir(f.rel)] = append(byFolder[path.Dir(f.rel)], f.rel)
	}
	for changed := true; changed && len(byFolder) > 24; {
		changed = false
		keys := make([]string, 0, len(byFolder))
		for k := range byFolder {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return len(byFolder[keys[i]]) < len(byFolder[keys[j]]) })
		k := keys[0]
		if parent := path.Dir(k); k != "." && k != dir && parent != k {
			byFolder[parent] = append(byFolder[parent], byFolder[k]...)
			delete(byFolder, k)
			changed = true
		}
	}
	keys := make([]string, 0, len(byFolder))
	for k := range byFolder {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		return len(byFolder[keys[i]]) > len(byFolder[keys[j]]) || len(byFolder[keys[i]]) == len(byFolder[keys[j]]) && keys[i] < keys[j]
	})
	out := make([]graphGroup, len(keys))
	for i, k := range keys {
		out[i] = graphGroup{ID: i, Folder: k, Name: path.Base(k), Files: byFolder[k], Size: len(byFolder[k])}
		if k == "." {
			out[i].Name = "project root"
		}
	}
	return out
}

// nameGroups asks one local or free model to name each group and say in a
// line what it does. Only names and symbols go in, never file contents.
func (rt *Runtime) nameGroups(ctx context.Context, provider, model string, groups []graphGroup, files []graphFileInfo) (string, error) {
	syms := map[string][]string{}
	for _, f := range files {
		for _, s := range f.symbols {
			syms[f.rel] = append(syms[f.rel], s.name)
		}
	}
	var b strings.Builder
	for _, g := range groups {
		fmt.Fprintf(&b, "\n[%d] %s/\n", g.ID, g.Folder)
		for i, f := range g.Files {
			if i == 25 {
				fmt.Fprintf(&b, "  … %d more files\n", len(g.Files)-25)
				break
			}
			s := syms[f]
			if len(s) > 8 {
				s = s[:8]
			}
			fmt.Fprintf(&b, "  %s: %s\n", path.Base(f), strings.Join(s, ", "))
		}
		if b.Len() > 14000 {
			break
		}
	}
	prompt := "These are the groups of files in one folder of a codebase, with the names each file declares." +
		"\nFor every group, give a short name (2-4 words, what it is for, not the folder name) and one sentence on what it does." +
		"\nAnswer only JSON: {\"groups\": [{\"id\": 0, \"name\": \"…\", \"summary\": \"…\"}]}\n" + b.String()
	reply, _, err := rt.chatCall(ctx, "graph-name", provider, model, compiler.Request{}, []llm.Message{{Role: "user", Content: prompt}})
	if err != nil {
		return "", err
	}
	raw, err := extractJSON(reply)
	if err != nil {
		return "", err
	}
	var out struct {
		Groups []struct {
			ID            int
			Name, Summary string
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	named := 0
	for _, x := range out.Groups {
		if x.ID >= 0 && x.ID < len(groups) && strings.TrimSpace(x.Name) != "" {
			groups[x.ID].Name = clip(strings.TrimSpace(x.Name), 60)
			groups[x.ID].Summary = clip(strings.TrimSpace(x.Summary), 240)
			named++
		}
	}
	return fmt.Sprintf("%d of %d groups named", named, len(groups)), nil
}

func graphSlug(dir string) string {
	if dir == "" || dir == "." {
		return "project"
	}
	return strings.Trim(regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(dir, "-"), "-")
}

// folderSlug names a folder's graph: by its path in the project (project,
// internal-hub) when it is inside it, else by its path from home
// (knowledge-machine-learning-topics-gradient-descent), so two folders never
// share a graph file.
func (rt *Runtime) folderSlug(folder string) string {
	if rel, err := filepath.Rel(rt.root, folder); err == nil && rt.root != "" && !strings.HasPrefix(rel, "..") {
		return graphSlug(filepath.ToSlash(rel))
	}
	s := graphSlug(strings.TrimPrefix(homeRel(folder), "~/"))
	if len(s) > 100 {
		s = s[len(s)-100:]
	}
	return strings.Trim(s, "-")
}

func (rt *Runtime) graphsDir() string { return filepath.Join(rt.home, "graphs") }

// graphFile is the graph the Graph tab and the graph tools read: the folder
// graph chosen last, else graphify's.
func (rt *Runtime) graphFile() string {
	if b, err := os.ReadFile(filepath.Join(rt.graphsDir(), "selected")); err == nil {
		if p := filepath.Join(rt.graphsDir(), strings.TrimSpace(string(b))+".json"); fileExists(p) {
			return p
		}
	}
	return filepath.Join(rt.workDir(), "graphify-out", "graph.json")
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// /api/graph/build POST {dir, provider, model}: build the graph of one folder.
func (rt *Runtime) handleGraphBuild(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct{ Dir, Provider, Model string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	dir := strings.Trim(strings.TrimSpace(filepath.ToSlash(req.Dir)), "/")
	if dir == "." {
		dir = ""
	}
	if dir != "" && (strings.Contains(dir, "..") || strings.HasPrefix(dir, ".") || !codeDirRE.MatchString(dir)) {
		http.Error(w, "the folder must be a plain relative path inside the project", http.StatusBadRequest)
		return
	}
	root := rt.workDir()
	if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir))); err != nil || !fi.IsDir() {
		http.Error(w, "no folder "+dir+" in the working folder "+homeRel(root)+": pick one again", http.StatusBadRequest)
		return
	}
	folder := filepath.Join(root, filepath.FromSlash(dir))
	t0 := time.Now()
	files, _ := scanGraph(root, dir)
	if len(files) == 0 {
		http.Error(w, "no source files in "+homeRel(folder)+" (hidden, dependency and output folders are skipped; a topic's build/ is read)", http.StatusBadRequest)
		return
	}
	links, external := graphLinks(root, files, projectSources(root))
	scope := dir
	if scope == "" {
		scope = "."
	}
	groups := groupGraph(scope, files)
	naming, model := "folders only: no model chosen", ""
	if req.Model != "" {
		if msg, err := rt.nameGroups(r.Context(), req.Provider, req.Model, groups, files); err != nil {
			naming = "folder names kept: " + clip(err.Error(), 160)
		} else {
			naming, model = msg, req.Model
		}
	}
	group := map[string]int{}
	for _, g := range groups {
		for _, f := range g.Files {
			group[f] = g.ID
		}
	}
	type node struct {
		ID        string `json:"id"`
		Label     string `json:"label"`
		Kind      string `json:"kind"`
		File      string `json:"source_file"`
		Location  string `json:"source_location,omitempty"`
		Community int    `json:"community"`
	}
	type link struct {
		Source   string `json:"source"`
		Target   string `json:"target"`
		Relation string `json:"relation"`
	}
	var nodes []node
	var edges []link
	for _, f := range files {
		id := "f:" + f.rel
		nodes = append(nodes, node{ID: id, Label: path.Base(f.rel), Kind: "file", File: f.rel, Community: group[f.rel]})
		for _, s := range f.symbols {
			sid := "s:" + f.rel + "#" + s.name
			nodes = append(nodes, node{ID: sid, Label: s.name, Kind: "symbol", File: f.rel, Location: fmt.Sprintf("L%d", s.line), Community: group[f.rel]})
			edges = append(edges, link{id, sid, "declares"})
		}
		for _, to := range links[f.rel] {
			edges = append(edges, link{id, "f:" + to, "imports"})
		}
	}
	// imports of files outside this folder: how this graph meets the others
	var outside []link
	for _, f := range files {
		for _, to := range external[f.rel] {
			if len(outside) < 5000 {
				outside = append(outside, link{"f:" + f.rel, to, "imports"})
			}
		}
	}
	g := map[string]any{
		// folder is the graphed folder and root the working folder its paths
		// are relative to: graphs of different working folders never mix
		"scope": scope, "folder": folder, "root": root,
		"built_at": time.Now().UTC().Format(time.RFC3339), "model": model, "naming": naming,
		"built_at_commit": "", "nodes": nodes, "links": edges, "communities": groups, "external": outside,
	}
	b, _ := json.Marshal(g)
	slug := rt.folderSlug(folder)
	if err := os.MkdirAll(rt.graphsDir(), 0o755); err == nil {
		err = os.WriteFile(filepath.Join(rt.graphsDir(), slug+".json"), b, 0o644)
		if err == nil {
			err = os.WriteFile(filepath.Join(rt.graphsDir(), "selected"), []byte(slug), 0o644)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	rt.log.Append(events.Event{Ev: "graph-built", Data: map[string]any{"scope": scope, "files": len(files), "nodes": len(nodes), "links": len(edges), "model": model, "ms": time.Since(t0).Milliseconds()}})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"scope": scope, "slug": slug, "files": len(files), "nodes": len(nodes), "links": len(edges), "groups": len(groups), "naming": naming})
}

// /api/graph/scopes GET: the folder graphs built so far; PUT {slug} picks one.
func (rt *Runtime) handleGraphScopes(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		sel, _ := os.ReadFile(filepath.Join(rt.graphsDir(), "selected"))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"scopes": rt.graphScopes(), "selected": strings.TrimSpace(string(sel)), "graphify": fileExists(filepath.Join(rt.workDir(), "graphify-out", "graph.json"))})
	case http.MethodPut:
		var req struct{ Slug string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req) != nil || (req.Slug != "" && !regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`).MatchString(req.Slug)) {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		p := filepath.Join(rt.graphsDir(), "selected")
		if req.Slug == "" { // graphify's graph
			os.Remove(p)
		} else if !fileExists(filepath.Join(rt.graphsDir(), req.Slug+".json")) {
			http.Error(w, "no such graph", http.StatusNotFound)
			return
		} else if err := os.WriteFile(p, []byte(req.Slug), 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// /api/graph/models GET: what can name the groups without spending much:
// models on a local server, then free hosted ones from the saved keys.
func (rt *Runtime) handleGraphModels(w http.ResponseWriter, r *http.Request) {
	type choice struct {
		Provider, Model, Label, Kind string
	}
	var list []choice
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	for _, l := range localServers {
		ids, err := llm.New(llm.Config{Provider: "local:" + l.ID, BaseURL: l.BaseURL, APIKey: "local"}).Models(ctx)
		if err != nil {
			continue
		}
		for _, id := range ids {
			list = append(list, choice{"local:" + l.ID, id, id + " · " + l.Label, "local"})
		}
	}
	rt.llmMu.Lock()
	for id, e := range rt.llmAvail {
		for _, m := range e.res.Models {
			switch {
			case id == "opencode" && (strings.HasSuffix(m, "-free") || m == "big-pickle"):
				list = append(list, choice{id, m, m + " · OpenCode (free)", "free"})
			case id == "nvidia" && regexp.MustCompile(`(?i)(llama-3\.3-70b|nemotron.*(nano|super)|qwen.*instruct)`).MatchString(m):
				list = append(list, choice{id, m, m + " · NVIDIA (free tier)", "free"})
			case id == "opencode-go" && strings.Contains(m, "flash"):
				list = append(list, choice{id, m, m + " · OpenCode Go (your plan)", "plan"})
			}
		}
	}
	rt.llmMu.Unlock()
	rank := map[string]int{"local": 0, "free": 1, "plan": 2}
	sort.SliceStable(list, func(i, j int) bool {
		if rank[list[i].Kind] != rank[list[j].Kind] {
			return rank[list[i].Kind] < rank[list[j].Kind]
		}
		return list[i].Label < list[j].Label
	})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"models": list})
}
