package cli

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/lifecycle"
	"google.golang.org/protobuf/encoding/protowire"
)

const adoptionSpanName = "gh-aw.adoption"

func exportLogsAdoptionReports(ctx context.Context, enabled bool, reports []OutcomesData) {
	if !enabled {
		return
	}
	var records []lifecycle.Record
	for _, report := range reports {
		if report.Live {
			records = append(records, report.Records...)
		}
	}
	reportAdoptionOTLPError(exportAdoptionOTLP(ctx, records))
}

func reportAdoptionOTLPError(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Adoption OTLP export: "+err.Error()))
	}
}

func exportAdoptionOTLP(ctx context.Context, records []lifecycle.Record) error {
	if len(records) == 0 {
		return nil
	}
	traceEndpoint := lookupEnv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")
	rawEndpoint := cmp.Or(traceEndpoint, lookupEnv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if rawEndpoint == "" {
		return errors.New("set OTEL_EXPORTER_OTLP_ENDPOINT or OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")
	}
	endpoint, err := parseOTELTracesURL(rawEndpoint, traceEndpoint != "")
	if err != nil {
		return err
	}
	protocol := cmp.Or(lookupEnv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL"), lookupEnv("OTEL_EXPORTER_OTLP_PROTOCOL"), "http/json")
	if protocol != "http/json" && protocol != "http/protobuf" {
		return errors.New("use http/json or http/protobuf for the OTLP traces protocol")
	}
	headers := make(http.Header)
	if raw := cmp.Or(lookupEnv("OTEL_EXPORTER_OTLP_TRACES_HEADERS"), lookupEnv("OTEL_EXPORTER_OTLP_HEADERS")); raw != "" {
		headers, err = envOTELHeaders(endpoint, raw)
		if err != nil {
			return err
		}
	}
	service := cmp.Or(lookupEnv("OTEL_SERVICE_NAME"), "gh-aw")
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return exportAdoptionBatches(ctx, client, endpoint.String(), headers, service, protocol, records)
}

func exportAdoptionBatches(ctx context.Context, client *http.Client, endpoint string, headers http.Header, service, protocol string, records []lifecycle.Record) error {
	exported := 0
	for batch := range slices.Chunk(records, 256) {
		body, contentType, err := encodeAdoptionSpans(batch, service, protocol == "http/protobuf")
		if err != nil {
			return fmt.Errorf("%d of %d records confirmed exported: could not encode OTLP request", exported, len(records))
		}
		err = func() error {
			batchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(batchCtx, http.MethodPost, endpoint, bytes.NewReader(body))
			if err != nil {
				return fmt.Errorf("%d of %d records confirmed exported: could not create OTLP request", exported, len(records))
			}
			req.Header = headers.Clone()
			req.Header.Set("Content-Type", contentType)
			req.Header.Set("Accept", contentType)
			if err := sendAdoptionSpans(client, req, protocol); err != nil {
				return fmt.Errorf("%d of %d records confirmed exported; failed batch may have been partially accepted: %w", exported, len(records), err)
			}
			return nil
		}()
		if err != nil {
			return err
		}
		exported += len(batch)
	}
	return nil
}

func sendAdoptionSpans(client *http.Client, req *http.Request, protocol string) error {
	response, err := client.Do(req)
	if err != nil {
		return errors.New("request failed (network, TLS, or timeout); details withheld")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("collector returned HTTP %d; response withheld", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, envOTELResponseLimit+1))
	if err != nil || len(data) > envOTELResponseLimit {
		return errors.New("collector response unreadable or exceeds 64 KiB")
	}
	if len(data) == 0 {
		return nil
	}
	if protocol == "http/protobuf" {
		err = envOTELProtoResponse(data)
	} else {
		err = envOTELJSONResponse(data)
	}
	if err != nil {
		return errors.New("collector response was malformed or rejected spans; response withheld")
	}
	return nil
}

type adoptionSpanAttribute struct {
	Key   string            `json:"key"`
	Value adoptionSpanValue `json:"value"`
}

type adoptionSpanValue struct {
	String string `json:"stringValue,omitempty"`
	Bool   *bool  `json:"boolValue,omitempty"`
}

func adoptionStringAttr(key, value string) adoptionSpanAttribute {
	return adoptionSpanAttribute{Key: key, Value: adoptionSpanValue{String: value}}
}

func adoptionAttributes(record lifecycle.Record) []adoptionSpanAttribute {
	return []adoptionSpanAttribute{
		adoptionStringAttr("github.server", record.Host),
		adoptionStringAttr("github.repository", record.Repository),
		adoptionStringAttr("github.run_id", strconv.FormatInt(record.RunID, 10)),
		adoptionStringAttr("github.run_attempt", strconv.Itoa(record.RunAttempt)),
		adoptionStringAttr("gh-aw.workflow.path", record.Workflow),
		adoptionStringAttr("gh-aw.delivery.id", record.ID),
		adoptionStringAttr("gh-aw.safe_output.type", record.Type),
		adoptionStringAttr("gh-aw.adoption.state", record.Adoption.State),
		adoptionStringAttr("gh-aw.adoption.signal", record.Adoption.Signal),
		adoptionStringAttr("gh-aw.adoption.coverage", record.Adoption.Coverage),
		adoptionStringAttr("gh-aw.adoption.source", record.Adoption.Source),
		adoptionStringAttr("gh-aw.adoption.rule_version", record.Adoption.RuleVersion),
		adoptionStringAttr("gh-aw.adoption.acceptance_kind", record.Adoption.AcceptanceKind),
		{Key: "gh-aw.adoption.human_verified", Value: adoptionSpanValue{Bool: &record.Adoption.HumanVerified}},
		adoptionStringAttr("gh-aw.survival.state", record.Survival.State),
		adoptionStringAttr("gh-aw.survival.coverage", record.Survival.Coverage),
	}
}

func encodeAdoptionSpans(records []lifecycle.Record, service string, binary bool) ([]byte, string, error) {
	type span struct {
		TraceID    string                  `json:"traceId"`
		SpanID     string                  `json:"spanId"`
		Name       string                  `json:"name"`
		Kind       int                     `json:"kind"`
		Start      int64                   `json:"startTimeUnixNano,string"`
		End        int64                   `json:"endTimeUnixNano,string"`
		Attributes []adoptionSpanAttribute `json:"attributes"`
	}
	var spans []span
	var scope []byte
	resourceAttr := adoptionStringAttr("service.name", service)
	for _, record := range records {
		traceID, spanID := [16]byte{}, [8]byte{}
		at := record.Adoption.ObservedAt.UnixNano()
		attrs := slices.DeleteFunc(adoptionAttributes(record), func(attr adoptionSpanAttribute) bool {
			return attr.Value == (adoptionSpanValue{})
		})
		sum := sha256.Sum256(encodeAdoptionSpanProto(traceID, spanID, at, attrs))
		copy(traceID[:], sum[:16])
		copy(spanID[:], sum[16:24])
		if traceID == [16]byte{} {
			traceID[15] = 1
		}
		if spanID == [8]byte{} {
			spanID[7] = 1
		}
		if binary {
			scope = otlpBytes(scope, 2, encodeAdoptionSpanProto(traceID, spanID, at, attrs))
		} else {
			spans = append(spans, span{hex.EncodeToString(traceID[:]), hex.EncodeToString(spanID[:]), adoptionSpanName, 1, at, at, attrs})
		}
	}
	if binary {
		resource := otlpBytes(nil, 1, encodeAdoptionAttrProto(resourceAttr))
		resourceSpans := otlpBytes(otlpBytes(nil, 1, resource), 2, scope)
		return otlpBytes(nil, 1, resourceSpans), "application/x-protobuf", nil
	}
	body, err := json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": []adoptionSpanAttribute{resourceAttr}},
		"scopeSpans": []any{map[string]any{"spans": spans}},
	}}})
	return body, "application/json", err
}

