package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two topics' folders are each graphed from their own working folder: both
// graphs are kept (no shared "project" file), both list their folder, and
// they are related as topics of one domain. A graph saved before graphs
// recorded their folder finds it from its files, and linking a topic to it
// records the folder its paths are relative to.
func TestEveryFolderKeepsItsGraphWhateverTheWorkingFolder(t *testing.T) {
	do, kroot := craftRuntime(t)
	must := func(method, path, body string) string {
		t.Helper()
		rec := do(method, path, body)
		if rec.Code != 200 {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	must("POST", "/api/craft", `{"domain":"ml","title":"ML"}`)
	must("POST", "/api/craft/topic", `{"domain":"ml","title":"Gradient descent"}`)
	must("POST", "/api/craft/topic", `{"domain":"ml","title":"K nearest neighbor"}`)
	gd := filepath.Join(kroot, "ml", "topics", "gradient-descent")
	knn := filepath.Join(kroot, "ml", "topics", "k-nearest-neighbor")
	os.MkdirAll(filepath.Join(knn, "build"), 0o755)
	os.WriteFile(filepath.Join(gd, "descent.mjs"), []byte("export function distance(a, b) { return a - b }\nexport function gradientStep(x) { return x }\n"), 0o644)
	os.WriteFile(filepath.Join(knn, "build", "knn.mjs"), []byte("export function distance(a, b) { return a - b }\nexport function vote(xs) { return xs[0] }\n"), 0o644)

	os.MkdirAll(filepath.Join(gd, "build"), 0o755)
	os.WriteFile(filepath.Join(gd, "build", "step.mjs"), []byte("export function learningRate() { return 0.1 }\n"), 0o644)
	cd := func(dir string) { must("POST", "/api/workdir", `{"path":"`+filepath.ToSlash(dir)+`"}`) }
	cd(filepath.Join(knn, "build"))
	must("POST", "/api/graph/build", `{"dir":""}`)
	cd(gd)
	if rec := do("POST", "/api/graph/build", `{"dir":"knowledge/ml/topics/gradient-descent"}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "in the working folder") {
		t.Errorf("a stale folder: %d %s", rec.Code, rec.Body)
	}
	if f := must("GET", "/api/graph/folders?dir=", ""); !strings.Contains(f, `"path":"build"`) {
		t.Errorf("a topic's build/ is not offered: %s", f)
	}
	b := must("POST", "/api/graph/build", `{"dir":""}`)
	if !strings.Contains(b, `"files":2`) {
		t.Errorf("the topic's build/ was skipped: %s", b)
	}
	if strings.Contains(b, `"slug":"project"`) {
		t.Errorf("a folder outside the project took the project's graph: %s", b)
	}

	var d struct {
		Scopes   []graphScope
		Selected string
	}
	json.Unmarshal([]byte(must("GET", "/api/graph/scopes", "")), &d)
	if len(d.Scopes) != 2 {
		t.Fatalf("graphs: %+v", d.Scopes)
	}
	bySlug := map[string]graphScope{}
	for _, s := range d.Scopes {
		bySlug[s.Slug] = s
		if s.Folder == "" || s.Topic == "" {
			t.Errorf("no folder or topic: %+v", s)
		}
	}
	var gdS, knnS graphScope
	for _, s := range d.Scopes {
		if strings.HasSuffix(s.Folder, "gradient-descent") {
			gdS = s
		} else if strings.HasSuffix(s.Folder, "k-nearest-neighbor/build") {
			knnS = s
		}
	}
	if gdS.Slug == "" || knnS.Slug == "" || d.Selected != gdS.Slug {
		t.Fatalf("folders: %+v selected %s", d.Scopes, d.Selected)
	}
	rel := func(s graphScope, to string) *graphLink {
		for _, l := range s.Links {
			if l.To == to && l.Kind == "related" {
				return &l
			}
		}
		return nil
	}
	if l := rel(gdS, knnS.Slug); l == nil || l.Shared != 1 || !strings.Contains(l.Why, "ml") {
		t.Errorf("not related: %+v", gdS.Links)
	}
	if must("PUT", "/api/graph/scopes", `{"slug":"`+knnS.Slug+`"}`); !strings.Contains(must("GET", "/api/graph", ""), "knn.mjs") {
		t.Error("the earlier graph does not open")
	}

	// a graph saved the old way: no folder, a scope of "."
	home := lastRuntime.graphsDir()
	raw, _ := os.ReadFile(filepath.Join(home, knnS.Slug+".json"))
	var g map[string]any
	json.Unmarshal(raw, &g)
	delete(g, "folder")
	delete(g, "root")
	old, _ := json.Marshal(g)
	os.Remove(filepath.Join(home, knnS.Slug+".json"))
	os.WriteFile(filepath.Join(home, "project.json"), old, 0o644)
	json.Unmarshal([]byte(must("GET", "/api/graph/scopes", "")), &d)
	found := false
	for _, s := range d.Scopes {
		if s.Slug == "project" {
			found = strings.HasSuffix(s.Folder, "k-nearest-neighbor/build") && rel(s, gdS.Slug) != nil
		}
	}
	if !found {
		t.Errorf("the old graph lost its folder: %+v", d.Scopes)
	}
	must("PUT", "/api/craft/context", `{"domain":"ml","topic":"gradient-descent","graph":"project"}`)
	c := readTopicContext(gd)
	if !strings.HasSuffix(c.Project, filepath.Join("k-nearest-neighbor", "build")) {
		t.Errorf("context project: %+v", c)
	}
}

// Home itself is a working folder ("cd ~" and the ~ crumb), and the @ search
// from there leaves ~/Library out: it is app data and takes seconds to walk.
func TestHomeIsAWorkingFolderAndItsSearchSkipsLibrary(t *testing.T) {
	do, _ := craftRuntime(t)
	home := os.Getenv("HOME")
	t.Setenv("USERPROFILE", home) // Windows takes home from here, not HOME
	os.MkdirAll(filepath.Join(home, "Library", "zzapp"), 0o755)
	os.MkdirAll(filepath.Join(home, "code", "zzwork"), 0o755)
	if rec := do("POST", "/api/workdir", `{"path":"~"}`); rec.Code != 200 {
		t.Fatalf("cd ~: %d %s", rec.Code, rec.Body)
	}
	got := do("GET", "/api/graph/folders?q=@zz", "").Body.String()
	if !strings.Contains(got, "code/zzwork") || strings.Contains(got, "zzapp") {
		t.Errorf("search from ~: %s", got)
	}
	if l := do("GET", "/api/graph/folders?dir=", "").Body.String(); !strings.Contains(l, `"name":"Library"`) {
		t.Errorf("~/Library should still be listed: %s", l)
	}
}
