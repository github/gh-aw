//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

// OTLP/HTTP JSON export of queue spans (otlp.cjs#logSpan as queue code uses it):
// one span "<name>.run" correlated with the run's trace, mirrored to
// /tmp/gh-aw/otel.jsonl and posted to every GH_AW_OTLP_ENDPOINTS collector.
// Export failures are warnings only.

var otlpLog = logger.New("workqueue:telemetry")

const (
	otlpJSONLPath       = "/tmp/gh-aw/otel.jsonl"
	otlpAttributeLength = 1024
	otlpExportTimeout   = 120 * time.Second
	otlpSpanKindClient  = 3
)

var (
	otlpSpanIDPattern    = regexp.MustCompile(`^[a-f0-9]{16}$`)
	otlpSensitiveKey     = regexp.MustCompile(`(?i)token|secret|password|passwd|\bkey\b|auth|credential|api[_-]?key|access[_-]?key`)
	otlpSignalPathSuffix = regexp.MustCompile(`/v1/(?:traces|logs|metrics)$`)
	otlpAzureStream      = regexp.MustCompile(`/streams/Microsoft-OTLP-(?:Traces|Logs|Metrics)/otlp$`)
	otlpBearer           = regexp.MustCompile(`(?i)^\s*bearer\s+\S`)
)

type otlpValue map[string]any

type otlpAttribute struct {
	Key   string    `json:"key"`
	Value otlpValue `json:"value"`
}

func otlpAttr(key string, value telemetryValue) (otlpAttribute, error) {
	switch value.kind {
	case telemetryBoolKind:
		return otlpAttribute{key, otlpValue{"boolValue": value.flag}}, nil
	case telemetryIntKind:
		return otlpAttribute{key, otlpValue{"intValue": value.num}}, nil
	case telemetryStringKind:
		return otlpAttribute{key, otlpValue{"stringValue": value.text}}, nil
	default:
		return otlpAttribute{}, fmt.Errorf("invalid workqueue telemetry value kind: %d", value.kind)
	}
}

func otlpStringAttr(key, value string) otlpAttribute {
	return otlpAttribute{key, otlpValue{"stringValue": value}}
}

// sanitizeOTLPAttributes redacts sensitive keys and truncates long string values.
func sanitizeOTLPAttributes(attributes []otlpAttribute) []otlpAttribute {
	sanitized := make([]otlpAttribute, len(attributes))
	for index, attribute := range attributes {
		text, isString := attribute.Value["stringValue"].(string)
		switch {
		case isString && otlpSensitiveKey.MatchString(attribute.Key):
			attribute = otlpAttribute{attribute.Key, otlpValue{"stringValue": "[REDACTED]"}}
		case isString && len([]rune(text)) > otlpAttributeLength:
			attribute = otlpAttribute{attribute.Key, otlpValue{"stringValue": string([]rune(text)[:otlpAttributeLength])}}
		}
		sanitized[index] = attribute
	}
	return sanitized
}

func otlpGenAIV1(getenv func(string) string) bool {
	for option := range strings.SplitSeq(getenv("OTEL_SEMCONV_STABILITY_OPT_IN"), ",") {
		if strings.TrimSpace(option) == "gen_ai_v1" {
			return true
		}
	}
	return false
}

