package harness

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestModelCallsExportAGenAISpanWithoutContent(t *testing.T) {
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- r.URL.Path + " " + r.Header.Get("X-Key") + " " + string(b)
	}))
	defer srv.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", srv.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "X-Key=abc")
	now := time.Now()
	exportSpan(llmSpan{Call: "c1", Purpose: "explainer", Provider: "nvidia", Model: "m", Start: now, End: now.Add(time.Second), In: 7, Out: 3})
	var s string
	select {
	case s = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("no span sent")
	}
	path, rest, _ := strings.Cut(s, " ")
	key, body, _ := strings.Cut(rest, " ")
	if path != "/v1/traces" || key != "abc" || !json.Valid([]byte(body)) {
		t.Fatalf("%s %s %s", path, key, body)
	}
	for _, want := range []string{`"gen_ai.request.model"`, `"gen_ai.usage.input_tokens"`, `"intValue":"7"`, `"fi.span.kind"`} {
		if !strings.Contains(body, want) {
			t.Errorf("span lacks %s", want)
		}
	}
}

func TestNoEndpointNoExport(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	if otlpTracesURL() != "" {
		t.Fatal("export on without an endpoint")
	}
}
