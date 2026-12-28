// Package localdb runs a private Postgres for the hub's history: every chat
// and every logged event, searchable, on this machine.
//
// The files stay the record (.harness/chats.jsonl, events.jsonl); the
// database mirrors them so earlier chats can be found and resumed. The
// cluster lives in .harness/pg, answers only on a Unix socket in that folder
// (no TCP port), and is reached by the user who owns it.
package localdb

import (
	"bufio"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" database/sql driver
)

// Bin finds a Postgres install's bin folder (initdb, pg_ctl): HARNESS_PG_BIN,
// PATH, then where Homebrew and Postgres.app put it. "" when there is none.
func Bin() string {
	if d := os.Getenv("HARNESS_PG_BIN"); d != "" {
		return d
	}
	if p, err := exec.LookPath("pg_ctl"); err == nil {
		return filepath.Dir(p)
	}
	var globs []string
	switch runtime.GOOS {
	case "darwin":
		globs = []string{"/opt/homebrew/opt/postgresql*/bin", "/usr/local/opt/postgresql*/bin", "/Applications/Postgres.app/Contents/Versions/latest/bin"}
	case "linux":
		globs = []string{"/usr/lib/postgresql/*/bin"}
	}
	for _, g := range globs {
		m, _ := filepath.Glob(g)
		sort.Sort(sort.Reverse(sort.StringSlice(m))) // the newest version first
		for _, d := range m {
			if _, err := os.Stat(filepath.Join(d, "pg_ctl")); err == nil {
				return d
			}
		}
	}
	return ""
}

type DB struct {
	*sql.DB
	bin, data, sock string
}

const schema = `
CREATE TABLE IF NOT EXISTS chats (call TEXT PRIMARY KEY, at TIMESTAMPTZ NOT NULL, purpose TEXT NOT NULL, provider TEXT NOT NULL,
  model TEXT NOT NULL, mode TEXT NOT NULL, messages JSONB NOT NULL, reply TEXT NOT NULL, raw JSONB NOT NULL);
CREATE INDEX IF NOT EXISTS chats_by_at ON chats(at DESC);
CREATE TABLE IF NOT EXISTS events (id TEXT PRIMARY KEY, at TIMESTAMPTZ, ev TEXT NOT NULL, tool TEXT NOT NULL, raw JSONB NOT NULL);
CREATE INDEX IF NOT EXISTS events_by_at ON events(at DESC);
CREATE TABLE IF NOT EXISTS mirrored (file TEXT PRIMARY KEY, bytes BIGINT NOT NULL)`

// Open starts (creating it the first time) the cluster in dir and connects.
func Open(ctx context.Context, bin, dir string) (*DB, error) {
	if runtime.GOOS == "windows" {
		return nil, errors.New("the history database needs Unix sockets; on Windows the history stays in the .harness files")
	}
	if bin == "" {
		return nil, errors.New("no Postgres found: install it (brew install postgresql) or set HARNESS_PG_BIN to its bin folder")
	}
	data := filepath.Join(dir, "data")
	sock := dir
	if len(sock)+len("/.s.PGSQL.5432") > 100 { // a Unix socket path is short; use a private folder in the temp dir
		sum := sha256.Sum256([]byte(dir))
		sock = filepath.Join(os.TempDir(), "harness-pg-"+hex.EncodeToString(sum[:4]))
	}
	for _, d := range []string{dir, sock} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, err
		}
		_ = os.Chmod(d, 0o700)
	}
	run := func(name string, args ...string) error {
		cmd := exec.CommandContext(ctx, filepath.Join(bin, name), args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v: %s", name, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if _, err := os.Stat(filepath.Join(data, "PG_VERSION")); err != nil {
		// trust is safe here: nothing listens on TCP, and the socket's folder is the owner's alone
		if err := run("initdb", "-D", data, "-U", "harness", "-A", "trust", "-E", "UTF8", "--no-instructions"); err != nil {
			return nil, err
		}
	}
	if exec.CommandContext(ctx, filepath.Join(bin, "pg_ctl"), "status", "-D", data).Run() != nil {
		opts := fmt.Sprintf("-c listen_addresses='' -k %s -c unix_socket_permissions=0700", sock)
		if err := run("pg_ctl", "start", "-w", "-t", "30", "-D", data, "-l", filepath.Join(dir, "postgres.log"), "-o", opts); err != nil {
			return nil, err
		}
	}
	d, err := sql.Open("pgx", "host="+sock+" user=harness dbname=postgres sslmode=disable")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(4)
	for _, st := range strings.Split(schema, ";") {
		if _, err := d.ExecContext(ctx, st); err != nil {
			d.Close()
			return nil, err
		}
	}
	return &DB{DB: d, bin: bin, data: data, sock: sock}, nil
}

