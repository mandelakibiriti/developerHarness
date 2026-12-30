package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"
)

// migrateTables are copied, in order. seq (the row number) is not copied: the target numbers its own rows,
// in the same order. Bool columns are 0/1 in SQLite and true/false in Postgres.
var migrateTables = []struct {
	name  string
	order string // "" for a table with no seq
	bools []string
}{
	{"revisions", "seq", nil},
	{"verdicts", "seq", []string{"remembered"}},
	{"runs", "seq", []string{"pass", "tampered"}},
	{"tombstones", "", nil},
	{"agent_sessions", "seq", []string{"tokens_reported"}},
	{"backups", "seq", nil},
	{"sealed", "", nil},
}

// Migrate copies the store's data from one database to another (a Postgres URL or a SQLite file). It counts
// first and writes only when apply is set, and only into an empty target, in one transaction: rows have no
// natural key to skip on, so copying twice would duplicate them. The source is only read.
func Migrate(from, to string, apply bool, w io.Writer) error {
	if from == "" || from == to {
		return errors.New("--from and --to must be two different databases")
	}
	dst, err := openDB(to) // creates the tables in an empty target
	if err != nil {
		return fmt.Errorf("target: %w", err)
	}
	defer dst.Close()
	src, err := sql.Open(driverFor(from), dsnFor(from))
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	defer src.Close()
	if err := src.Ping(); err != nil {
		return fmt.Errorf("source: %w", err)
	}
	mode := "DRY RUN (nothing is written; add --apply to copy)"
	if apply {
		mode = "APPLY"
	}
	fmt.Fprintf(w, "%s\n%-16s %8s %8s %8s\n", mode, "table", "source", "target", "copied")
	tx, err := dst.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var inTarget int
	for _, t := range migrateTables {
		var ns, nd int
		if err := src.QueryRow("SELECT COUNT(*) FROM " + t.name).Scan(&ns); err != nil {
			return fmt.Errorf("%s in the source: %w (is this a harness store's database?)", t.name, err)
		}
		if err := tx.QueryRow("SELECT COUNT(*) FROM " + t.name).Scan(&nd); err != nil {
			return fmt.Errorf("%s in the target: %w", t.name, err)
		}
		inTarget += nd
		copied := "-"
		if apply {
			if inTarget > 0 {
				return errors.New("the target already has rows: migrate into an empty database")
			}
			n, err := copyRows(src, dst, tx, t.name, t.order, t.bools)
			if err != nil {
				return fmt.Errorf("%s: %w", t.name, err)
			}
			copied = fmt.Sprint(n)
		}
		fmt.Fprintf(w, "%-16s %8d %8d %8s\n", t.name, ns, nd, copied)
	}
	if !apply {
		fmt.Fprintln(w, "\nNothing was changed.")
		return nil
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Fprintln(w, "\nDone. Point HARNESS_STORE_DB (or POSTGRES_URL) at the new database and restart the store.")
	return nil
}

func isPG(dsn string) bool {
	return strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
}

func driverFor(dsn string) string {
	if isPG(dsn) {
		return "pgx"
	}
	return "sqlite"
}

func dsnFor(dsn string) string {
	if isPG(dsn) {
		return dsn
	}
	return "file:" + dsn + "?mode=ro" // the source is never written
}

func copyRows(src *sql.DB, dst *db, tx *sql.Tx, table, order string, bools []string) (int, error) {
	q := "SELECT * FROM " + table
	if order != "" {
		q += " ORDER BY " + order
	}
	rows, err := src.Query(q)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	all, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	var cols []string
	var keep []int
	for i, c := range all {
		if c != "seq" {
			cols, keep = append(cols, c), append(keep, i)
		}
	}
	ins := dst.q(fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)", table, strings.Join(cols, ","), strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")))
	n := 0
	for rows.Next() {
		vals := make([]any, len(all))
		ptrs := make([]any, len(all))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return n, err
		}
		args := make([]any, len(keep))
		for j, i := range keep {
			v := vals[i]
			for _, b := range bools {
				if all[i] == b {
					switch x := v.(type) {
					case int64:
						if dst.pg {
							v = x != 0
						}
					case bool:
						if !dst.pg {
							v = map[bool]int64{true: 1, false: 0}[x]
						}
					}
				}
			}
			args[j] = v
		}
		if _, err := tx.Exec(ins, args...); err != nil {
			return n, err
		}
		n++
	}
	return n, rows.Err()
}
