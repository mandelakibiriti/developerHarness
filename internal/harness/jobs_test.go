package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A page reloaded mid-call no longer cuts the call off: the work finishes,
// its reply is kept, and a second start while it runs is refused.
func TestALongCallOutlivesThePageThatStartedIt(t *testing.T) {
	rt := &Runtime{}
	release := make(chan struct{})
	var sawCancel bool
	h := rt.lasting("docs-generate", func(w http.ResponseWriter, r *http.Request) {
		<-release
		sawCancel = r.Context().Err() != nil
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"files":["architecture.md"]}`))
	})
	ctx, leave := context.WithCancel(context.Background())
	gone := make(chan struct{})
	go func() {
		h(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/docs/generate", nil).WithContext(ctx))
		close(gone)
	}()
	time.Sleep(20 * time.Millisecond)
	leave() // the page reloads
	<-gone

	again := httptest.NewRecorder()
	h(again, httptest.NewRequest(http.MethodPost, "/api/docs/generate", nil))
	if again.Code != http.StatusConflict {
		t.Errorf("a second start while running: %d", again.Code)
	}
	close(release)
	stop := httptest.NewRecorder()
	rt.handleJobs(stop, httptest.NewRequest(http.MethodDelete, "/api/jobs?kind=nope", nil))
	if stop.Code != http.StatusNoContent {
		t.Errorf("stop: %d", stop.Code)
	}
	var list []job
	for i := 0; i < 100; i++ {
		rec := httptest.NewRecorder()
		rt.handleJobs(rec, httptest.NewRequest(http.MethodGet, "/api/jobs", nil))
		json.Unmarshal(rec.Body.Bytes(), &list)
		if len(list) == 1 && !list[0].Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(list) != 1 || list[0].Running || list[0].Status != 200 || !strings.Contains(string(list[0].Body), "architecture.md") {
		t.Fatalf("jobs: %+v", list)
	}
	if sawCancel {
		t.Error("the work saw the page's cancel")
	}
}
