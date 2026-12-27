package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryListsDocumentsWithTheirStateAndTheReviewQueue(t *testing.T) {
	do, tdir := researchTopic(t)
	os.WriteFile(filepath.Join(tdir, "plan.md"), []byte("## Goal\nLearn it.\n"), 0o644)
	os.WriteFile(filepath.Join(tdir, "notes.md"), []byte(goodNotes), 0o644)
	os.WriteFile(filepath.Join(tdir, "sources.json"), []byte(goodSources), 0o644)
	os.WriteFile(filepath.Join(tdir, "explainer.html"), []byte("<!DOCTYPE html><title>v1</title>"), 0o644)
	os.WriteFile(filepath.Join(tdir, "explainer-2.html"), []byte("<!DOCTYPE html><title>v2</title>"), 0o644)
	os.MkdirAll(filepath.Join(tdir, "figures"), 0o755)
	os.WriteFile(filepath.Join(tdir, "figures", "concept.html"), []byte("<!DOCTYPE html><title>bench</title><svg></svg>"), 0o644)
	for _, g := range []string{
		`{"domain":"ml","topic":"gradient-descent","gate":"plan","state":"approved"}`,
		`{"domain":"ml","topic":"gradient-descent","gate":"notes","state":"review"}`,
		`{"domain":"ml","topic":"gradient-descent","gate":"explainer","state":"approved","version":"explainer-2.html"}`,
	} {
		if rec := do("POST", "/api/craft/gate", g); rec.Code != 200 {
			t.Fatalf("%s: %d %s", g, rec.Code, rec.Body)
		}
	}
	rec := do("GET", "/api/craft/library", "")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		Docs  []libDoc
		Queue []libGate
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	got := map[string]string{}
	for _, d := range out.Docs {
		got[d.File] = d.Kind + " " + d.State
	}
	want := map[string]string{
		"plan.md": "plan approved", "notes.md": "notes review", "sources.json": "sources review",
		"explainer.html": "explainer draft", "explainer-2.html": "explainer approved", "figures/concept.html": "figure draft",
	}
	for f, w := range want {
		if got[f] != w {
			t.Errorf("%s = %q, want %q", f, got[f], w)
		}
	}
	if len(out.Queue) != 1 || out.Queue[0].Gate != "notes" {
		t.Errorf("queue %+v", out.Queue)
	}
	// figures open through the page route; anything outside figures/ does not
	if rec := do("GET", "/api/craft/page?domain=ml&topic=gradient-descent&file=figures/concept.html", ""); rec.Code != 200 {
		t.Errorf("figure: %d", rec.Code)
	}
	if rec := do("GET", "/api/craft/page?domain=ml&topic=gradient-descent&file=figures/../plan.md", ""); rec.Code != 400 {
		t.Errorf("path escape answered %d", rec.Code)
	}
}
