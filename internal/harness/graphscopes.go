package harness

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/devex/harness/internal/graph"
)

// The graphs of one project: the folders you can graph, the graphs built so
// far and how they meet, and a topic's link to one of them so Research and
// Learn are grounded in the code.

// graphFolder is one folder, as the Graph tab's folder picker shows it.
type graphFolder struct {
	Path  string `json:"path"` // relative to the project root; "" is the root
	Name  string `json:"name"`
	Built string `json:"built,omitempty"` // the slug of its graph, if built
}

// /api/graph/folders?dir=a/b lists a folder's subfolders, with its parent,
// for moving a level up or down; ?q=har finds folders by name (the @ search).
// Hidden folders, dependencies and build output are left out, and nothing
// above the project root is reachable.
func (rt *Runtime) handleGraphFolders(w http.ResponseWriter, r *http.Request) {
	root := rt.workDir()
	built := map[string]string{} // folder, from the working folder -> its graph
	for _, s := range rt.graphScopes() {
		if s.abs == "" {
			continue
		}
		if rel, err := filepath.Rel(root, s.abs); err == nil && !strings.HasPrefix(rel, "..") {
			built[strings.TrimPrefix(filepath.ToSlash(rel), ".")] = s.Slug
		}
	}
	// from ~, the @ search would walk ~/Library (app data, not work) for seconds
	homeLib := ""
	if h, err := os.UserHomeDir(); err == nil {
		if r, err := filepath.EvalSymlinks(h); err == nil {
			h = r // the working folder is resolved too
		}
		homeLib = filepath.Join(h, "Library")
	}
	skip := func(p string) bool { return skipGraphDir(p) }
	reply := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	if q := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(r.URL.Query().Get("q"), "@"))); q != "" {
		var found []graphFolder
		filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.IsDir() || p == root {
				return nil
			}
			if skip(p) || p == homeLib {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if strings.Count(rel, "/") > 5 {
				return filepath.SkipDir
			}
			if strings.Contains(strings.ToLower(rel), q) && len(found) < 30 {
				found = append(found, graphFolder{rel, d.Name(), built[rel]})
			}
			return nil
		})
		sort.SliceStable(found, func(i, j int) bool { return len(found[i].Path) < len(found[j].Path) })
		reply(map[string]any{"matches": found})
		return
	}
	dir := strings.Trim(filepath.ToSlash(strings.TrimSpace(r.URL.Query().Get("dir"))), "/")
	if dir == "." {
		dir = ""
	}
	if dir != "" && (strings.Contains(dir, "..") || strings.HasPrefix(dir, ".") || !codeDirRE.MatchString(dir)) {
		http.Error(w, "the folder must be a plain relative path inside the project", http.StatusBadRequest)
		return
	}
	list, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		http.Error(w, "no folder "+dir+" in the project", http.StatusNotFound)
		return
	}
	children := []graphFolder{}
	for _, e := range list {
		if e.IsDir() && !skip(filepath.Join(root, filepath.FromSlash(dir), e.Name())) {
			rel := strings.TrimPrefix(dir+"/"+e.Name(), "/")
			children = append(children, graphFolder{rel, e.Name(), built[rel]})
		}
	}
	parent := ""
	if dir != "" {
		parent = strings.TrimPrefix(path.Dir(dir), ".")
	}
	reply(map[string]any{"dir": dir, "parent": parent, "at_root": dir == "", "root": homeRel(root), "built": built[dir], "children": children})
}

// graphScope is one built graph, with how it meets the others.
type graphScope struct {
	Slug    string      `json:"slug"`
	Scope   string      `json:"scope"`  // the folder, from the project (or from home when outside it)
	Folder  string      `json:"folder"` // the folder, from home; "" when it cannot be told
	Topic   string      `json:"topic,omitempty"`
	Model   string      `json:"model"`
	BuiltAt string      `json:"built_at"`
	Files   int         `json:"files"`
	Groups  []string    `json:"groups"`
	Links   []graphLink `json:"links"`
	abs     string      // the folder, absolute
	root    string      // the folder its paths are relative to
	domain  string      // its knowledge domain, when it is a topic's
	outside []string    // files it imports from outside its folder, absolute
	names   map[string]bool
}

// graphLink joins two graphs: one holds the other's folder, its files import
// the other's, or both are topics of one knowledge domain (related).
type graphLink struct {
	To      string `json:"to"`                // the other graph's slug
	Kind    string `json:"kind"`              // contains, within, imports, imported-by, related
	Imports int    `json:"imports,omitempty"` // how many imports cross
	Shared  int    `json:"shared,omitempty"`  // names both declare
	Why     string `json:"why,omitempty"`
}

func inScope(file, scope string) bool {
	return scope == "." || scope == "" || file == scope || strings.HasPrefix(file, scope+"/")
}

