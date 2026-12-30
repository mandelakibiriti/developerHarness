package harness

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/devex/harness/internal/events"
	"github.com/devex/harness/internal/localdb"
	"github.com/devex/harness/internal/storesync"
)

// --- History: every chat and log, searchable and resumable ---
//
// The .harness files stay the record. Turned on in Settings, a private
// Postgres (internal/localdb) mirrors them so earlier chats can be searched
// and continued. Backups go to the remote store compressed and encrypted
// here, with a key that never leaves this machine.
//
//	GET  /api/history            state: on, running, counts, key, store
//	PUT  /api/history            {enabled}
//	GET  /api/history/chats?q=   the newest chats, or those with q in them
//	POST /api/history/backup     seal everything and send it to the store
//	GET  /api/history/backups    the store's backups of this project
//	POST /api/history/restore    {id}: bring a backup's chats and logs back

type historyDB struct {
	mu   sync.Mutex
	db   *localdb.DB
	err  string
	stop chan struct{}
}

func (rt *Runtime) historyOn() bool {
	var v struct{ Enabled bool }
	_ = json.Unmarshal([]byte(readCapped(filepath.Join(rt.home, "history.json"), 1<<10)), &v)
	return v.Enabled
}

// startHistory opens the database and mirrors the files into it every few seconds.
func (rt *Runtime) startHistory() {
	h := &rt.history
	h.mu.Lock()
	if h.db != nil {
		h.mu.Unlock()
		return
	}
	h.err = ""
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	db, err := localdb.Open(ctx, localdb.Bin(), filepath.Join(rt.home, "pg"))
	if err == nil {
		_, _, err = db.Mirror(ctx, rt.home)
	}
	cancel()
	h.mu.Lock()
	defer h.mu.Unlock()
	if err != nil {
		h.err = err.Error()
		if db != nil {
			_ = db.Stop()
		}
		return
	}
	h.db, h.stop = db, make(chan struct{})
	go func(stop chan struct{}) {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				rt.mirrorHistory()
			}
		}
	}(h.stop)
}

func (rt *Runtime) mirrorHistory() {
	if db := rt.historyConn(); db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, _, err := db.Mirror(ctx, rt.home); err != nil {
			rt.history.mu.Lock()
			rt.history.err = err.Error()
			rt.history.mu.Unlock()
		}
	}
}

func (rt *Runtime) historyConn() *localdb.DB {
	rt.history.mu.Lock()
	defer rt.history.mu.Unlock()
	return rt.history.db
}

func (rt *Runtime) stopHistory() {
	h := &rt.history
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.db != nil {
		close(h.stop)
		if rt.othersAlive() { // another harness of the project still uses it
			_ = h.db.DB.Close()
		} else {
			_ = h.db.Stop()
		}
		h.db = nil
	}
}

