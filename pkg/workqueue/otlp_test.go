//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const otlpTestTraceID = "0123456789abcdef0123456789abcdef"

type otlpTestRequest struct {
	path, contentType, auth string
	body                    []byte
}

type otlpTestCollector struct {
	mu       sync.Mutex
	requests []otlpTestRequest
	server   *httptest.Server
}

func newOtlpTestCollector(t *testing.T, status int) *otlpTestCollector {
	collector := &otlpTestCollector{}
	collector.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		collector.mu.Lock()
		collector.requests = append(collector.requests, otlpTestRequest{r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Authorization"), body})
		collector.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(collector.server.Close)
	return collector
}

func (c *otlpTestCollector) received() []otlpTestRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]otlpTestRequest(nil), c.requests...)
}

func otlpTestEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func otlpTestEndpoints(t *testing.T, endpoints ...otlpEndpoint) string {
	data, err := json.Marshal(endpoints)
	require.NoError(t, err)
	return string(data)
}

func otlpTestAttributes(t *testing.T, attributes []any) map[string]map[string]any {
	result := map[string]map[string]any{}
	for _, raw := range attributes {
		attribute := raw.(map[string]any)
		result[attribute["key"].(string)] = attribute["value"].(map[string]any)
	}
	return result
}

func TestOtlpAttrValues(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		value telemetryValue
		want  string
	}{
		{"string", stringValue("hello"), `{"key":"test","value":{"stringValue":"hello"}}`},
		{"empty string", stringValue(""), `{"key":"test","value":{"stringValue":""}}`},
		{"integer", intValue(-42), `{"key":"test","value":{"intValue":-42}}`},
		{"zero", intValue(0), `{"key":"test","value":{"intValue":0}}`},
		{"true", boolValue(true), `{"key":"test","value":{"boolValue":true}}`},
		{"false", boolValue(false), `{"key":"test","value":{"boolValue":false}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attribute, err := otlpAttr("test", tc.value)
			require.NoError(t, err)
			data, err := json.Marshal(attribute)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(data))
		})
	}
	_, err := otlpAttr("test", telemetryValue{kind: 255})
	require.Error(t, err)
}

func TestQueueOperationIncrement(t *testing.T) {
	t.Parallel()
	operation := &queueOperation{attributes: map[string]telemetryValue{}}
	operation.increment("count")
	operation.increment("count")
	assert.Equal(t, intValue(2), operation.attributes[telemetryPrefix+"count"])
	assert.Equal(t, []string{telemetryPrefix + "count"}, operation.names)

	operation.set("wrong", stringValue("1"))
	operation.increment("wrong")
	assert.Error(t, operation.err)
	assert.Equal(t, stringValue("1"), operation.attributes[telemetryPrefix+"wrong"])
}

func TestQueueOperationInvalidCounterSkipsExport(t *testing.T) {
	previous := spanExporter
	exported := false
	spanExporter = func(func(string) string, string, []telemetryAttribute, time.Time, time.Time, bool) {
		exported = true
	}
	t.Cleanup(func() { spanExporter = previous })
	err := observeQueueOperation(context.Background(), otlpTestEnv(map[string]string{
		"GITHUB_AW_OTEL_TRACE_ID": otlpTestTraceID,
	}), "o/r", "main", "submit", func(ctx context.Context) (telemetryResult, error) {
		operation := activeQueueOperation(ctx)
		operation.set("wrong", stringValue("1"))
		operation.increment("wrong")
		return telemetryResult{}, nil
	})
	require.NoError(t, err)
	assert.False(t, exported)
}

// Not parallel: observeQueueOperation reads the package-level spanExporter, which other tests swap.
func TestOtlpNoExportWithoutValidTraceID(t *testing.T) {
	collector := newOtlpTestCollector(t, http.StatusOK)
	endpoints := otlpTestEndpoints(t, otlpEndpoint{URL: collector.server.URL})
	for _, traceID := range []string{"", "xyz", strings.Repeat("0", 32), strings.ToUpper(otlpTestTraceID)} {
		ran := false
		err := observeQueueOperation(context.Background(), otlpTestEnv(map[string]string{
			"GITHUB_AW_OTEL_TRACE_ID": traceID, "GH_AW_OTLP_ENDPOINTS": endpoints,
		}), "o/r", "main", "submit", func(context.Context) (telemetryResult, error) {
			ran = true
			return telemetryResult{}, nil
		})
		require.NoError(t, err)
		assert.True(t, ran)
	}
	assert.Empty(t, collector.received())
}

func TestOtlpExportsOncePerEndpoint(t *testing.T) {
	first := newOtlpTestCollector(t, http.StatusOK)
	second := newOtlpTestCollector(t, http.StatusAccepted)
	env := otlpTestEnv(map[string]string{
		"GITHUB_AW_OTEL_TRACE_ID":       otlpTestTraceID,
		"GITHUB_AW_OTEL_PARENT_SPAN_ID": "0123456789abcdef",
		"GITHUB_REPOSITORY":             "o/r",
		"GITHUB_RUN_ID":                 "42",
		"OTEL_RESOURCE_ATTRIBUTES":      "api_token=hunter2,long=" + strings.Repeat("x", 2000),
		"GH_AW_OTLP_ENDPOINTS": otlpTestEndpoints(t,
			otlpEndpoint{URL: first.server.URL + "/", Headers: "Authorization=Bearer abc,Content-Type=text/plain"},
			otlpEndpoint{URL: second.server.URL + "/v1/traces"},
			otlpEndpoint{URL: "  "},
			otlpEndpoint{URL: second.server.URL, Headers: "Authorization=Bearer"},
		),
	})
	err := observeQueueOperation(context.Background(), env, "o/r", "main", "submit", func(context.Context) (telemetryResult, error) {
		return telemetryResult{Outcome: "started"}, nil
	})
	require.NoError(t, err)

	firstRequests, secondRequests := first.received(), second.received()
	require.Len(t, firstRequests, 1)
	require.Len(t, secondRequests, 1)
	assert.Equal(t, "Bearer abc", firstRequests[0].auth)
	assert.Empty(t, secondRequests[0].auth)
	for _, request := range []otlpTestRequest{firstRequests[0], secondRequests[0]} {
		assert.Equal(t, "/v1/traces", request.path)
		assert.Equal(t, "application/json", request.contentType)
		var payload struct {
			ResourceSpans []struct {
				Resource struct {
					Attributes []any `json:"attributes"`
				} `json:"resource"`
				ScopeSpans []struct {
					Spans []struct {
						TraceID      string         `json:"traceId"`
						ParentSpanID string         `json:"parentSpanId"`
						Name         string         `json:"name"`
						Status       map[string]int `json:"status"`
						Attributes   []any          `json:"attributes"`
					} `json:"spans"`
				} `json:"scopeSpans"`
			} `json:"resourceSpans"`
		}
		require.NoError(t, json.Unmarshal(request.body, &payload))
		require.Len(t, payload.ResourceSpans, 1)
		resource := otlpTestAttributes(t, payload.ResourceSpans[0].Resource.Attributes)
		assert.Equal(t, "[REDACTED]", resource["api_token"]["stringValue"])
		assert.Len(t, resource["long"]["stringValue"], otlpAttributeLength)
		assert.Equal(t, "https://github.com/o/r/actions/runs/42", resource["github.actions.run_url"]["stringValue"])
		assert.Equal(t, "gh-aw", resource["service.name"]["stringValue"])
		span := payload.ResourceSpans[0].ScopeSpans[0].Spans[0]
		assert.Equal(t, otlpTestTraceID, span.TraceID)
		assert.Equal(t, "0123456789abcdef", span.ParentSpanID)
		assert.Equal(t, "work_queue.submit.run", span.Name)
		assert.Equal(t, 1, span.Status["code"])
		attributes := otlpTestAttributes(t, span.Attributes)
		assert.Equal(t, "started", attributes[telemetryPrefix+"outcome"]["stringValue"])
		assert.Equal(t, float64(0), attributes[telemetryPrefix+"publication.attempts"]["intValue"])
		assert.Equal(t, false, attributes[telemetryPrefix+"snapshot.present"]["boolValue"])
	}
}

func TestOtlpExportFailureDoesNotFailOperation(t *testing.T) {
	failing := newOtlpTestCollector(t, http.StatusInternalServerError)
	unreachable := httptest.NewServer(http.NotFoundHandler())
	unreachableURL := unreachable.URL
	unreachable.Close()
	queueErr := errors.New("boom")
	cases := []struct {
		name string
		err  error
	}{{"success", nil}, {"operation error", queueErr}}
	for _, c := range cases {
		env := otlpTestEnv(map[string]string{
			"GITHUB_AW_OTEL_TRACE_ID": otlpTestTraceID,
			"GH_AW_OTLP_ENDPOINTS":    otlpTestEndpoints(t, otlpEndpoint{URL: failing.server.URL}, otlpEndpoint{URL: unreachableURL}),
		})
		err := observeQueueOperation(context.Background(), env, "o/r", "main", "finish", func(context.Context) (telemetryResult, error) {
			return telemetryResult{}, c.err
		})
		assert.Equal(t, c.err, err, c.name)
	}
	// 500 is retried: 3 attempts per export, two exports.
	assert.Len(t, failing.received(), 6)
}

func TestOtlpUnauthorizedIsNotRetried(t *testing.T) {
	t.Parallel()
	collector := newOtlpTestCollector(t, http.StatusUnauthorized)
	postOTLPTraces(otlpEndpoint{URL: collector.server.URL}, []byte(`{}`))
	assert.Len(t, collector.received(), 1)
}

func TestOtlpTracesURL(t *testing.T) {
	t.Parallel()
	for endpoint, want := range map[string]string{
		"https://c.example":                                  "https://c.example/v1/traces",
		"https://c.example/":                                 "https://c.example/v1/traces",
		"https://c.example/v1/traces?x=1":                    "https://c.example/v1/traces?x=1",
		"https://c.example/v1/traces/":                       "https://c.example/v1/traces",
		"https://c.example/v1/logs/":                         "https://c.example/v1/traces",
		"https://c.example/otlp/v1/metrics#f":                "https://c.example/otlp/v1/traces#f",
		"https://a.example/streams/Microsoft-OTLP-Logs/otlp": "https://a.example/streams/Microsoft-OTLP-Traces/otlp/v1/traces",
		"https://a.example/streams/Microsoft-OTLP-Metrics/otlp/v1/metrics?api-version=1": "https://a.example/streams/Microsoft-OTLP-Traces/otlp/v1/traces?api-version=1",
	} {
		assert.Equal(t, want, otlpTracesURL(endpoint), endpoint)
	}
}

func TestOtlpEndpointsFiltering(t *testing.T) {
	t.Parallel()
	raw := otlpTestEndpoints(t, otlpEndpoint{URL: "https://a"}, otlpEndpoint{URL: "https://b", Headers: "x-sentry-auth=sentry"}, otlpEndpoint{URL: "https://c", Headers: "k=v"})
	assert.Len(t, otlpEndpoints(otlpTestEnv(map[string]string{"GH_AW_OTLP_ENDPOINTS": raw})), 2)
	ignored := otlpEndpoints(otlpTestEnv(map[string]string{"GH_AW_OTLP_ENDPOINTS": raw, "GH_AW_OTLP_IF_MISSING": "Ignore"}))
	require.Len(t, ignored, 1)
	assert.Equal(t, "https://c", ignored[0].URL)
	assert.Nil(t, otlpEndpoints(otlpTestEnv(map[string]string{"GH_AW_OTLP_ENDPOINTS": "not json"})))
	assert.Equal(t, map[string]string{"a b": "c=d", "e": ""}, otlpHeaders("a%20b=c=d,=x,e=,bad"))
}
