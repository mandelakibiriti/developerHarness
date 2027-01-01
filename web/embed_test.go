package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// A script the page loads but the binary does not embed 404s, and its tab is blank.
func TestEveryScriptTheIndexLoadsIsEmbedded(t *testing.T) {
	idx, err := FS.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`<(?:script src|link[^>]*href)="([^"]+)"`).FindAllSubmatch(idx, -1)
	if len(m) == 0 {
		t.Fatal("no assets found in index.html")
	}
	for _, a := range m {
		if strings.HasPrefix(string(a[1]), "data:") {
			continue // inline, e.g. the empty favicon
		}
		if strings.HasPrefix(string(a[1]), "/uikit/") {
			continue // served by the Go side; internal/harness checks it answers
		}
		if _, err := FS.ReadFile(string(a[1])); err != nil {
			t.Errorf("index.html loads %s but it is not embedded: %v", a[1], err)
		}
	}
}

// The self-hosted fonts are embedded and go out as font/woff2, not octet-stream.
func TestFontsAreEmbeddedAndTyped(t *testing.T) {
	for _, f := range []string{"fonts/atkinson-hyperlegible-next.woff2", "fonts/atkinson-hyperlegible-mono.woff2", "fonts/OFL.txt"} {
		if _, err := FS.ReadFile(f); err != nil {
			t.Errorf("%s is not embedded: %v", f, err)
		}
	}
	rec := httptest.NewRecorder()
	http.FileServer(http.FS(FS)).ServeHTTP(rec, httptest.NewRequest("GET", "/fonts/atkinson-hyperlegible-next.woff2", nil))
	if ct := rec.Header().Get("Content-Type"); rec.Code != 200 || ct != "font/woff2" {
		t.Errorf("GET font: %d %q, want 200 font/woff2", rec.Code, ct)
	}
}
