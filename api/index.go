// Package handler is the standards store as a Vercel function: the same API and view
// as cmd/harness-store, on Postgres, because a function's disk does not persist.
// Settings: POSTGRES_URL (set by Vercel's Neon integration; with a custom prefix,
// PREFIX_POSTGRES_URL) and HARNESS_STORE_TOKEN or HARNESS_STORE_TOKEN_SHA256.
package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/devex/harness/store"
)

var (
	once sync.Once
	srv  *store.Server
	err  error
)

// Handler serves every path (vercel.json rewrites all of them here).
func Handler(w http.ResponseWriter, r *http.Request) {
	once.Do(func() {
		var dsn string
		if dsn, err = databaseURL(os.Environ()); err == nil {
			srv, err = store.NewAuth(dsn, store.AuthFromEnv())
		}
	})
	if err != nil {
		log.Print("store: ", err) // names only, never values
		http.Error(w, "store is not configured: check POSTGRES_URL and HARNESS_STORE_TOKEN or HARNESS_STORE_TOKEN_SHA256", http.StatusInternalServerError)
		return
	}
	srv.ServeHTTP(w, r)
}

// databaseURL finds the store's database. POSTGRES_URL or DATABASE_URL wins.
// Otherwise a Neon integration connected with a custom prefix sets
// PREFIX_POSTGRES_URL: each Vercel environment sees only its own, so the one
// such variable is used, and more than one is refused rather than guessed.
func databaseURL(environ []string) (string, error) {
	vars := map[string]string{}
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && v != "" {
			vars[k] = v
		}
	}
	for _, k := range []string{"POSTGRES_URL", "DATABASE_URL"} {
		if v := vars[k]; v != "" {
			return v, nil
		}
	}
	for _, suffix := range []string{"_POSTGRES_URL", "_DATABASE_URL"} {
		var names []string
		for k := range vars {
			if strings.HasSuffix(k, suffix) {
				names = append(names, k)
			}
		}
		switch len(names) {
		case 0:
			continue
		case 1:
			return vars[names[0]], nil
		}
		sort.Strings(names)
		return "", fmt.Errorf("several databases are set (%s): keep one per environment or set POSTGRES_URL", strings.Join(names, ", "))
	}
	return "", errors.New("no database: set POSTGRES_URL or connect a Neon database")
}
