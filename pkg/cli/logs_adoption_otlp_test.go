//go:build !integration

package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/lifecycle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
)

func TestLogsRetainedAdoptionOTLP(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	record, err := lifecycle.Delivered(lifecycle.Identity{
		Host: "github.com", Repository: "acme/repo", Workflow: ".github/workflows/test.md",
		RunID: 42, RunAttempt: 2, InvocationID: "invocation", EvidenceID: "evidence",
		Type: "create_issue", TargetURL: "https://github.com/acme/repo/issues/1",
	}, now, now, "manifest")
	require.NoError(t, err)
	record, err = lifecycle.Observe(record, lifecycle.Observation{
		State: "accepted", Signal: "completed", At: now, ObservedAt: now, AcceptanceKind: "explicit_human",
		HumanVerified: true, Actor: lifecycle.Actor{Login: "private-actor", Type: "User"},
	})
	require.NoError(t, err)
	require.NoError(t, writeLifecycleRecords(filepath.Join(dir, "lifecycle.jsonl"), map[string]lifecycle.Record{record.ID: record}))

	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/collector/v1/traces", r.URL.Path)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		assert.Equal(t, "collector-test", r.Header.Get("X-Test"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, 1, bytes.Count(body, []byte(`"name":"gh-aw.adoption"`)))
		assert.Regexp(t, `"traceId":"[0-9a-f]{32}","spanId":"[0-9a-f]{16}"`, string(body))
		assert.Contains(t, string(body), record.ID)
		assert.Contains(t, string(body), `"key":"github.run_id","value":{"stringValue":"42"}`)
		assert.Contains(t, string(body), `"key":"gh-aw.adoption.human_verified","value":{"boolValue":true}`)
		assert.NotContains(t, string(body), "private-actor")
		assert.NotContains(t, string(body), record.TargetURL)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", server.URL+"/collector")
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/json")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "X-Test=collector-test")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS", "")
	run := func(extra ...string) {
		cmd := NewLogsCommand()
		cmd.SetContext(t.Context())
		require.NoError(t, cmd.ParseFlags(append([]string{"--adoption", "--retained", "--repo", "acme/repo", "--output", dir, "--json"}, extra...)))
		require.NoError(t, runLogsCommand(cmd, nil))
	}
	run()
	assert.Zero(t, calls.Load())
	run("--adoption-otlp")
	assert.EqualValues(t, 1, calls.Load())
}

func TestLogsAdoptionOTLPProtobuf(t *testing.T) {
	record := lifecycle.Record{Adoption: lifecycle.Adoption{ObservedAt: time.Now(), State: "pending"}}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/custom", r.URL.Path)
		assert.Equal(t, "application/x-protobuf", r.Header.Get("Content-Type"))
		assert.Equal(t, "trace-value", r.Header.Get("X-Test"))
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		resourceSpans := adoptionProtoMessages(body, 1)
		if assert.Len(t, resourceSpans, 1) {
			scopeSpans := adoptionProtoMessages(resourceSpans[0], 2)
			if assert.Len(t, scopeSpans, 1) {
				spans := adoptionProtoMessages(scopeSpans[0], 2)
				if assert.Len(t, spans, 2) {
					for _, span := range spans {
						assert.Equal(t, [][]byte{[]byte(adoptionSpanName)}, adoptionProtoMessages(span, 5))
						assert.Contains(t, string(span), "gh-aw.adoption.state")
					}
				}
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", server.URL+"/custom")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "not a URL")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/json")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "X-Test=shared-value")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS", "X-Test=trace-value")
	exportLogsAdoptionReports(t.Context(), true, []OutcomesData{
		{Live: false, Records: []lifecycle.Record{record}},
		{Live: true, Records: []lifecycle.Record{record, record}},
	})
	assert.EqualValues(t, 1, calls.Load())
}

func TestLogsAdoptionOTLPDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			redirected.Store(true)
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", server.URL+"/traces")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "http/json")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS", "X-Test=collector-test")
	err := exportAdoptionOTLP(t.Context(), []lifecycle.Record{{Adoption: lifecycle.Adoption{ObservedAt: time.Now()}}})
	require.ErrorContains(t, err, "HTTP 307")
	assert.False(t, redirected.Load())
}

func adoptionProtoMessages(wire []byte, field protowire.Number) [][]byte {
	var messages [][]byte
	for len(wire) > 0 {
		number, kind, n := protowire.ConsumeField(wire)
		if n < 0 {
			return nil
		}
		if number == field && kind == protowire.BytesType {
			_, _, tagLength := protowire.ConsumeTag(wire)
			message, _ := protowire.ConsumeBytes(wire[tagLength:n])
			messages = append(messages, message)
		}
		wire = wire[n:]
	}
	return messages
}
