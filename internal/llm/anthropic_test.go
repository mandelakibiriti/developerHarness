package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnthropicProtocolStreamsMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "" || r.Header.Get("Authorization") != "" {
			t.Errorf("request %s headers %v", r.URL.Path, r.Header)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["system"] != "be brief" || len(body["messages"].([]any)) != 1 {
			t.Errorf("body %v", body)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, l := range []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":7}}}`,
			`{"type":"content_block_delta","delta":{"type":"text_delta","text":"he"}}`,
			`{"type":"content_block_delta","delta":{"type":"text_delta","text":"llo"}}`,
			`{"type":"message_delta","usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`} {
			w.Write([]byte("event: x\ndata: " + l + "\n\n"))
		}
	}))
	defer srv.Close()
	got, u, err := New(Config{Model: "m", BaseURL: srv.URL + "/v1", APIKey: "k", Protocol: "anthropic"}).
		Chat(context.Background(), []Message{{Role: "system", Content: "be brief"}, {Role: "user", Content: "hi"}})
	if err != nil || got != "hello" || u.PromptTokens != 7 || u.CompletionTokens != 2 {
		t.Fatalf("%q %+v %v", got, u, err)
	}
}

func TestA405NamesTheURLAndTheLikelyCause(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "<html>no</html>", http.StatusMethodNotAllowed)
	}))
	defer srv.Close()
	_, _, err := New(Config{Model: "m", BaseURL: srv.URL + "/v1", APIKey: "k"}).Chat(context.Background(), []Message{{Role: "user", Content: "hi"}})
	if err == nil || !strings.Contains(err.Error(), "/v1/chat/completions") || !strings.Contains(err.Error(), "check the base URL") {
		t.Fatalf("%v", err)
	}
}

func TestConnectionsAreLookedUpWithTheirProtocol(t *testing.T) {
	SetConnections([]Provider{{ID: "c-mine", Label: "Mine", BaseURL: "https://x/v1", Protocol: "anthropic"}})
	defer SetConnections(nil)
	p, ok := Lookup("c-mine")
	if !ok || !p.Custom || New(Config{Provider: "c-mine"}).cfg.Protocol != "anthropic" {
		t.Fatalf("%+v %v", p, ok)
	}
	if len(All()) != len(Providers)+1 {
		t.Error("All misses the connection")
	}
}