// otlpResourceAttributes are the GitHub Actions resource attributes of every span.
func otlpResourceAttributes(getenv func(string) string, staged bool) []otlpAttribute {
	attributes := []otlpAttribute{}
	upsert := func(attribute otlpAttribute) {
		for index := range attributes {
			if attributes[index].Key == attribute.Key {
				attributes[index] = attribute
				return
			}
		}
		attributes = append(attributes, attribute)
	}
	addIfAbsent := func(attribute otlpAttribute) {
		for _, existing := range attributes {
			if existing.Key == attribute.Key {
				return
			}
		}
		attributes = append(attributes, attribute)
	}
	for pair := range strings.SplitSeq(getenv("OTEL_RESOURCE_ATTRIBUTES"), ",") {
		key, value, ok := strings.Cut(pair, "=")
		decodedKey, keyErr := url.PathUnescape(strings.TrimSpace(key))
		decodedValue, valueErr := url.PathUnescape(strings.TrimSpace(value))
		if ok && decodedKey != "" && keyErr == nil && valueErr == nil {
			upsert(otlpStringAttr(decodedKey, decodedValue))
		}
	}
	repository, runID := getenv("GITHUB_REPOSITORY"), getenv("GITHUB_RUN_ID")
	runAttempt := cmp.Or(getenv("GITHUB_RUN_ATTEMPT"), "1")
	serverURL := strings.TrimRight(getenv("GITHUB_SERVER_URL"), "/")
	serverURL = cmp.Or(serverURL, "https://github.com")
	upsert(otlpStringAttr("github.repository", repository))
	upsert(otlpStringAttr("github.run_id", runID))
	upsert(otlpStringAttr("github.run_attempt", runAttempt))
	runURL := ""
	if owner, name, ok := strings.Cut(repository, "/"); ok && owner != "" && name != "" && runID != "" {
		runURL = serverURL + "/" + repository + "/actions/runs/" + runID
		upsert(otlpStringAttr("github.actions.run_url", runURL))
	}
	workflowRef := cmp.Or(getenv("GH_AW_CURRENT_WORKFLOW_REF"), getenv("GITHUB_WORKFLOW_REF"))
	for _, pair := range [][2]string{
		{"github.event_name", getenv("GITHUB_EVENT_NAME")}, {"github.ref", getenv("GITHUB_REF")}, {"github.ref_name", getenv("GITHUB_REF_NAME")},
		{"github.head_ref", getenv("GITHUB_HEAD_REF")}, {"github.sha", getenv("GITHUB_SHA")}, {"github.job", getenv("GITHUB_JOB")},
		{"github.workflow_ref", workflowRef}, {"github.actor_id", getenv("GITHUB_ACTOR_ID")}, {"runner.os", getenv("RUNNER_OS")},
		{"runner.arch", getenv("RUNNER_ARCH")}, {"runner.name", getenv("RUNNER_NAME")}, {"runner.environment", getenv("RUNNER_ENVIRONMENT")},
	} {
		if pair[1] != "" {
			upsert(otlpStringAttr(pair[0], pair[1]))
		}
	}
	environment := "production"
	if staged {
		environment = "staging"
	}
	if !otlpGenAIV1(getenv) {
		upsert(otlpStringAttr("deployment.environment", environment))
	}
	optional := func(key, value string) {
		if value != "" {
			addIfAbsent(otlpStringAttr(key, value))
		}
	}
	optional("cicd.pipeline.name", getenv("GITHUB_WORKFLOW"))
	optional("cicd.pipeline.run.id", runID)
	optional("cicd.pipeline.run.url.full", runURL)
	optional("cicd.pipeline.task.name", getenv("GITHUB_JOB"))
	addIfAbsent(otlpStringAttr("vcs.provider.name", "github"))
	if repository != "" {
		addIfAbsent(otlpStringAttr("vcs.repository.url.full", serverURL+"/"+repository))
	}
	optional("vcs.ref.head.name", getenv("GITHUB_REF_NAME"))
	optional("vcs.ref.head.revision", getenv("GITHUB_SHA"))
	addIfAbsent(otlpStringAttr("deployment.environment.name", environment))
	return attributes
}

// otlpEndpoint is one configured collector of GH_AW_OTLP_ENDPOINTS.
type otlpEndpoint struct {
	URL     string `json:"url"`
	Headers string `json:"headers"`
}

func otlpEndpoints(getenv func(string) string) []otlpEndpoint {
	var endpoints []otlpEndpoint
	if json.Unmarshal([]byte(getenv("GH_AW_OTLP_ENDPOINTS")), &endpoints) != nil {
		return nil
	}
	ignoreMissing := strings.EqualFold(strings.TrimSpace(getenv("GH_AW_OTLP_IF_MISSING")), "ignore")
	valid := endpoints[:0]
	for _, endpoint := range endpoints {
		if strings.TrimSpace(endpoint.URL) == "" || (ignoreMissing && endpoint.Headers == "") || otlpEmptyAuthorization(endpoint.Headers) {
			continue
		}
		valid = append(valid, endpoint)
	}
	return valid
}

