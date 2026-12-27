package harness

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	mentionBudget  = 120000 // chars of @-referenced text per call
	mentionPerFile = 40000
	mentionMaxSize = 512 * 1024 // bytes; larger files are listed, not read
	mentionScan    = 6000       // entries walked for the picker
	mentionLimit   = 30
)

// atToken finds "@path" at the start of the text or after whitespace, so email
// addresses and "pkg@v1" are not taken for references.
var atToken = regexp.MustCompile(`(?:^|\s)@([^\s,;:()\[\]"'<>]+)`)

// skipDirs are never walked, listed or read.
var skipDirs = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true, "__pycache__": true}

// secretFile blocks key material and local config even when a user asks for it.
func secretFile(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, ".env") || strings.HasSuffix(n, ".pem") || strings.HasSuffix(n, ".key") ||
		strings.HasPrefix(n, "id_rsa") || strings.HasPrefix(n, "id_ed25519") || n == "llm.json" || n == "deerflow.json" || n == "credentials.json"
}

// mentionPath maps a user-typed path to an absolute one inside the project, or
// reports false for anything outside it, hidden, a secret, or missing.
func (rt *Runtime) mentionPath(raw string) (abs, rel string, isDir bool, ok bool) {
	raw = strings.TrimRight(raw, ".!?")
	c := filepath.ToSlash(filepath.Clean(strings.TrimSuffix(raw, "/")))
	if c == "." || c == "" || strings.HasPrefix(c, "/") {
		return "", "", false, false
	}
	for _, seg := range strings.Split(c, "/") {
		if seg == ".." || strings.HasPrefix(seg, ".") || skipDirs[seg] || secretFile(seg) {
			return "", "", false, false
		}
	}
	root := rt.workDir()
	abs = filepath.Join(root, filepath.FromSlash(c))
	if r, err := filepath.EvalSymlinks(abs); err != nil || !within(root, r) {
		return "", "", false, false
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", "", false, false
	}
	return abs, c, fi.IsDir(), true
}

func within(root, p string) bool {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// mentionedPaths lists the existing project paths a prompt references with @.
func (rt *Runtime) mentionedPaths(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range atToken.FindAllStringSubmatch(text, -1) {
		if _, rel, _, ok := rt.mentionPath(m[1]); ok && !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	return out
}

func readText(abs string, limit int) (string, bool) {
	fi, err := os.Stat(abs)
	if err != nil || fi.Size() > mentionMaxSize {
		return "", false
	}
	b, err := os.ReadFile(abs)
	if err != nil || bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", false // binary or not text
	}
	s := string(b)
	if len(s) > limit {
		s = s[:limit] + "\n[truncated]"
	}
	return s, true
}

// mentionContext renders the contents of every @-referenced file or folder.
// Folders contribute their text files, shallow ones first, within the budget.
func (rt *Runtime) mentionContext(rels []string) string {
	if len(rels) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Files the user referenced with @\nThe user chose these files or folders on purpose. Base your answer on their contents, quote them, and do not invent parts of the system they do not describe.\n")
	left := mentionBudget
	var skipped []string
	add := func(rel, abs string) {
		if left <= 0 {
			skipped = append(skipped, rel)
			return
		}
		text, ok := readText(abs, min(mentionPerFile, left))
		if !ok {
			skipped = append(skipped, rel)
			return
		}
		left -= len(text)
		fmt.Fprintf(&b, "\n### %s\n%s\n", rel, text)
	}
	for _, rel := range rels {
		abs, _, isDir, ok := rt.mentionPath(rel)
		if !ok {
			continue
		}
		if !isDir {
			add(rel, abs)
			continue
		}
		for _, f := range rt.walkFiles(abs, 400) {
			add(rel+"/"+f, filepath.Join(abs, filepath.FromSlash(f)))
		}
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, "\n(Not included: binary, too large, or over budget: %s)\n", strings.Join(skipped, ", "))
	}
	return b.String()
}

// walkFiles returns files under dir (relative, slash-separated), shallow first,
// skipping hidden entries, dependency folders and secrets.
func (rt *Runtime) walkFiles(dir string, max int) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= max {
			return nil
		}
		n := d.Name()
		if p != dir && (strings.HasPrefix(n, ".") || skipDirs[n]) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || secretFile(n) || !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		di, dj := strings.Count(out[i], "/"), strings.Count(out[j], "/")
		if di != dj {
			return di < dj
		}
		return out[i] < out[j]
	})
	return out
}

type mentionHit struct {
	Path  string `json:"path"` // slash-separated, no trailing slash
	IsDir bool   `json:"is_dir"`
}

// handleMentions backs the @ picker: project files and folders matching q.
func (rt *Runtime) handleMentions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := strings.ToLower(strings.TrimPrefix(r.URL.Query().Get("q"), "@"))
	type scored struct {
		hit   mentionHit
		score int
	}
	var found []scored
	seen := 0
	root := rt.workDir()
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		n := d.Name()
		if strings.HasPrefix(n, ".") || skipDirs[n] || secretFile(n) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if seen++; seen > mentionScan {
			return filepath.SkipAll
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		lp := strings.ToLower(rel)
		score := -1
		switch {
		case q == "":
			score = 100 - strings.Count(rel, "/")*10
		case strings.HasPrefix(strings.ToLower(n), q):
			score = 90
		case strings.HasPrefix(lp, q):
			score = 80
		case strings.Contains(lp, q):
			score = 50
		}
		if score >= 0 {
			if d.IsDir() {
				score += 5 // folders first among equals
			}
			found = append(found, scored{mentionHit{rel, d.IsDir()}, score - len(rel)/20})
		}
		return nil
	})
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].score != found[j].score {
			return found[i].score > found[j].score
		}
		return found[i].hit.Path < found[j].hit.Path
	})
	out := []mentionHit{}
	for _, f := range found {
		if len(out) == mentionLimit {
			break
		}
		out = append(out, f.hit)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"hits": out})
}
