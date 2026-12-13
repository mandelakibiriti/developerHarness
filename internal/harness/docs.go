package harness

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	docsMaxFiles   = 300   // files listed
	docsCtxBudget  = 60000 // chars of document text sent to the model per call
	docsCtxPerFile = 12000 // chars of any one document
	docsSkipDir    = "node_modules"
)

// cleanDocName validates a docs-relative path ("spec/api.md"): forward slashes,
// no "..", no hidden segments, .md only. It returns the cleaned name.
func cleanDocName(name string) (string, bool) {
	if name == "" || strings.Contains(name, `\`) || strings.HasPrefix(name, "/") || !strings.HasSuffix(name, ".md") {
		return "", false
	}
	c := path.Clean(name)
	for _, seg := range strings.Split(c, "/") {
		if seg == ".." || strings.HasPrefix(seg, ".") || seg == "" {
			return "", false
		}
	}
	return c, true
}

// listDocs returns every .md under docs/, recursively, as docs-relative paths.
func (rt *Runtime) listDocs() []docEntry {
	out := []docEntry{}
	root := rt.docsDir()
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		n := d.Name()
		if d.IsDir() {
			if p != root && (strings.HasPrefix(n, ".") || n == docsSkipDir) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(n, ".md") || strings.HasPrefix(n, ".") || len(out) >= docsMaxFiles {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, docEntry{Name: filepath.ToSlash(rel), Size: fi.Size()})
		}
		return nil
	})
	// shallow files first, so top-level overviews survive the context budget
	sort.Slice(out, func(i, j int) bool {
		di, dj := strings.Count(out[i].Name, "/"), strings.Count(out[j].Name, "/")
		if di != dj {
			return di < dj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// docsContext renders the project's docs/ tree for the model: an index of every
// file, then as much document text as the budget allows. "" when docs/ has none.
func (rt *Runtime) docsContext() string {
	files := rt.listDocs()
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Project documents (docs/)\nThese files already exist in the project. Ground your answer in them; do not invent a system unrelated to them.\n\nIndex:\n")
	for _, f := range files {
		fmt.Fprintf(&b, "- docs/%s (%d bytes)\n", f.Name, f.Size)
	}
	left := docsCtxBudget
	var omitted []string
	for _, f := range files {
		if left <= 0 {
			omitted = append(omitted, f.Name)
			continue
		}
		raw, err := os.ReadFile(filepath.Join(rt.docsDir(), filepath.FromSlash(f.Name)))
		if err != nil {
			continue
		}
		text := string(raw)
		limit := min(docsCtxPerFile, left)
		note := ""
		if len(text) > limit {
			text, note = text[:limit], "\n[truncated]"
		}
		left -= len(text)
		fmt.Fprintf(&b, "\n### docs/%s\n%s%s\n", f.Name, text, note)
	}
	if len(omitted) > 0 {
		fmt.Fprintf(&b, "\n(Not included, over budget: %s)\n", strings.Join(omitted, ", "))
	}
	return b.String()
}