// otlpHeaders parses OpenTelemetry key=value header pairs.
func otlpHeaders(raw string) map[string]string {
	headers := map[string]string{}
	for pair := range strings.SplitSeq(raw, ",") {
		index := strings.Index(pair, "=")
		if index <= 0 {
			continue
		}
		key, keyErr := url.PathUnescape(pair[:index])
		value, valueErr := url.PathUnescape(pair[index+1:])
		if keyErr == nil && valueErr == nil && strings.TrimSpace(key) != "" {
			headers[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return headers
}

var otlpEmptySchemes = []string{"api-key", "apikey", "basic", "bearer", "concealed", "digest", "dpop", "dsn", "gnap", "hoba", "mutual", "negotiate", "oauth", "privatetoken", "scram-sha-1", "scram-sha-256", "sentry", "vapid"}

func otlpEmptyAuthorization(raw string) bool {
	for key, value := range otlpHeaders(raw) {
		key = strings.ToLower(key)
		if (key == "authorization" || key == "x-sentry-auth") && (value == "" || containsString(otlpEmptySchemes, strings.ToLower(value))) {
			return true
		}
	}
	return false
}

// otlpTracesURL is the traces URL of a collector endpoint: a trailing
// /v1/traces, /v1/logs or /v1/metrics signal path is replaced by /v1/traces,
// and an Azure Monitor stream is pointed at its traces stream.
func otlpTracesURL(endpoint string) string {
	base, suffix := endpoint, ""
	if index := strings.IndexAny(endpoint, "?#"); index >= 0 {
		base, suffix = endpoint[:index], endpoint[index:]
	}
	base = otlpSignalPathSuffix.ReplaceAllString(strings.TrimRight(base, "/"), "")
	base = otlpAzureStream.ReplaceAllString(base, "/streams/Microsoft-OTLP-Traces/otlp")
	return base + "/v1/traces" + suffix
}

// telemetryControlErrorType is the control classification of a failure.
func telemetryControlErrorType(err error) string { return controlErrorCode(err) }

// defaultSpanExporter emits one queue operation span over OTLP.
func defaultSpanExporter(getenv func(string) string, name string, attributes []telemetryAttribute, start, end time.Time, isError bool) {
	traceID := getenv("GITHUB_AW_OTEL_TRACE_ID")
	var awInfo struct {
		Staged       bool   `json:"staged"`
		CLIVersion   any    `json:"cli_version"`
		AgentVersion string `json:"agent_version"`
		Version      string `json:"version"`
	}
	if data, err := os.ReadFile("/tmp/gh-aw/aw_info.json"); err == nil {
		if err := json.Unmarshal(data, &awInfo); err != nil {
			otlpLog.Printf("aw_info.json is not valid JSON: %v", err)
		}
	}
	scopeVersion, _ := awInfo.CLIVersion.(string)
	for _, candidate := range []string{getenv("GH_AW_INFO_CLI_VERSION"), awInfo.AgentVersion, awInfo.Version, getenv("GH_AW_INFO_VERSION"), "unknown"} {
		scopeVersion = cmp.Or(scopeVersion, candidate)
	}
	serviceName := cmp.Or(getenv("OTEL_SERVICE_NAME"), "gh-aw")
	spanAttributes := make([]otlpAttribute, len(attributes))
	for index, attribute := range attributes {
		converted, err := otlpAttr(attribute.Key, attribute.Value)
		if err != nil {
			otlpLog.Printf("invalid telemetry attribute: %v", err)
			fmt.Fprintln(os.Stderr, "[work-queue] Telemetry emission failed; queue state and publication are unchanged.")
			return
		}
		spanAttributes[index] = converted
	}
	spanID := make([]byte, 8)
	_, _ = rand.Read(spanID)
	statusCode := 1
	if isError {
		statusCode = 2
	} else if otlpGenAIV1(getenv) {
		statusCode = 0
	}
	span := map[string]any{
		"traceId": traceID, "spanId": hex.EncodeToString(spanID), "name": name + ".run", "kind": otlpSpanKindClient,
		"startTimeUnixNano": strconv.FormatInt(start.UnixMilli()*1_000_000, 10), "endTimeUnixNano": strconv.FormatInt(end.UnixMilli()*1_000_000, 10),
		"status": map[string]any{"code": statusCode}, "attributes": sanitizeOTLPAttributes(spanAttributes),
	}
	if parent := getenv("GITHUB_AW_OTEL_PARENT_SPAN_ID"); otlpSpanIDPattern.MatchString(parent) && parent != strings.Repeat("0", 16) {
		span["parentSpanId"] = parent
	}
	resource := []otlpAttribute{otlpStringAttr("service.name", serviceName)}
	if scopeVersion != "unknown" {
		resource = append(resource, otlpStringAttr("service.version", scopeVersion))
	}
	resource = append(resource, otlpResourceAttributes(getenv, awInfo.Staged || getenv("GH_AW_INFO_STAGED") == "true")...)
	scope := map[string]any{"scope": map[string]any{"name": "gh-aw", "version": scopeVersion}, "spans": []any{span}}
	if otlpGenAIV1(getenv) {
		scope["schemaUrl"] = "https://opentelemetry.io/schemas/1.45.0"
	}
	payload, err := json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource": map[string]any{"attributes": sanitizeOTLPAttributes(resource)}, "scopeSpans": []any{scope},
	}}})
	if err != nil {
		fmt.Fprintln(os.Stderr, "[work-queue] Telemetry emission failed; queue state and publication are unchanged.")
		return
	}
	appendOTLPLine(payload)
	for _, endpoint := range otlpEndpoints(getenv) {
		postOTLPTraces(endpoint, payload)
	}
}

