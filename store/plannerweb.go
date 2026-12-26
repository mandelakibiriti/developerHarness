package store

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
)

// The planner is a Next.js static export (planner/, built with `npm run
// build`, which copies it here). It is embedded, so the store serves it from
// one binary on one origin, wherever the store runs.
//
//go:embed all:planner
var plannerFS embed.FS

const basePolicy = "default-src 'none'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// The export carries a few inline scripts (the page's data for React). The
// policy allows exactly those, by hash, and nothing else inline.
var inlineScript = regexp.MustCompile(`(?s)<script((?:\s[^>]*)?)>(.*?)</script>`)

func pagePolicy(html []byte) string {
	var hashes []string
	for _, m := range inlineScript.FindAllSubmatch(html, -1) {
		if strings.Contains(string(m[1]), "src=") || len(m[2]) == 0 {
			continue
		}
		sum := sha256.Sum256(m[2])
		hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return basePolicy + "; script-src 'self' " + strings.Join(hashes, " ")
}

type plannerFile struct {
	body   []byte
	ctype  string
	policy string // HTML only
}

func loadPlanner() (map[string]plannerFile, error) {
	root, err := fs.Sub(plannerFS, "planner")
	if err != nil {
		return nil, err
	}
	files := map[string]plannerFile{}
	err = fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == ".keep" {
			return err
		}
		b, err := fs.ReadFile(root, p)
		if err != nil {
			return err
		}
		f := plannerFile{body: b, ctype: mime.TypeByExtension(path.Ext(p))}
		if f.ctype == "" {
			f.ctype = "application/octet-stream"
		}
		if path.Ext(p) == ".html" {
			f.policy = pagePolicy(b)
		}
		files[p] = f
		return nil
	})
	return files, err
}

func plannerHandler() (http.Handler, error) {
	files, err := loadPlanner()
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(r.URL.Path, "/planner")), "/")
		f, ok := files[rel]
		if !ok {
			f, ok = files[path.Join(rel, "index.html")]
		}
		status := http.StatusOK
		if !ok {
			if f, ok = files["404.html"]; !ok {
				http.NotFound(w, r)
				return
			}
			status = http.StatusNotFound
		}
		h := w.Header()
		h.Set("Content-Type", f.ctype)
		if f.policy != "" {
			h.Set("Content-Security-Policy", f.policy)
		}
		if strings.HasPrefix(rel, "_next/static/") { // content-hashed names
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		w.WriteHeader(status)
		if r.Method == http.MethodGet {
			w.Write(f.body)
		}
	}), nil
}