// Stop closes the connections and shuts the cluster down.
func (d *DB) Stop() error {
	d.DB.Close()
	out, err := exec.Command(filepath.Join(d.bin, "pg_ctl"), "stop", "-m", "fast", "-D", d.data).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pg_ctl stop: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Mirror copies what was appended to chats.jsonl and events.jsonl in home
// since the last call. Lines already there are skipped, so it is safe to rerun.
func (d *DB) Mirror(ctx context.Context, home string) (chats, events int, err error) {
	if chats, err = d.mirrorFile(ctx, filepath.Join(home, "chats.jsonl"), d.InsertChat); err != nil {
		return
	}
	events, err = d.mirrorFile(ctx, filepath.Join(home, "events.jsonl"), d.InsertEvent)
	return
}

func (d *DB) mirrorFile(ctx context.Context, path string, insert func(context.Context, []byte) (bool, error)) (int, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var done int64
	_ = d.QueryRowContext(ctx, `SELECT bytes FROM mirrored WHERE file = $1`, filepath.Base(path)).Scan(&done)
	if st, err := f.Stat(); err == nil && st.Size() < done {
		done = 0 // the file was replaced: go through it again (inserts skip what is there)
	}
	if _, err := f.Seek(done, 0); err != nil {
		return 0, err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	n := 0
	for {
		line, err := r.ReadBytes('\n')
		if err != nil { // a partial last line waits for the next run
			break
		}
		done += int64(len(line))
		if ok, err := insert(ctx, line); err != nil {
			return n, err
		} else if ok {
			n++
		}
	}
	_, err = d.ExecContext(ctx, `INSERT INTO mirrored(file, bytes) VALUES($1, $2) ON CONFLICT (file) DO UPDATE SET bytes = EXCLUDED.bytes`, filepath.Base(path), done)
	return n, err
}

// InsertChat stores one chats.jsonl line; false when it was already there or is not a chat.
func (d *DB) InsertChat(ctx context.Context, line []byte) (bool, error) {
	var c struct {
		Call, Purpose, Provider, Model, Mode, Reply string
		T                                           time.Time
		Messages                                    json.RawMessage
	}
	if json.Unmarshal(line, &c) != nil || c.Call == "" {
		return false, nil
	}
	if len(c.Messages) == 0 {
		c.Messages = json.RawMessage("[]")
	}
	res, err := d.ExecContext(ctx, `INSERT INTO chats(call, at, purpose, provider, model, mode, messages, reply, raw) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (call) DO NOTHING`,
		c.Call, c.T, c.Purpose, c.Provider, c.Model, c.Mode, string(c.Messages), c.Reply, strings.TrimSpace(string(line)))
	if err != nil {
		return false, err
	}
	k, _ := res.RowsAffected()
	return k > 0, nil
}

// InsertEvent stores one events.jsonl line, keyed by its content.
func (d *DB) InsertEvent(ctx context.Context, line []byte) (bool, error) {
	line = []byte(strings.TrimSpace(string(line)))
	var e struct {
		T    *time.Time
		Ev   string
		Tool string
	}
	if json.Unmarshal(line, &e) != nil || e.Ev == "" {
		return false, nil
	}
	sum := sha256.Sum256(line)
	res, err := d.ExecContext(ctx, `INSERT INTO events(id, at, ev, tool, raw) VALUES($1,$2,$3,$4,$5) ON CONFLICT (id) DO NOTHING`,
		hex.EncodeToString(sum[:16]), e.T, e.Ev, e.Tool, string(line))
	if err != nil {
		return false, err
	}
	k, _ := res.RowsAffected()
	return k > 0, nil
}

// Chat is one entry of the history list.
type Chat struct {
	Call    string    `json:"call"`
	At      time.Time `json:"at"`
	Purpose string    `json:"purpose"`
	Model   string    `json:"model"`
	Mode    string    `json:"mode"`
	Asked   string    `json:"asked"` // the first thing asked, cut short
	Turns   int       `json:"turns"`
}

// Chats lists the newest chats, those whose text contains q when it is set.
func (d *DB) Chats(ctx context.Context, q string, limit int) ([]Chat, error) {
	rows, err := d.QueryContext(ctx, `SELECT call, at, purpose, model, mode,
		  left(coalesce((SELECT m->>'content' FROM jsonb_array_elements(messages) m WHERE m->>'role' = 'user' LIMIT 1), ''), 160),
		  jsonb_array_length(messages)
		FROM chats WHERE $1 = '' OR messages::text ILIKE '%' || $1 || '%' OR reply ILIKE '%' || $1 || '%'
		ORDER BY at DESC LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Chat{}
	for rows.Next() {
		var c Chat
		if err := rows.Scan(&c.Call, &c.At, &c.Purpose, &c.Model, &c.Mode, &c.Asked, &c.Turns); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Counts says how much history the database holds.
func (d *DB) Counts(ctx context.Context) (chats, events int) {
	_ = d.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM chats), (SELECT count(*) FROM events)`).Scan(&chats, &events)
	return
}

// Export returns every chat and event line, for a backup.
func (d *DB) Export(ctx context.Context) (chats, events [][]byte, err error) {
	read := func(q string) ([][]byte, error) {
		rows, err := d.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out [][]byte
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return nil, err
			}
			out = append(out, []byte(s))
		}
		return out, rows.Err()
	}
	if chats, err = read(`SELECT raw::text FROM chats ORDER BY at`); err == nil {
		events, err = read(`SELECT raw::text FROM events ORDER BY at`)
	}
	return
}