// These fields follow the OTLP Span and KeyValue messages.
func encodeAdoptionSpanProto(traceID [16]byte, spanID [8]byte, at int64, attrs []adoptionSpanAttribute) []byte {
	out := otlpBytes(nil, 1, traceID[:])
	out = otlpBytes(out, 2, spanID[:])
	out = otlpBytes(out, 5, []byte(adoptionSpanName))
	out = otlpVarint(out, 6, 1)
	out = protowire.AppendFixed64(protowire.AppendTag(out, 7, protowire.Fixed64Type), uint64(at))
	out = protowire.AppendFixed64(protowire.AppendTag(out, 8, protowire.Fixed64Type), uint64(at))
	for _, attr := range attrs {
		out = otlpBytes(out, 9, encodeAdoptionAttrProto(attr))
	}
	return out
}

func encodeAdoptionAttrProto(attr adoptionSpanAttribute) []byte {
	var value []byte
	switch {
	case attr.Value.Bool != nil:
		var number uint64
		if *attr.Value.Bool {
			number = 1
		}
		value = otlpVarint(nil, 2, number)
	default:
		value = otlpBytes(nil, 1, []byte(attr.Value.String))
	}
	return otlpBytes(otlpBytes(nil, 1, []byte(attr.Key)), 2, value)
}

func otlpBytes(out []byte, field protowire.Number, value []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(out, field, protowire.BytesType), value)
}

func otlpVarint(out []byte, field protowire.Number, value uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(out, field, protowire.VarintType), value)
}
