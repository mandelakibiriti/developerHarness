package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/devex/harness/store/storetest"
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

func TestTheDatabaseIsFoundUnderAnIntegrationPrefix(t *testing.T) {
	cases := []struct {
		env  []string
		want string
		ok   bool
	}{
		{[]string{"POSTGRES_URL=a", "PROD_HARNESS_POSTGRES_URL=b"}, "a", true},
		{[]string{"DATABASE_URL=d"}, "d", true},
		// production and preview each see only their own prefixed set
		{[]string{"PROD_HARNESS_POSTGRES_URL=prod", "PROD_HARNESS_POSTGRES_URL_NON_POOLING=x", "PROD_HARNESS_DATABASE_URL=y"}, "prod", true},
		{[]string{"PREVIEW_HARNESS_POSTGRES_URL=preview", "PREVIEW_HARNESS_POSTGRES_URL_NO_SSL=x"}, "preview", true},
		{[]string{"X_DATABASE_URL=only"}, "only", true},
		{[]string{"PROD_HARNESS_POSTGRES_URL=prod", "PREVIEW_HARNESS_POSTGRES_URL=preview"}, "", false}, // never guess
		{[]string{"POSTGRES_URL=", "HOME=/x"}, "", false},
	}
	for _, c := range cases {
		got, err := databaseURL(c.env)
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("%v: got %q, %v", c.env, got, err)
		}
		if err != nil && (strings.Contains(err.Error(), "=prod") || strings.Contains(err.Error(), "preview\"")) {
			t.Errorf("an error shows a value: %v", err)
		}
	}
}
