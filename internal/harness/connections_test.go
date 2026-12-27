package harness

import (
	"net/http"
	"strings"
	"testing"

	"github.com/devex/harness/internal/llm"
)

func TestCleanBase(t *testing.T) {
	for in, want := range map[string]string{
		"https://opencode.ai/zen/v1/":                 "https://opencode.ai/zen/v1",
		"https://api.example.com/v1/chat/completions": "https://api.example.com/v1",
		"https://api.anthropic.com/v1/messages":       "https://api.anthropic.com/v1",
		"http://127.0.0.1:11434/v1":                   "http://127.0.0.1:11434/v1",
	} {
		if got, err := cleanBase(in); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"http://example.com/v1", "ftp://x", "https://u:p@x/v1", "https://x/v1?key=1", "nope"} {
		if _, err := cleanBase(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestConnectionsAreSavedUsableAndRemoved(t *testing.T) {
	defer llm.SetConnections(nil)
	h, mock := newTestRuntime(t, t.TempDir())
	rec := serveJSON(h, http.MethodPost, "/api/llm/connections", `{"label":"My Gateway","base_url":"`+mock.URL+`/a/chat/completions","protocol":"openai","api_key":"ka","models":["a1"]}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"c-my-gateway"`) || strings.Contains(rec.Body.String(), `"ka"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	chat := serveJSON(h, http.MethodPost, "/api/chat", `{"provider":"c-my-gateway","model":"a1","messages":[{"role":"user","content":"hi"}]}`)
	if chat.Code != 200 || !strings.Contains(chat.Body.String(), "from a") {
		t.Fatalf("chat through the connection: %d %s", chat.Code, chat.Body)
	}
	get := serveJSON(h, http.MethodGet, "/api/llm", "")
	if !strings.Contains(get.Body.String(), "My Gateway") || strings.Contains(get.Body.String(), `"ka"`) {
		t.Errorf("GET /api/llm: %s", get.Body)
	}
	if serveJSON(h, http.MethodPost, "/api/llm/connections", `{"label":"x","id":"a","base_url":"https://x/v1"}`).Code != http.StatusConflict {
		t.Error("a connection replaced a built-in provider")
	}
	if serveJSON(h, http.MethodDelete, "/api/llm/connections?id=c-my-gateway", "").Code != http.StatusNoContent {
		t.Error("remove failed")
	}
	if c := serveJSON(h, http.MethodPost, "/api/chat", `{"provider":"c-my-gateway","model":"a1","messages":[{"role":"user","content":"hi"}]}`); c.Code == 200 {
		t.Error("a removed connection still answers")
	}
}
