// Package storetest gives store tests a database: a temp SQLite file, or, when
// HARNESS_TEST_PG holds a Postgres URL, a fresh schema in it that is dropped afterwards.
package storetest

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// DSN returns a store database that is empty and private to t.
func DSN(t *testing.T) string {
	t.Helper()
	base := os.Getenv("HARNESS_TEST_PG")
	if base == "" {
		return filepath.Join(t.TempDir(), "s.db")
	}
	schema := fmt.Sprintf("t_%d", time.Now().UnixNano())
	d, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Exec("DROP SCHEMA " + schema + " CASCADE"); d.Close() })
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return strings.Replace(u.String(), "%2C", ",", -1)
}
