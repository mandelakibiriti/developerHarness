package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"sync"
	"time"
)

// --- Long model calls outlive the page that started them ---
//
// Writing a specification or an explainer takes minutes. If the page that
// asked is reloaded or closed, the call goes on: the handler runs on its own
// context, and its reply is kept here so the page, once back, can show it.
//
//	GET    /api/jobs             [{kind, running, started, ended, status, body}]
//	DELETE /api/jobs?kind=...    stop one (the Stop button)

const jobTimeout = 30 * time.Minute

type job struct {
	Kind    string          `json:"kind"`
	Running bool            `json:"running"`
	Started time.Time       `json:"started"`
	Ended   *time.Time      `json:"ended,omitempty"`
	Status  int             `json:"status,omitempty"`
	Body    json.RawMessage `json:"body,omitempty"`  // the reply, when it is JSON
	Error   string          `json:"error,omitempty"` // the reply, when it is not
	cancel  context.CancelFunc
}

type jobs struct {
	mu sync.Mutex
	m  map[string]*job
}

// lasting wraps a handler whose work should survive the page: one at a time
// per kind; the reply goes to the page if it is still there, and is kept.
func (rt *Runtime) lasting(kind string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			h(w, r)
			return
		}
		rt.jobs.mu.Lock()
		if rt.jobs.m == nil {
			rt.jobs.m = map[string]*job{}
		}
		if j := rt.jobs.m[kind]; j != nil && j.Running {
			rt.jobs.mu.Unlock()
			http.Error(w, "this is already running (started "+j.Started.Format("15:04:05")+"); its result will show here when it ends", http.StatusConflict)
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), jobTimeout)
		j := &job{Kind: kind, Running: true, Started: time.Now(), cancel: cancel}
		rt.jobs.m[kind] = j
		rt.jobs.mu.Unlock()

		rec := &bufferedResponse{header: http.Header{}, status: http.StatusOK}
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer cancel()
			h(rec, r.WithContext(ctx))
			end := time.Now()
			rt.jobs.mu.Lock()
			j.Running, j.Ended, j.Status = false, &end, rec.status
			if json.Valid(rec.body.Bytes()) {
				j.Body = append(json.RawMessage(nil), rec.body.Bytes()...)
			} else {
				j.Error = clip(string(bytes.TrimSpace(rec.body.Bytes())), 2000)
			}
			rt.jobs.mu.Unlock()
		}()
		select {
		case <-done:
			for k, v := range rec.header {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.status)
			_, _ = w.Write(rec.body.Bytes())
		case <-r.Context().Done(): // the page went away; the work goes on
		}
	}
}

func (rt *Runtime) handleJobs(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		rt.jobs.mu.Lock()
		j := rt.jobs.m[r.URL.Query().Get("kind")]
		if j != nil && j.Running {
			j.cancel()
		}
		rt.jobs.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rt.jobs.mu.Lock()
	out := make([]job, 0, len(rt.jobs.m))
	for _, j := range rt.jobs.m {
		out = append(out, *j)
	}
	rt.jobs.mu.Unlock()
	sort.Slice(out, func(a, b int) bool { return out[a].Started.After(out[b].Started) })
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// bufferedResponse holds a reply until it is known whether anyone is waiting.
type bufferedResponse struct {
	header http.Header
	status int
	wrote  bool
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) WriteHeader(code int) {
	if !b.wrote {
		b.status, b.wrote = code, true
	}
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	b.wrote = true
	return b.body.Write(p)
}
