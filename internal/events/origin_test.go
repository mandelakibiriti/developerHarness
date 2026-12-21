package events

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// The stream carries goals and agent activity. No other website may read it.
func TestStreamGrantsNoCrossOriginRead(t *testing.T) {
	log, err := Open(filepath.Join(t.TempDir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // return right after the headers and replay
	req := httptest.NewRequest("GET", "/events", nil).WithContext(ctx)
	req.Header.Set("Origin", "http://evil.test")
	rec := httptest.NewRecorder()
	log.ServeHTTP(rec, req)
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want none", v)
	}
}
