package store

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
)

// --- Sealed summaries: data the store keeps but cannot read ---
//
// A harness seals its agent-session summary with a key made from its owner's secret, which the store
// never sees. The store keeps the newest one per project and kind. The sequence number is readable
// (it is in the clear after the magic, and bound into the encryption), so the store can refuse an
// older summary sent over a newer one; a reader checks it again after decrypting.
//
//	PUT /v1/sealed/{project}/sessions   the sealed summary; 409 if not newer than the one kept
//	GET /v1/sealed/{project}/sessions   the one kept, 404 if none
//	GET /v1/health                      {"v":1}: the token works and this store speaks v1

const sealedSchema = `
CREATE TABLE IF NOT EXISTS sealed (
  project TEXT NOT NULL, kind TEXT NOT NULL, seq BIGINT NOT NULL, at TEXT NOT NULL, data {BLOB} NOT NULL,
  PRIMARY KEY (project, kind))`

const (
	sessionsMagic = "HSS1"
	maxSealed     = 1 << 20
)

// sealedSeq reads a sealed summary's sequence number: magic, then 8 bytes big-endian.
func sealedSeq(b []byte) (int64, error) {
	if len(b) < len(sessionsMagic)+8+12+16 || string(b[:len(sessionsMagic)]) != sessionsMagic {
		return 0, errors.New("not a sealed session summary")
	}
	seq := binary.BigEndian.Uint64(b[len(sessionsMagic):])
	if seq == 0 || seq > 1<<62 {
		return 0, errors.New("bad sequence number")
	}
	return int64(seq), nil
}

func (s *Server) putSealed(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("project")
	if !ValidName(project) {
		http.Error(w, "bad project", http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSealed))
	if err != nil {
		http.Error(w, "the summary is over 1 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	seq, err := sealedSeq(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, d := r.Context(), s.db
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	var have int64
	err = tx.QueryRowContext(ctx, d.q(`SELECT seq FROM sealed WHERE project = ? AND kind = 'sessions'`), project).Scan(&have)
	if err == nil && have >= seq {
		http.Error(w, "the store has a newer summary ("+strconv.FormatInt(have, 10)+")", http.StatusConflict)
		return
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		fail(w, err)
		return
	}
	at := time.Now().UTC().Format(time.RFC3339)
	if _, err = tx.ExecContext(ctx, d.q(`INSERT INTO sealed(project, kind, seq, at, data) VALUES(?, 'sessions', ?, ?, ?)
		ON CONFLICT(project, kind) DO UPDATE SET seq = excluded.seq, at = excluded.at, data = excluded.data`), project, seq, at, data); err != nil {
		fail(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"seq":`+strconv.FormatInt(seq, 10)+`,"at":"`+at+`"}`)
}

func (s *Server) getSealed(w http.ResponseWriter, r *http.Request) {
	var data []byte
	err := s.db.QueryRowContext(r.Context(), s.db.q(`SELECT data FROM sealed WHERE project = ? AND kind = 'sessions'`), r.PathValue("project")).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "no summary yet", http.StatusNotFound)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
}
