package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// --- Encrypted backups of a hub's chats and logs ---
//
// The hub encrypts before it sends: the store keeps opaque bytes and never
// sees a key. The newest keepBackups per project are kept. The owner column
// stays for the rows accounts wrote before the planner moved out: they are
// not read or deleted here.
//
//	PUT /api/backups/{project}         the body is the archive
//	GET /api/backups/{project}         [{id, at, size}] newest first
//	GET /api/backups/{project}/{id}    the archive

const backupSchema = `
CREATE TABLE IF NOT EXISTS backups (
  seq {SEQ}, owner TEXT NOT NULL, project TEXT NOT NULL, at TEXT NOT NULL, size BIGINT NOT NULL, data {BLOB} NOT NULL);
CREATE INDEX IF NOT EXISTS backups_by_owner ON backups(owner, project, seq)`

const (
	maxBackup   = 4 << 20 // under a serverless function's request limit
	keepBackups = 20
)

func (s *Server) putBackup(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("project")
	if !ValidName(project) {
		http.Error(w, "bad project", http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBackup))
	if err != nil || len(data) == 0 {
		http.Error(w, "the archive is empty or over 4 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	o, ctx, d := "", r.Context(), s.db
	var id int64
	at := time.Now().UTC().Format(time.RFC3339)
	if d.pg {
		err = d.QueryRowContext(ctx, `INSERT INTO backups(owner, project, at, size, data) VALUES($1,$2,$3,$4,$5) RETURNING seq`, o, project, at, len(data), data).Scan(&id)
	} else {
		var res sql.Result
		if res, err = d.ExecContext(ctx, `INSERT INTO backups(owner, project, at, size, data) VALUES(?,?,?,?,?)`, o, project, at, len(data), data); err == nil {
			id, err = res.LastInsertId()
		}
	}
	if err == nil { // keep the newest few
		_, err = d.ExecContext(ctx, d.q(`DELETE FROM backups WHERE owner = ? AND project = ? AND seq NOT IN
			(SELECT seq FROM backups WHERE owner = ? AND project = ? ORDER BY seq DESC LIMIT `+strconv.Itoa(keepBackups)+`)`), o, project, o, project)
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": id, "at": at, "size": len(data)})
}

// backupProjects lists the projects that have backups, with how many, how big and when the newest was made.
func (s *Server) backupProjects(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), s.db.q(`SELECT project, COUNT(*), SUM(size), MAX(at) FROM backups WHERE owner = ? GROUP BY project ORDER BY MAX(at) DESC`), "")
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	type entry struct {
		Project string `json:"project"`
		Count   int    `json:"count"`
		Bytes   int64  `json:"bytes"`
		Latest  string `json:"latest"`
	}
	out := []entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.Project, &e.Count, &e.Bytes, &e.Latest); err != nil {
			fail(w, err)
			return
		}
		out = append(out, e)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), s.db.q(`SELECT seq, at, size FROM backups WHERE owner = ? AND project = ? ORDER BY seq DESC`),
		"", r.PathValue("project"))
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	type entry struct {
		ID   int64  `json:"id"`
		At   string `json:"at"`
		Size int64  `json:"size"`
	}
	out := []entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.At, &e.Size); err != nil {
			fail(w, err)
			return
		}
		out = append(out, e)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (s *Server) getBackup(w http.ResponseWriter, r *http.Request) {
	var data []byte
	err := s.db.QueryRowContext(r.Context(), s.db.q(`SELECT data FROM backups WHERE owner = ? AND project = ? AND seq = ?`),
		"", r.PathValue("project"), r.PathValue("id")).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}
