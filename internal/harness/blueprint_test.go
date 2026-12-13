package harness

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// replyWith points the runtime's LLM at a mock that answers every call with body.
func replyWith(t *testing.T, h http.Handler, body string) {
	t.Helper()
	enc, _ := json.Marshal(body)
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":` + string(enc) + `}}]}`))
	}))
	t.Cleanup(mock.Close)
	if rec := serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"nvidia","model":"m","base_url":"`+mock.URL+`/v1","api_key":"sk"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
}

func getPlan(t *testing.T, h http.Handler, q string) (comps []string, subs []string, exists bool) {
	t.Helper()
	rec := serveJSON(h, http.MethodGet, "/api/floorplan"+q, "")
	var out struct {
		Exists bool
		Subs   []string
		Plan   struct {
			Components []struct{ ID, Description string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(rec.Body.String())
	}
	for _, c := range out.Plan.Components {
		comps = append(comps, c.ID+"="+c.Description)
	}
	return comps, out.Subs, out.Exists
}

func TestBlueprintGrowsInsteadOfOverwriting(t *testing.T) {
	h, _, _ := capturingRuntime(t)
	replyWith(t, h, `{"goal":"g","components":[{"id":"auth","name":"Auth","description":"first"}],"build_order":["auth"]}`)
	if rec := serveJSON(h, http.MethodPost, "/api/floorplan/generate", `{"goal":"g"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	// the second run re-sends auth with a new description and adds billing
	replyWith(t, h, `{"goal":"other","components":[{"id":"auth","name":"Auth","description":"CHANGED"},{"id":"billing","name":"Billing","description":"b","depends_on":["auth"]}],"build_order":["billing","ghost"]}`)
	if rec := serveJSON(h, http.MethodPost, "/api/floorplan/generate", `{"goal":"more"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	comps, _, _ := getPlan(t, h, "")
	if got := strings.Join(comps, ","); got != "auth=first,billing=b" {
		t.Fatalf("components = %s", got)
	}
}

func TestSubBlueprintIsLinkedToItsComponent(t *testing.T) {
	h, _, _ := capturingRuntime(t)
	replyWith(t, h, `{"goal":"g","components":[{"id":"auth","name":"Auth","description":"login"}]}`)
	serveJSON(h, http.MethodPost, "/api/floorplan/generate", `{"goal":"g"}`)
	replyWith(t, h, `{"components":[{"id":"sessions","name":"Sessions","description":"s"}]}`)
	if rec := serveJSON(h, http.MethodPost, "/api/floorplan/generate", `{"goal":"inner","parent":"auth"}`); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if comps, subs, _ := getPlan(t, h, ""); len(comps) != 1 || strings.Join(subs, ",") != "auth" {
		t.Fatalf("top level changed or link missing: %v %v", comps, subs)
	}
	if comps, _, ok := getPlan(t, h, "?parent=auth"); !ok || strings.Join(comps, ",") != "sessions=s" {
		t.Fatalf("sub plan = %v", comps)
	}
	for _, bad := range []string{"../x", "a/../b", ".hidden", "a/b/c/d/e"} {
		if rec := serveJSON(h, http.MethodGet, "/api/floorplan?parent="+bad, ""); rec.Code != 400 {
			t.Fatalf("parent %q: status %d", bad, rec.Code)
		}
	}
}
