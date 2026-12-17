//go:build !integration

package cli

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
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
	installOutcomeAPIFixture(t, `case "$2" in
repos/acme/repo/issues/1) printf '%s' '{"state":"closed","state_reason":"completed","closed_at":"2026-11-02T00:00:00Z","closed_by":{"login":"alice","type":"User"}}' ;;
repos/acme/repo/collaborators/alice/permission) printf '%s' '{"permission":"write"}' ;;
*) exit 1 ;;
esac`)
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
	record.Adoption.ObservedAt = now.Add(-48 * time.Hour)
	record.Survival.ObservedAt = record.Adoption.ObservedAt
	require.NoError(t, writeLifecycleRecords(filepath.Join(dir, "lifecycle.jsonl"), map[string]lifecycle.Record{record.ID: record}))
	run("--adoption-otlp")
	assert.EqualValues(t, 1, calls.Load())
	run("--adoption-otlp")
	assert.EqualValues(t, 1, calls.Load(), "recent records are not exported again")
}

func TestLogsAdoptionOTLPSnapshotIdentity(t *testing.T) {
	record := lifecycle.Record{
		Identity: lifecycle.Identity{Host: "github.com", Repository: "acme/repo"},
		Adoption: lifecycle.Adoption{ObservedAt: time.Now(), State: "accepted"},
		Survival: lifecycle.Survival{State: "retained", Coverage: "available"},
	}
	record.ID = "delivery"
	encode := func(record lifecycle.Record) map[string]any {
		body, _, err := encodeAdoptionSpans([]lifecycle.Record{record}, "gh-aw", false)
		require.NoError(t, err)
		var payload struct {
			ResourceSpans []struct {
				ScopeSpans []struct {
					Spans []map[string]any `json:"spans"`
				} `json:"scopeSpans"`
			} `json:"resourceSpans"`
		}
		require.NoError(t, json.Unmarshal(body, &payload))
		return payload.ResourceSpans[0].ScopeSpans[0].Spans[0]
	}
	first := encode(record)
	repeat := encode(record)
	assert.Equal(t, first["traceId"], repeat["traceId"])
	assert.Equal(t, first["spanId"], repeat["spanId"])
	record.Survival.Coverage = "unavailable"
	updated := encode(record)
	assert.NotEqual(t, first["traceId"], updated["traceId"])
	assert.NotEqual(t, first["spanId"], updated["spanId"])
	assert.Equal(t, first["startTimeUnixNano"], updated["startTimeUnixNano"])

	firstProto, _, err := encodeAdoptionSpans([]lifecycle.Record{record}, "gh-aw", true)
	require.NoError(t, err)
	secondProto, _, err := encodeAdoptionSpans([]lifecycle.Record{record}, "gh-aw", true)
	require.NoError(t, err)
	assert.Equal(t, firstProto, secondProto)
	resource := adoptionProtoMessages(firstProto, 1)
	require.Len(t, resource, 1)
	scope := adoptionProtoMessages(resource[0], 2)
	require.Len(t, scope, 1)
	spans := adoptionProtoMessages(scope[0], 2)
	require.Len(t, spans, 1)
	assert.Equal(t, [][]byte{mustDecodeAdoptionID(t, updated["traceId"])}, adoptionProtoMessages(spans[0], 1))
	assert.Equal(t, [][]byte{mustDecodeAdoptionID(t, updated["spanId"])}, adoptionProtoMessages(spans[0], 2))
}

func mustDecodeAdoptionID(t *testing.T, value any) []byte {
	t.Helper()
	id, ok := value.(string)
	require.True(t, ok)
	decoded, err := hex.DecodeString(id)
	require.NoError(t, err)
	return decoded
}

type adoptionRoundTripper func(*http.Request) (*http.Response, error)

func (fn adoptionRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func TestLogsAdoptionOTLPBatchDeadlines(t *testing.T) {
	var deadlines []time.Time
	client := &http.Client{Transport: adoptionRoundTripper(func(req *http.Request) (*http.Response, error) {
		deadline, ok := req.Context().Deadline()
		require.True(t, ok)
		deadlines = append(deadlines, deadline)
		time.Sleep(10 * time.Millisecond)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(nil)), Header: make(http.Header)}, nil
	})}
	require.NoError(t, exportAdoptionBatches(t.Context(), client, "http://localhost/v1/traces", make(http.Header), "gh-aw", "http/json", make([]lifecycle.Record, 257)))
	require.Len(t, deadlines, 2)
	assert.True(t, deadlines[1].After(deadlines[0]))

	deadlines = nil
	parentDeadline := time.Now().Add(time.Second)
	ctx, cancel := context.WithDeadline(t.Context(), parentDeadline)
	defer cancel()
	require.NoError(t, exportAdoptionBatches(ctx, client, "http://localhost/v1/traces", make(http.Header), "gh-aw", "http/json", make([]lifecycle.Record, 257)))
	require.Len(t, deadlines, 2)
	assert.Equal(t, parentDeadline, deadlines[0])
	assert.Equal(t, parentDeadline, deadlines[1])
}

func TestLogsAdoptionOTLPBatchesReportPartialDelivery(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", server.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "http/json")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS", "")
	t.Setenv("OTEL_EXPORTER_OTLP_HEADERS", "")
	err := exportAdoptionOTLP(t.Context(), make([]lifecycle.Record, 600))
	require.ErrorContains(t, err, "256 of 600 records confirmed exported")
	require.ErrorContains(t, err, "failed batch may have been partially accepted")
	require.ErrorContains(t, err, "HTTP 503")
	assert.EqualValues(t, 2, calls.Load())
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