func under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

// graphRoot finds, for a graph saved before graphs recorded their folder,
// the folder its paths are relative to: the project, the working folder, or
// a knowledge topic (or its build/), whichever holds its files.
func (rt *Runtime) graphRoot(scope string, files []string) string {
	cands := []string{rt.root, rt.workDir()}
	if kr, err := knowledgeRoot(); err == nil {
		if r, err := filepath.EvalSymlinks(kr); err == nil {
			kr = r
		}
		m, _ := filepath.Glob(filepath.Join(kr, "*", "topics", "*"))
		for _, t := range m {
			cands = append(cands, t, filepath.Join(t, "build"))
		}
	}
	if len(files) > 20 {
		files = files[:20]
	}
	for _, c := range cands {
		if c == "" || len(files) == 0 {
			continue
		}
		ok := true
		for _, f := range files {
			if !fileExists(filepath.Join(c, filepath.FromSlash(f))) {
				ok = false
				break
			}
		}
		if ok {
			return c
		}
	}
	return ""
}

// graphScopes reads every graph built for this project and links them.
func (rt *Runtime) graphScopes() []graphScope {
	var list []graphScope
	kr, _ := knowledgeRoot()
	if r, err := filepath.EvalSymlinks(kr); err == nil {
		kr = r // the working folder, and so a graph's folder, is resolved
	}
	ents, _ := os.ReadDir(rt.graphsDir())
	for _, e := range ents {
		slug, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		var g struct {
			Scope, Model, Folder, Root string
			BuiltAt                    string `json:"built_at"`
			Nodes                      []struct {
				Kind, Label string
				File        string `json:"source_file"`
			}
			Communities []struct{ Name string }
			External    []struct{ Target string } `json:"external"`
		}
		if json.Unmarshal([]byte(readCapped(filepath.Join(rt.graphsDir(), e.Name()), 32<<20)), &g) != nil || g.Scope == "" {
			continue
		}
		s := graphScope{Slug: slug, Model: g.Model, BuiltAt: g.BuiltAt, Groups: []string{}, Links: []graphLink{}, names: map[string]bool{}}
		var files []string
		for _, n := range g.Nodes {
			switch n.Kind {
			case "file":
				s.Files++
				files = append(files, n.File)
			case "symbol":
				if len(n.Label) >= 4 {
					s.names[n.Label] = true
				}
			}
		}
		s.root, s.abs = g.Root, g.Folder
		if s.abs == "" { // built before graphs recorded their folder
			if s.root = rt.graphRoot(g.Scope, files); s.root != "" {
				s.abs = filepath.Join(s.root, filepath.FromSlash(strings.TrimPrefix(g.Scope, ".")))
			}
		}
		s.Scope = g.Scope
		if s.abs != "" {
			s.Folder = homeRel(s.abs)
			if rel, err := filepath.Rel(rt.root, s.abs); err == nil && !strings.HasPrefix(rel, "..") {
				s.Scope = filepath.ToSlash(rel)
			} else {
				s.Scope = s.Folder
			}
			if kr != "" {
				if rel, err := filepath.Rel(kr, s.abs); err == nil && !strings.HasPrefix(rel, "..") {
					if p := strings.Split(filepath.ToSlash(rel), "/"); len(p) >= 3 && p[1] == "topics" {
						s.domain, s.Topic = p[0], p[0]+" / "+p[2]
					}
				}
			}
		}
		for i, c := range g.Communities {
			if i < 6 {
				s.Groups = append(s.Groups, c.Name)
			}
		}
		if s.root != "" {
			for _, x := range g.External {
				s.outside = append(s.outside, filepath.Join(s.root, filepath.FromSlash(x.Target)))
			}
		}
		list = append(list, s)
	}
	for i := range list {
		for j := range list {
			a, b := &list[i], &list[j]
			if i == j || a.abs == "" || b.abs == "" {
				continue
			}
			switch {
			case a.abs != b.abs && under(b.abs, a.abs):
				a.Links = append(a.Links, graphLink{To: b.Slug, Kind: "contains"})
			case a.abs != b.abs && under(a.abs, b.abs):
				a.Links = append(a.Links, graphLink{To: b.Slug, Kind: "within"})
			case a.domain != "" && a.domain == b.domain && a.Topic != b.Topic:
				shared := 0
				for n := range a.names {
					if b.names[n] {
						shared++
					}
				}
				a.Links = append(a.Links, graphLink{To: b.Slug, Kind: "related", Shared: shared, Why: "topics of " + a.domain})
			}
			n := 0
			for _, f := range a.outside {
				if under(f, b.abs) {
					n++
				}
			}
			if n > 0 {
				a.Links = append(a.Links, graphLink{To: b.Slug, Kind: "imports", Imports: n})
			}
		}
	}
	for i := range list { // imported-by, from the other side
		for _, l := range list[i].Links {
			if l.Kind != "imports" {
				continue
			}
			for j := range list {
				if list[j].Slug == l.To {
					list[j].Links = append(list[j].Links, graphLink{To: list[i].Slug, Kind: "imported-by", Imports: l.Imports})
				}
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Scope < list[j].Scope })
	return list
}

// topicContext is a Research and Learn topic's link to a code graph, kept in
// topics/<t>/context.json beside status.json.
type topicContext struct {
	Graph   string `json:"graph"`   // the graph file, absolute
	Project string `json:"project"` // its project root, absolute
	Scope   string `json:"scope"`
}

func readTopicContext(tdir string) topicContext {
	var c topicContext
	_ = json.Unmarshal([]byte(readCapped(filepath.Join(tdir, "context.json"), 8<<10)), &c)
	return c
}

var graphSlugRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,100}$`)

// /api/craft/context GET ?domain&topic: the topic's code graph; PUT {domain,
// topic, graph: slug of this project's graph, "" to unlink}.
func (rt *Runtime) handleCraftContext(w http.ResponseWriter, r *http.Request) {
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var req struct{ Domain, Topic, Graph string }
	if r.Method == http.MethodGet {
		req.Domain, req.Topic = r.URL.Query().Get("domain"), r.URL.Query().Get("topic")
	} else if r.Method != http.MethodPut || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req) != nil {
		http.Error(w, "GET, or PUT with json", http.StatusBadRequest)
		return
	}
	tdir, _, _, err := editTopicDir(root, req.Domain, req.Topic)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodPut {
		p := filepath.Join(tdir, "context.json")
		switch {
		case req.Graph == "":
			os.Remove(p)
		case !graphSlugRE.MatchString(req.Graph) || !fileExists(filepath.Join(rt.graphsDir(), req.Graph+".json")):
			http.Error(w, "no such graph in this project: build it in the Graph tab", http.StatusNotFound)
			return
		default:
			var g struct{ Scope, Root string }
			gp := filepath.Join(rt.graphsDir(), req.Graph+".json")
			json.Unmarshal([]byte(readCapped(gp, 32<<20)), &g)
			proj := g.Root // the folder the graph's paths are relative to
			for _, x := range rt.graphScopes() {
				if proj == "" && x.Slug == req.Graph {
					proj = x.root
				}
			}
			if proj == "" {
				proj = rt.workDir()
			}
			b, _ := json.MarshalIndent(topicContext{Graph: gp, Project: proj, Scope: g.Scope}, "", "  ")
			if err := os.WriteFile(p, b, 0o644); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
	}
	c := readTopicContext(tdir)
	out := map[string]any{"linked": c.Graph != "", "scope": c.Scope, "exists": c.Graph != "" && fileExists(c.Graph)}
	if c.Graph != "" {
		out["project"], out["slug"] = homeRel(c.Project), strings.TrimSuffix(filepath.Base(c.Graph), ".json")
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// graphDigest is what a topic's prompts get from its code graph: the groups
// and what each does, then the files and names most relevant to the topic,
// with file:line, so the plan, the research and the explainer can point at
// the real code. "" when the topic has no graph.
func graphDigest(tdir, query string) string {
	c := readTopicContext(tdir)
	if c.Graph == "" || !fileExists(c.Graph) {
		return ""
	}
	var raw struct {
		Communities []struct {
			Name, Summary, Folder string
			Size                  int
		}
	}
	json.Unmarshal([]byte(readCapped(c.Graph, 32<<20)), &raw)
	var b strings.Builder
	fmt.Fprintf(&b, "=== Code graph: %s/ in %s ===\nThe topic is linked to this part of a codebase. Where the topic is about it, ground your answer in it and cite files as path:line.\nGroups:\n", c.Scope, homeRel(c.Project))
	for i, g := range raw.Communities {
		if i == 20 {
			break
		}
		fmt.Fprintf(&b, "- %s (%s/, %d files)", g.Name, g.Folder, g.Size)
		if g.Summary != "" {
			b.WriteString(": " + g.Summary)
		}
		b.WriteString("\n")
	}
	if gr, err := graph.Load(c.Graph, c.Project); err == nil {
		if hits := gr.Search(query, 12); len(hits) > 0 {
			fmt.Fprintf(&b, "Most relevant to %q:\n", clip(query, 120))
			for _, h := range hits {
				loc := h.File
				if h.Line > 0 {
					loc = fmt.Sprintf("%s:%d", h.File, h.Line)
				}
				fmt.Fprintf(&b, "- %s %s\n", loc, h.Label)
			}
		}
	}
	return clip(b.String(), 6000)
}
