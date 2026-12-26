package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// --- OTLP trace export: one OpenTelemetry GenAI span per model call ---
//
// Off unless OTEL_EXPORTER_OTLP_TRACES_ENDPOINT (a full URL, e.g.
// http://localhost:4318/v1/traces for a self-hosted Future AGI) or
// OTEL_EXPORTER_OTLP_ENDPOINT (a base URL; /v1/traces is added) is set.
// Headers come from OTEL_EXPORTER_OTLP_TRACES_HEADERS or
// OTEL_EXPORTER_OTLP_HEADERS as k=v,k2=v2. Spans carry the model, tokens,
// timing and status: never the prompt or the reply.

type llmSpan struct {
	Call, Purpose, Provider, Model, Err string
	Start, End                          time.Time
	MaxTokens, In, Out                  int
}

func otlpTracesURL() string {
	if u := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")); u != "" {
		return u
	}
	if u := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")); u != "" {
		return strings.TrimRight(u, "/") + "/v1/traces"
	}
	return ""
}

func otlpHeaders() map[string]string {
	raw := os.Getenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS")
	if raw == "" {
		raw = os.Getenv("OTEL_EXPORTER_OTLP_HEADERS")
	}
	h := map[string]string{}
	for _, kv := range strings.Split(raw, ",") {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.TrimSpace(k) != "" {
			h[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return h
}

// spanJSON builds the OTLP/HTTP JSON body for one span.
func spanJSON(s llmSpan) ([]byte, error) {
	str := func(k, v string) map[string]any {
		return map[string]any{"key": k, "value": map[string]any{"stringValue": v}}
	}
	num := func(k string, v int) map[string]any {
		return map[string]any{"key": k, "value": map[string]any{"intValue": strconv.Itoa(v)}}
	}
	attrs := []map[string]any{
		str("gen_ai.operation.name", "chat"), str("gen_ai.system", s.Provider), str("gen_ai.request.model", s.Model),
		num("gen_ai.request.max_tokens", s.MaxTokens), num("gen_ai.usage.input_tokens", s.In), num("gen_ai.usage.output_tokens", s.Out),
		str("gen_ai.span.kind", "LLM"), str("fi.span.kind", "LLM"), str("harness.purpose", s.Purpose), str("harness.call", s.Call),
	}
	status := map[string]any{"code": 1}
	if s.Err != "" {
		status = map[string]any{"code": 2, "message": s.Err}
	}
	span := map[string]any{
		"traceId": newID(16), "spanId": newID(8), "name": "chat " + s.Model, "kind": 3,
		"startTimeUnixNano": strconv.FormatInt(s.Start.UnixNano(), 10), "endTimeUnixNano": strconv.FormatInt(s.End.UnixNano(), 10),
		"attributes": attrs, "status": status,
	}
	return json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": []any{str("service.name", "devex-harness")}},
		"scopeSpans": []any{map[string]any{"scope": map[string]any{"name": "devex-harness"}, "spans": []any{span}}},
	}}})
}

// exportSpan sends the span in the background; a collector that is down
// never slows or fails the model call.
func exportSpan(s llmSpan) {
	url := otlpTracesURL()
	if url == "" {
		return
	}
	body, err := spanJSON(s)
	if err != nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range otlpHeaders() {
			req.Header.Set(k, v)
		}
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
}
