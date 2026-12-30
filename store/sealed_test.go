package store

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/devex/harness/store/storetest"
)

func blob(seq uint64, body string) []byte {
	b := binary.BigEndian.AppendUint64([]byte(sessionsMagic), seq)
	return append(b, bytes.Repeat([]byte{1}, 12+16)...) // nonce and tag: the store never opens it
}

// The store keeps the newest sealed summary per project and refuses an older one over it.
func TestSealedKeepsTheNewest(t *testing.T) {
	s, err := New(storetest.DSN(t), tok)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	t.Cleanup(func() { srv.Close(); s.Close() }) // Windows cannot remove an open database file
	do := func(method, path string, body []byte) (int, []byte) {
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b
	}
	if code, _ := do("GET", "/v1/sealed/p/sessions", nil); code != 404 {
		t.Fatalf("none yet: %d", code)
	}
	if code, b := do("GET", "/v1/health", nil); code != 200 || string(b) != `{"v":1}` {
		t.Fatalf("health: %d %s", code, b)
	}
	if code, _ := do("PUT", "/v1/sealed/p/sessions", blob(5, "a")); code != 200 {
		t.Fatalf("first: %d", code)
	}
	if code, _ := do("PUT", "/v1/sealed/p/sessions", blob(5, "replay")); code != 409 {
		t.Fatalf("a replay is refused: %d", code)
	}
	if code, _ := do("PUT", "/v1/sealed/p/sessions", blob(4, "older")); code != 409 {
		t.Fatalf("an older one is refused: %d", code)
	}
	newer := blob(9, "b")
	if code, _ := do("PUT", "/v1/sealed/p/sessions", newer); code != 200 {
		t.Fatalf("newer: %d", code)
	}
	if code, b := do("GET", "/v1/sealed/p/sessions", nil); code != 200 || !bytes.Equal(b, newer) {
		t.Fatalf("the newest is kept: %d", code)
	}
	for _, bad := range [][]byte{[]byte("plain text"), blob(0, ""), append([]byte("HBK1"), make([]byte, 40)...)} {
		if code, _ := do("PUT", "/v1/sealed/p/sessions", bad); code != 400 {
			t.Errorf("accepted %q: %d", bad[:4], code)
		}
	}
	if code, _ := do("PUT", "/v1/sealed/a%2Fb/sessions", blob(10, "")); code == 200 {
		t.Error("a bad project name was accepted")
	}
	if code, _ := do("GET", "/v1/sealed/other/sessions", nil); code != 404 {
		t.Error("projects are separate")
	}
}