func (rt *Runtime) handleHistory(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		var v struct{ Enabled bool }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&v) != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		b, _ := json.Marshal(map[string]bool{"enabled": v.Enabled})
		if err := os.WriteFile(filepath.Join(rt.home, "history.json"), append(b, '\n'), 0o644); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if v.Enabled {
			rt.startHistory()
		} else {
			rt.stopHistory()
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	out := map[string]any{"enabled": rt.historyOn(), "postgres": homeRel(localdb.Bin()), "dir": homeRel(filepath.Join(rt.home, "pg")),
		"key": homeRel(localdb.KeyPath()), "store": rt.cfg.Store != nil && storesync.StoreToken(rt.cfg.Store) != ""}
	_, err := os.Stat(localdb.KeyPath())
	out["has_key"] = err == nil
	rt.history.mu.Lock()
	db, herr := rt.history.db, rt.history.err
	rt.history.mu.Unlock()
	out["running"], out["error"] = db != nil, herr
	if db != nil {
		out["chats"], out["events"] = db.Counts(r.Context())
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// handleHistoryChats lists chats from the database, or from chats.jsonl when it is off.
func (rt *Runtime) handleHistoryChats(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 200 {
		q = q[:200]
	}
	var list []localdb.Chat
	var err error
	from := "files"
	if db := rt.historyConn(); db != nil {
		rt.mirrorHistory()
		list, err = db.Chats(r.Context(), q, 50)
		from = "database"
	} else {
		list, err = rt.chatsFromFile(q, 50)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"chats": list, "from": from})
}

func (rt *Runtime) chatsFromFile(q string, limit int) ([]localdb.Chat, error) {
	lines, err := jsonLines(rt.transcriptsPath())
	if err != nil {
		return nil, err
	}
	lq := strings.ToLower(q)
	out := []localdb.Chat{}
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		if lq != "" && !strings.Contains(strings.ToLower(string(lines[i])), lq) {
			continue
		}
		var rec transcriptRecord
		if json.Unmarshal(lines[i], &rec) != nil || rec.Call == "" {
			continue
		}
		c := localdb.Chat{Call: rec.Call, Purpose: rec.Purpose, Model: rec.Model, Mode: rec.Mode, Turns: len(rec.Messages)}
		c.At, _ = time.Parse(time.RFC3339, rec.T)
		for _, m := range rec.Messages {
			if m.Role == "user" {
				c.Asked = clip(m.Content, 160)
				break
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func jsonLines(path string) ([][]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out [][]byte
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 && json.Valid(line) {
			out = append(out, line)
		}
		if err != nil {
			return out, nil
		}
	}
}

func (rt *Runtime) handleHistoryBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sendMu.Lock()
	out, code, err := rt.backup(r.Context(), false)
	sendMu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), code)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// backup seals every chat and log and sends it to the store. With onlyChanged it sends nothing when
// they are the same as at the last backup (out["skipped"] is then true). code is an HTTP status for
// the error.
func (rt *Runtime) backup(ctx context.Context, onlyChanged bool) (map[string]any, int, error) {
	hc, base, err := storesync.HTTP(rt.cfg.Store, 2*time.Minute)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	key, err := localdb.SealKey()
	if err != nil {
		return nil, http.StatusInternalServerError, errors.New("backup key: " + err.Error())
	}
	a := localdb.Archive{Made: time.Now().UTC(), Project: rt.cfg.Store.Project}
	var chats, evs [][]byte
	if db := rt.historyConn(); db != nil {
		rt.mirrorHistory()
		chats, evs, err = db.Export(ctx)
	} else if chats, err = jsonLines(rt.transcriptsPath()); err == nil {
		evs, err = jsonLines(filepath.Join(rt.home, "events.jsonl"))
	}
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	h := sha256.New()
	for _, c := range chats {
		a.Chats = append(a.Chats, c)
		h.Write(c)
		h.Write([]byte{'\n'})
	}
	h.Write([]byte{0})
	for _, e := range evs {
		a.Events = append(a.Events, e)
		if !bookkeeping(e) {
			h.Write(e)
			h.Write([]byte{'\n'})
		}
	}
	fp := hex.EncodeToString(h.Sum(nil))
	st := storesync.ReadSealedState(rt.root)
	if onlyChanged && fp == st.BackupFP {
		return map[string]any{"skipped": true}, 0, nil
	}
	sealed, err := localdb.Seal(key, a)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	if len(sealed) > 4<<20 {
		return nil, http.StatusRequestEntityTooLarge, fmt.Errorf("the backup is %d MiB once compressed and encrypted, over the store's 4 MiB", len(sealed)>>20)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, base+"/api/backups/"+rt.cfg.Store.Project, bytes.NewReader(sealed))
	req.Header.Set("Content-Type", "application/octet-stream")
	body, code, err := storeDo(hc, req)
	if err != nil || code != 200 {
		return nil, http.StatusBadGateway, errors.New("the store did not take it: " + storeErr(code, body, err))
	}
	// the change that was backed up is recorded only once the store has it
	st = storesync.ReadSealedState(rt.root)
	st.BackupFP, st.BackupAt = fp, time.Now().UTC().Format(time.RFC3339)
	_ = storesync.WriteSealedState(rt.root, st)
	rt.log.Append(events.Event{Ev: "history-backup", Data: map[string]any{"chats": len(a.Chats), "events": len(a.Events), "bytes": len(sealed)}})
	return map[string]any{"chats": len(a.Chats), "events": len(a.Events), "bytes": len(sealed), "stored": json.RawMessage(body)}, 0, nil
}

// bookkeeping is an event the harness logs about itself (a send, a backup, a start or stop): it is
// backed up, but alone it is not a change worth a new backup, or every send would make the next one.
func bookkeeping(line []byte) bool {
	var e struct{ Ev string }
	if json.Unmarshal(line, &e) != nil {
		return false
	}
	switch e.Ev {
	case "history-backup", "remote-send", "harness-start", "harness-stop":
		return true
	}
	return false
}

func (rt *Runtime) handleHistoryBackups(w http.ResponseWriter, r *http.Request) {
	hc, base, err := storesync.HTTP(rt.cfg.Store, 30*time.Second)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/api/backups/"+rt.cfg.Store.Project, nil)
	body, code, err := storeDo(hc, req)
	if err != nil || code != 200 || !json.Valid(body) {
		http.Error(w, "could not list the store's backups: "+storeErr(code, body, err), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

// handleHistoryRestore brings back a backup: chats missing here are added to
// chats.jsonl (so they show and resume like any other), and its events go to
// restored-events.jsonl and, when it runs, the database.
func (rt *Runtime) handleHistoryRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var in struct{ ID int64 }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) != nil || in.ID <= 0 {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	hc, base, err := storesync.HTTP(rt.cfg.Store, 2*time.Minute)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	keys, err := localdb.OpenKeys()
	if err != nil {
		http.Error(w, err.Error()+" (Settings › Secret)", http.StatusBadRequest)
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/api/backups/"+rt.cfg.Store.Project+"/"+strconv.FormatInt(in.ID, 10), nil)
	body, code, err := storeDo(hc, req)
	if err != nil || code != 200 {
		http.Error(w, "could not fetch it: "+storeErr(code, body, err), http.StatusBadGateway)
		return
	}
	a, err := localdb.UnsealAny(keys, rt.cfg.Store.Project, body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	have := map[string]bool{}
	lines, _ := jsonLines(rt.transcriptsPath())
	for _, l := range lines {
		var c struct{ Call string }
		if json.Unmarshal(l, &c) == nil {
			have[c.Call] = true
		}
	}
	var add bytes.Buffer
	added := 0
	for _, c := range a.Chats {
		var rec struct{ Call string }
		if json.Unmarshal(c, &rec) == nil && rec.Call != "" && !have[rec.Call] {
			have[rec.Call] = true
			add.Write(c)
			add.WriteByte('\n')
			added++
		}
	}
	var evs bytes.Buffer
	for _, e := range a.Events {
		evs.Write(e)
		evs.WriteByte('\n')
	}
	err = appendFile(rt.transcriptsPath(), add.Bytes())
	if err == nil {
		err = appendFile(filepath.Join(rt.home, "restored-events.jsonl"), evs.Bytes())
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if db := rt.historyConn(); db != nil {
		for _, e := range a.Events {
			_, _ = db.InsertEvent(r.Context(), e)
		}
		rt.mirrorHistory()
	}
	rt.log.Append(events.Event{Ev: "history-restore", Data: map[string]any{"id": in.ID, "chats_added": added, "events": len(a.Events)}})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"chats_added": added, "chats": len(a.Chats), "events": len(a.Events), "made": a.Made})
}

func appendFile(path string, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(b)
	return err
}

func storeDo(hc *http.Client, req *http.Request) ([]byte, int, error) {
	res, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return b, res.StatusCode, err
}

func storeErr(code int, body []byte, err error) string {
	if err != nil {
		return err.Error()
	}
	return strconv.Itoa(code) + " " + clip(strings.TrimSpace(string(body)), 200)
}
