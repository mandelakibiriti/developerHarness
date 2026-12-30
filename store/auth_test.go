package store

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/devex/harness/store/storetest"
)

// A store that keeps only the token's hash signs in the token, and nothing else; both together
// accept either, for moving from one to the other.
func TestStoreKeepsOnlyTheTokensHash(t *testing.T) {
	const other = "old-token-old-token-old-token-old"
	h := sha256.Sum256([]byte(tok))
	for _, c := range []struct {
		auth       Auth
		tok, other int
	}{
		{Auth{SHA256: hex.EncodeToString(h[:])}, 200, 401},
		{Auth{Token: other, SHA256: hex.EncodeToString(h[:])}, 200, 200},
	} {
		s, err := NewAuth(storetest.DSN(t), c.auth)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(s)
		for _, x := range []struct {
			want   int
			bearer string
		}{{c.tok, tok}, {c.other, other}} {
			want, bearer := x.want, x.bearer
			req, _ := http.NewRequest("GET", srv.URL+"/api/backups", nil)
			req.Header.Set("Authorization", "Bearer "+bearer)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != want {
				t.Errorf("%+v with %q: %d, want %d", c.auth.Token != "", bearer[:4], res.StatusCode, want)
			}
		}
		srv.Close()
		s.Close()
	}
	for _, a := range []Auth{{}, {SHA256: "zz"}, {Token: "short"}} {
		if _, err := NewAuth(storetest.DSN(t), a); err == nil {
			t.Errorf("accepted %+v", a)
		}
	}
}
