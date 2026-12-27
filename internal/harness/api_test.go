package harness

import "testing"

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