// postOTLPTraces posts a traces payload with two retries (100 ms, 200 ms).
func postOTLPTraces(endpoint otlpEndpoint, payload []byte) {
	headers := otlpHeaders(endpoint.Headers)
	rejectRedirects := false
	for key, value := range headers {
		switch strings.ToLower(key) {
		case "content-type":
			delete(headers, key)
		case "authorization", "x-sentry-auth":
			if otlpBearer.MatchString(value) {
				rejectRedirects = true
			}
		}
	}
	client := &http.Client{Timeout: otlpExportTimeout}
	if rejectRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	target := otlpTracesURL(endpoint.URL)
	for attempt := range 3 {
		if attempt > 0 {
			time.Sleep(time.Duration(100<<(attempt-1)) * time.Millisecond)
		}
		request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, target, bytes.NewReader(payload))
		if err != nil {
			fmt.Fprintln(os.Stderr, "OTLP export error: invalid collector URL")
			return
		}
		request.Header.Set("Content-Type", "application/json")
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		status, err := sendOTLP(client, request)
		if err != nil {
			if attempt == 2 {
				fmt.Fprintln(os.Stderr, "OTLP export error after 3 attempts: export failed")
			}
			continue
		}
		switch {
		case status >= 200 && status <= 299:
			return
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			fmt.Fprintf(os.Stderr, "OTLP export authorization failed: HTTP %d. Check this collector's configured authorization header and write permissions; unchanged credentials will not be retried.\n", status)
			return
		case rejectRedirects && status >= 300 && status <= 399:
			fmt.Fprintln(os.Stderr, "OTLP export redirect rejected; configure the collector URL directly")
			return
		case attempt == 2:
			fmt.Fprintf(os.Stderr, "OTLP export failed after 3 attempts: HTTP %d\n", status)
		}
	}
}

// sendOTLP performs one export request and returns the response status.
func sendOTLP(client *http.Client, request *http.Request) (int, error) {
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode, nil
}

// appendOTLPLine mirrors a payload to the local OTLP JSONL file; failures are
// ignored like every other export failure.
func appendOTLPLine(payload []byte) {
	if os.MkdirAll("/tmp/gh-aw", constants.DirPermPublic) != nil {
		return
	}
	file, err := os.OpenFile(otlpJSONLPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, constants.FilePermPublic)
	if err != nil {
		return
	}
	defer func() { _ = file.Close() }()
	_, _ = file.Write(append(payload, '\n'))
}
