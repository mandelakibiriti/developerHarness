// Package handler is the standards store as a Vercel function: the same API and view
// as cmd/harness-store, on Postgres, because a function's disk does not persist.
// Settings: POSTGRES_URL (set by Vercel's Neon integration) and HARNESS_STORE_TOKEN.
package handler

import (
	"net/http"
	"os"
	"sync"

	"github.com/devex/harness/internal/store"
)

var (
	once sync.Once
	srv  *store.Server
	err  error
)

// Handler serves every path (vercel.json rewrites all of them here).
func Handler(w http.ResponseWriter, r *http.Request) {
	once.Do(func() {
		dsn := os.Getenv("POSTGRES_URL")
		if dsn == "" {
			dsn = os.Getenv("DATABASE_URL")
		}
		srv, err = store.New(dsn, os.Getenv("HARNESS_STORE_TOKEN"))
	})
	if err != nil {
		http.Error(w, "store is not configured: check POSTGRES_URL and HARNESS_STORE_TOKEN", http.StatusInternalServerError)
		return
	}
	srv.ServeHTTP(w, r)
}
