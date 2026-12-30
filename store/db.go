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
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite" // pure Go, so the image needs no C toolchain

	pb "github.com/devex/harness/store/storev1"
)

// schema is portable across SQLite and Postgres except the auto-increment column.
const schema = `
CREATE TABLE IF NOT EXISTS revisions (
  seq {SEQ}, project TEXT NOT NULL, revision TEXT NOT NULL, created_at TEXT NOT NULL, items TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS revisions_by_project ON revisions(project, seq);
CREATE TABLE IF NOT EXISTS verdicts (
  seq {SEQ}, project TEXT NOT NULL, id TEXT NOT NULL, gate TEXT NOT NULL, result TEXT NOT NULL,
  key TEXT NOT NULL, seconds DOUBLE PRECISION NOT NULL, at TEXT NOT NULL, remembered {BOOL} NOT NULL, UNIQUE(project, id));
CREATE INDEX IF NOT EXISTS verdicts_by_gate ON verdicts(project, gate, seq);
CREATE TABLE IF NOT EXISTS runs (
  seq {SEQ}, project TEXT NOT NULL, id TEXT NOT NULL, task TEXT NOT NULL, version TEXT NOT NULL, pass {BOOL} NOT NULL,
  score DOUBLE PRECISION NOT NULL, seconds DOUBLE PRECISION NOT NULL, tokens_in INTEGER NOT NULL, tokens_out INTEGER NOT NULL,
  tampered {BOOL} NOT NULL, guard_blocks INTEGER NOT NULL, at TEXT NOT NULL, UNIQUE(project, id));
CREATE INDEX IF NOT EXISTS runs_by_version ON runs(version);
CREATE TABLE IF NOT EXISTS tombstones (project TEXT PRIMARY KEY, at TEXT NOT NULL);`

// errNotFound: no such project or revision. errDeleted: the project was deleted and not allowed back.
var (
	errNotFound = errors.New("no such project or revision")
	errDeleted  = errors.New("this project was deleted from the store; an administrator must run `harness store allow` before it can publish again")
)

func (d *db) deleted(ctx context.Context, project string) error {
	var n int
	if err := d.QueryRowContext(ctx, d.q(`SELECT COUNT(*) FROM tombstones WHERE project=?`), project).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return errDeleted
	}
	return nil
}

func (d *db) allow(ctx context.Context, project string) error {
	_, err := d.ExecContext(ctx, d.q(`DELETE FROM tombstones WHERE project=?`), project)
	return err
}

type db struct {
	*sql.DB
	pg bool
}

