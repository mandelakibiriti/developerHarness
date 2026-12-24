package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpdatesComparePinsWithUpstream(t *testing.T) {
	old, cur := strings.Repeat("a", 40), strings.Repeat("c", 40)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.EscapedPath())
		switch r.URL.EscapedPath() {
		case "/repos/o/old/compare/" + old + "...HEAD":
			w.Write([]byte(`{"ahead_by":2,"html_url":"https://github.com/o/old/compare/x","commits":[{"sha":"b"},{"sha":"` + strings.Repeat("d", 40) + `"}]}`))
		case "/repos/o/cur/compare/" + cur + "...HEAD":
			w.Write([]byte(`{"ahead_by":0,"commits":[]}`))
		case "/@s%2Fpkg/latest":
			w.Write([]byte(`{"version":"0.2.0"}`))
		case "/skills/latest":
			w.Write([]byte(`{"version":"` + strings.TrimPrefix(SkillsCLI, "skills@") + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u := upstream{github: srv.URL, npm: srv.URL, client: srv.Client()}
	got := u.updates(context.Background(), []Tool{
		{ID: "old", Install: &Install{Manager: "skill", Package: "o/old", Version: old}},
		{ID: "cur", Install: &Install{Manager: "skill", Package: "o/cur", Version: cur}},
		{ID: "pkg", Install: &Install{Manager: "npm", Package: "@s/pkg", Version: "0.1.0"}},
		{ID: "gone", Install: &Install{Manager: "skill", Package: "o/gone", Version: cur}},
		{ID: "brewed", Install: &Install{Manager: "brew", Package: "x"}},
		{ID: "plain"},
	})
	by := map[string]Update{}
	for _, x := range got {
		by[x.ID] = x
	}
	if x := by["old"]; x.Current || x.Behind != 2 || x.Latest != strings.Repeat("d", 12) || x.Review == "" {
		t.Errorf("old: %+v", x)
	}
	if x := by["cur"]; !x.Current || x.Behind != 0 {
		t.Errorf("cur: %+v", x)
	}
	if x := by["pkg"]; x.Current || x.Latest != "0.2.0" {
		t.Errorf("pkg: %+v", x)
	}
	if x := by["gone"]; x.Current || !strings.Contains(x.Note, "could not check") {
		t.Errorf("an unreachable repo must not look current: %+v", x)
	}
	if x := by["skills-cli"]; !x.Current {
		t.Errorf("skills CLI: %+v", x)
	}
	if _, ok := by["plain"]; ok || len(got) != 6 {
		t.Errorf("got %d updates: %+v", len(got), got)
	}
}

func TestRegistryCanMoveAPin(t *testing.T) {
	old, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	cat := []Tool{{ID: "sk", Role: "r", Kind: "skill", Install: &Install{Manager: "skill", Package: "o/r", Version: old}}}
	got := Merge(cat, []Tool{{ID: "sk", Install: &Install{Manager: "skill", Package: "o/r", Version: next}}})
	if len(got) != 1 || got[0].Install.Version != next || got[0].Role != "r" {
		t.Fatalf("merged: %+v", got)
	}
	steps, err := got[0].Install.steps("sk")
	if err != nil || !strings.Contains(strings.Join(steps[0], " "), "o/r@"+next) {
		t.Errorf("steps %v %v", steps, err)
	}
}
