package harness

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A reasoning model may answer, doubt itself in prose, answer again, and
// run out of tokens in a third copy: the complete answer is still used.
func TestExtractJSONTakesACompleteObjectFromARamblingReply(t *testing.T) {
	answer := `{"files":[{"name":"architecture.md","content":"# A\nuses {braces}"}]}`
	reply := answer + "\n\nWait, I need to check the escaping {like this}. Let me rewrite it.\n\n" + answer + "\n\nAlso " + `{"files":[{"name":"architecture.md","content":"# A`
	raw, err := extractJSON(reply)
	if err != nil || string(raw) != answer {
		t.Fatalf("got %q, %v", raw, err)
	}
	if raw, _ := extractJSON("```json\n" + answer + "\n```"); string(raw) != answer {
		t.Errorf("fenced: %q", raw)
	}
	if _, err := extractJSON(`{"files":[{"name":"a.md","content":"cut off`); err == nil {
		t.Error("a reply cut off with no complete object should fail")
	}
}

// A reasoning model that thinks until its budget runs out is asked once more
// with thinking off (chat_template_kwargs enable_thinking: false).
func TestAReasoningModelOutOfBudgetIsAskedAgainWithoutThinking(t *testing.T) {
	var bodies []string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if !strings.Contains(string(b), `"enable_thinking":false`) {
			w.Write([]byte(`{"choices":[{"message":{"content":"","reasoning_content":"hmm..."}}],"usage":{"completion_tokens":4096}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"the answer"}}]}`))
	}))
	defer mock.Close()
	h, _, _ := capturingRuntime(t)
	serveJSON(h, http.MethodPut, "/api/llm", `{"provider":"nvidia","model":"r","base_url":"`+mock.URL+`/v1","api_key":"sk"}`)
	rec := serveJSON(h, http.MethodPost, "/api/chat", `{"messages":[{"role":"user","content":"hi"}]}`)
	if len(bodies) != 2 || !strings.Contains(rec.Body.String(), "the answer") {
		t.Fatalf("%d calls; %d %s", len(bodies), rec.Code, rec.Body)
	}
}