// openDB opens a Postgres URL (postgres://...) or, otherwise, a SQLite file.
func openDB(dsn string) (*db, error) {
	pg := strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
	var (
		d   *sql.DB
		err error
	)
	seq, boolean, blob := "INTEGER PRIMARY KEY", "INTEGER", "BLOB"
	if pg {
		d, err = sql.Open("pgx", dsn)
		if err == nil {
			d.SetMaxOpenConns(4) // a serverless instance must not hold many of a small database's connections
			d.SetConnMaxIdleTime(30 * time.Second)
		}
		seq, boolean, blob = "BIGSERIAL PRIMARY KEY", "BOOLEAN", "BYTEA"
	} else {
		d, err = sql.Open("sqlite", "file:"+dsn+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate")
		// shortcut: one SQLite connection, so one writer at a time; use Postgres when several instances must share it.
		if err == nil {
			d.SetMaxOpenConns(1)
		}
	}
	if err != nil {
		return nil, err
	}
	ddl := strings.NewReplacer("{SEQ}", seq, "{BOOL}", boolean, "{BLOB}", blob).Replace(schema + ";" + sessionSchema + ";" + backupSchema + ";" + sealedSchema)
	for _, st := range strings.Split(ddl, ";") { // pgx runs one statement per call
		if strings.TrimSpace(st) == "" {
			continue
		}
		if _, err := d.Exec(st); err != nil {
			d.Close()
			return nil, err
		}
	}
	return &db{d, pg}, nil
}

// q rewrites ? placeholders as $1, $2... for Postgres.
func (d *db) q(s string) string {
	if !d.pg {
		return s
	}
	var b strings.Builder
	n := 0
	for _, c := range s {
		if c == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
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
	err = tx.QueryRowContext(ctx, d.q(`SELECT revision FROM revisions WHERE project=? ORDER BY seq DESC LIMIT 1`), project).Scan(&latest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	if latest == rev {
		return rev, false, nil
	}
	if _, err := tx.ExecContext(ctx, d.q(`INSERT INTO revisions(project, revision, created_at, items) VALUES(?,?,?,?)`),
		project, rev, time.Now().UTC().Format(time.RFC3339), string(j)); err != nil {
		return "", false, err
	}
	return rev, true, tx.Commit()
}

func (d *db) standards(ctx context.Context, project, revision string) (*pb.GetStandardsResponse, error) {
	var out pb.GetStandardsResponse
	var j string
	err := d.QueryRowContext(ctx, d.q(`SELECT revision, created_at, items FROM revisions
		WHERE project=? AND (CAST(? AS TEXT)='' OR revision=?) ORDER BY seq DESC LIMIT 1`), project, revision, revision).Scan(&out.Revision, &out.CreatedAt, &j)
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
	rows, err := d.QueryContext(ctx, d.q(`SELECT project, revision, created_at FROM revisions
		WHERE seq IN (SELECT max(seq) FROM revisions GROUP BY project) ORDER BY project`))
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
		r, err := tx.ExecContext(ctx, d.q(`INSERT INTO verdicts(project,id,gate,result,key,seconds,at,remembered) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`),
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
	rows, err := d.QueryContext(ctx, d.q(`SELECT id,gate,result,key,seconds,at,remembered FROM verdicts
		WHERE project=? AND (CAST(? AS TEXT)='' OR gate=?) ORDER BY at DESC, seq DESC LIMIT ?`), project, gate, gate, min(limit, 1000))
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
	rows, err := d.QueryContext(ctx, d.q(`SELECT gate, result, remembered, at FROM verdicts WHERE project=? ORDER BY at, seq`), project)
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

func (d *db) recordRuns(ctx context.Context, project string, rs []*pb.Run) (int32, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var added int64
	for _, r := range rs {
		res, err := tx.ExecContext(ctx, d.q(`INSERT INTO runs(project,id,task,version,pass,score,seconds,tokens_in,tokens_out,tampered,guard_blocks,at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`),
			project, r.Id, r.Task, r.HarnessVersion, r.Pass, r.Score, r.Seconds, r.TokensIn, r.TokensOut, r.Tampered, r.GuardBlocks, r.At)
		if err != nil {
			return 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, err
		}
		added += n
	}
	return int32(added), tx.Commit()
}

// deleteProject removes everything stored for a project, atomically.
func (d *db) deleteProject(ctx context.Context, project string) (*pb.DeleteProjectResponse, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	count := func(table string) (int32, error) {
		r, err := tx.ExecContext(ctx, d.q("DELETE FROM "+table+" WHERE project=?"), project)
		if err != nil {
			return 0, err
		}
		n, err := r.RowsAffected()
		return int32(n), err
	}
	var out pb.DeleteProjectResponse
	if out.Revisions, err = count("revisions"); err != nil {
		return nil, err
	}
	if out.Verdicts, err = count("verdicts"); err != nil {
		return nil, err
	}
	if _, err = count("sealed"); err != nil {
		return nil, err
	}
	if out.Runs, err = count("runs"); err != nil {
		return nil, err
	}
	if out.Sessions, err = count("agent_sessions"); err != nil {
		return nil, err
	}
	if out.Revisions == 0 && out.Verdicts == 0 && out.Runs == 0 && out.Sessions == 0 {
		return nil, errNotFound
	}
	if _, err := tx.ExecContext(ctx, d.q(`INSERT INTO tombstones(project, at) VALUES(?,?) ON CONFLICT DO NOTHING`), project, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return nil, err
	}
	return &out, tx.Commit()
}

// insights pools every project. A gate's flaky count is the trees on which the
// same check both passed and failed: a failure there says nothing about the code.
func (d *db) insights(ctx context.Context) (*pb.GetInsightsResponse, error) {
	var out pb.GetInsightsResponse
	flaky := map[string]int32{}
	rows, err := d.QueryContext(ctx, `SELECT gate, COUNT(*) FROM (SELECT gate, key FROM verdicts
		WHERE NOT remembered AND result IN ('pass','fail') GROUP BY gate, key HAVING COUNT(DISTINCT result) > 1) f GROUP BY gate`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var g string
		var n int32
		if err := rows.Scan(&g, &n); err != nil {
			rows.Close()
			return nil, err
		}
		flaky[g] = n
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}

	rows, err = d.QueryContext(ctx, `SELECT gate, COUNT(DISTINCT project),
		SUM(CASE WHEN remembered THEN 0 ELSE 1 END),
		SUM(CASE WHEN NOT remembered AND result = 'fail' THEN 1 ELSE 0 END),
		SUM(CASE WHEN NOT remembered AND result = 'unknown' THEN 1 ELSE 0 END),
		SUM(CASE WHEN remembered THEN 1 ELSE 0 END),
		COALESCE(AVG(CASE WHEN remembered THEN NULL ELSE seconds END), 0)
		FROM verdicts GROUP BY gate ORDER BY 3 DESC, gate LIMIT 100`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		g := &pb.GateInsight{}
		if err := rows.Scan(&g.Gate, &g.Projects, &g.Ran, &g.Failed, &g.Unknown, &g.Reused, &g.MeanSeconds); err != nil {
			rows.Close()
			return nil, err
		}
		g.Flaky = flaky[g.Gate]
		out.Gates = append(out.Gates, g)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}

	rows, err = d.QueryContext(ctx, `SELECT version, COUNT(DISTINCT project), COUNT(*), SUM(CASE WHEN pass THEN 1 ELSE 0 END), AVG(score), AVG(seconds)
		FROM runs GROUP BY version ORDER BY 3 DESC, version LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		v := &pb.VersionInsight{}
		if err := rows.Scan(&v.HarnessVersion, &v.Projects, &v.Runs, &v.Passed, &v.MeanScore, &v.MeanSeconds); err != nil {
			return nil, err
		}
		out.Versions = append(out.Versions, v)
	}
	return &out, rows.Err()
}
