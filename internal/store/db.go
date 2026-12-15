// Package store is the remote standards store: a protobuf API (Connect, so gRPC,
// gRPC-Web and plain JSON over HTTP all work) and an HTML view over one SQLite file.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	_ "modernc.org/sqlite" // pure Go, so the image needs no C toolchain

	pb "github.com/devex/harness/internal/store/storev1"
)

const schema = `
CREATE TABLE IF NOT EXISTS revisions (
  seq INTEGER PRIMARY KEY, project TEXT NOT NULL, revision TEXT NOT NULL, created_at TEXT NOT NULL, items TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS revisions_by_project ON revisions(project, seq);
CREATE TABLE IF NOT EXISTS verdicts (
  seq INTEGER PRIMARY KEY, project TEXT NOT NULL, id TEXT NOT NULL, gate TEXT NOT NULL, result TEXT NOT NULL,
  key TEXT NOT NULL, seconds REAL NOT NULL, at TEXT NOT NULL, remembered INTEGER NOT NULL, UNIQUE(project, id));
CREATE INDEX IF NOT EXISTS verdicts_by_gate ON verdicts(project, gate, seq);`

// errNotFound: no such project or revision.
var errNotFound = errors.New("no such project or revision")

type db struct{ *sql.DB }

func openDB(path string) (*db, error) {
	d, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	// shortcut: one connection, so one SQLite writer at a time; move to Postgres if several instances must share it.
	d.SetMaxOpenConns(1)
	if _, err := d.Exec(schema); err != nil {
		d.Close()
		return nil, err
	}
	return &db{d}, nil
}

type item struct {
	Kind     pb.Kind `json:"kind"`
	ID       string  `json:"id"`
	Markdown string  `json:"markdown"`
}

func (d *db) publish(ctx context.Context, project string, items []*pb.Item) (rev string, created bool, err error) {
	rows := make([]item, len(items))
	for i, it := range items {
		rows[i] = item{it.Kind, it.Id, it.Markdown}
	}
	j, err := json.Marshal(rows)
	if err != nil {
		return "", false, err
	}
	sum := sha256.Sum256(j)
	rev = hex.EncodeToString(sum[:8])
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	var latest string
	err = tx.QueryRowContext(ctx, `SELECT revision FROM revisions WHERE project=? ORDER BY seq DESC LIMIT 1`, project).Scan(&latest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	if latest == rev {
		return rev, false, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO revisions(project, revision, created_at, items) VALUES(?,?,?,?)`,
		project, rev, time.Now().UTC().Format(time.RFC3339), string(j)); err != nil {
		return "", false, err
	}
	return rev, true, tx.Commit()
}

func (d *db) standards(ctx context.Context, project, revision string) (*pb.GetStandardsResponse, error) {
	var out pb.GetStandardsResponse
	var j string
	err := d.QueryRowContext(ctx, `SELECT revision, created_at, items FROM revisions
		WHERE project=? AND (?='' OR revision=?) ORDER BY seq DESC LIMIT 1`, project, revision, revision).Scan(&out.Revision, &out.CreatedAt, &j)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	var rows []item
	if err := json.Unmarshal([]byte(j), &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out.Items = append(out.Items, &pb.Item{Kind: r.Kind, Id: r.ID, Markdown: r.Markdown})
	}
	return &out, nil
}

func (d *db) projects(ctx context.Context) ([]*pb.Project, error) {
	rows, err := d.QueryContext(ctx, `SELECT project, revision, created_at FROM revisions
		WHERE seq IN (SELECT max(seq) FROM revisions GROUP BY project) ORDER BY project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Project
	for rows.Next() {
		p := &pb.Project{}
		if err := rows.Scan(&p.Name, &p.Revision, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *db) record(ctx context.Context, project string, vs []*pb.Verdict) (int32, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var added int64
	for _, v := range vs {
		r, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO verdicts(project,id,gate,result,key,seconds,at,remembered) VALUES(?,?,?,?,?,?,?,?)`,
			project, v.Id, v.Gate, v.Result, v.Key, v.Seconds, v.At, v.Remembered)
		if err != nil {
			return 0, err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return 0, err
		}
		added += n
	}
	return int32(added), tx.Commit()
}

func (d *db) verdicts(ctx context.Context, project, gate string, limit int32) ([]*pb.Verdict, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `SELECT id,gate,result,key,seconds,at,remembered FROM verdicts
		WHERE project=? AND (?='' OR gate=?) ORDER BY at DESC, seq DESC LIMIT ?`, project, gate, gate, min(limit, 1000))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*pb.Verdict
	for rows.Next() {
		v := &pb.Verdict{}
		if err := rows.Scan(&v.Id, &v.Gate, &v.Result, &v.Key, &v.Seconds, &v.At, &v.Remembered); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type gateStat struct {
	Last, At                    string
	Pass, Fail, Unknown, Reused int
}

// stats summarises every gate of a project over its whole history.
func (d *db) stats(ctx context.Context, project string) (map[string]gateStat, error) {
	rows, err := d.QueryContext(ctx, `SELECT gate, result, remembered, at FROM verdicts WHERE project=? ORDER BY at, seq`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]gateStat{}
	for rows.Next() {
		var gate, result, at string
		var remembered bool
		if err := rows.Scan(&gate, &result, &remembered, &at); err != nil {
			return nil, err
		}
		s := out[gate]
		s.Last, s.At = result, at
		switch {
		case remembered:
			s.Reused++
		case result == "pass":
			s.Pass++
		case result == "fail":
			s.Fail++
		default:
			s.Unknown++
		}
		out[gate] = s
	}
	return out, rows.Err()
}
