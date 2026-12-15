package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/devex/harness/internal/store/storetest"
)

func TestHandlerServesTheStoreFromTheEnvironment(t *testing.T) {
	t.Setenv("POSTGRES_URL", storetest.DSN(t)) // sqlite unless HARNESS_TEST_PG is set
	t.Setenv("HARNESS_STORE_TOKEN", "vercel-token-vercel-token-vercel")
	once, srv, err = sync.Once{}, nil, nil
	// Windows cannot delete the temp dir while the database file is open.
	t.Cleanup(func() {
		if srv != nil {
			srv.Close()
		}
	})
	get := func(path, token string) int {
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.SetBasicAuth("x", token)
		}
		w := httptest.NewRecorder()
		Handler(w, r)
		return w.Code
	}
	if c := get("/healthz", ""); c != 200 {
		t.Fatal("healthz", c)
	}
	if c := get("/", ""); c != http.StatusUnauthorized {
		t.Fatal("open view", c)
	}
	if c := get("/", "vercel-token-vercel-token-vercel"); c != 200 {
		t.Fatal("signed in", c)
	}
}

func TestHandlerRefusesToRunUnconfigured(t *testing.T) {
	t.Setenv("POSTGRES_URL", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("HARNESS_STORE_TOKEN", "")
	once, srv, err = sync.Once{}, nil, nil
	w := httptest.NewRecorder()
	Handler(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "postgres") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
