package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strconv"

	"github.com/github/gh-aw/pkg/bom"
)

var auditBOMIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+/@:-]{0,199}$`)
var auditBOMImageID = regexp.MustCompile(`^sha256:([a-f0-9]{64})$`)
var auditBOMRepoDigest = regexp.MustCompile(`^([a-z0-9][a-z0-9._:/-]{0,255})@sha256:([a-f0-9]{64})$`)

func auditBOMString(data map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := data[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func auditBOMIdentifierValue(data map[string]any, keys ...string) string {
	value := auditBOMString(data, keys...)
	if !auditBOMIdentifier.MatchString(value) {
		return ""
	}
	return value
}

func readAuditBOMFile(path string) ([]byte, error) {
	// Reuse the bounded reader and reject symbolic links in parent directories.
	if err := validateSubagentSessionSource(path); err != nil {
		return nil, err
	}
	return readATIFSessionFile(path)
}

func readAuditBOMEvidence(runDir string, runID int64) (map[string]any, []bom.Entry, []string) {
	path, err := findUnifiedSessionPath(runDir)
	if err != nil || path == "" {
		return nil, unresolvedAuditBOMEntries(nil), []string{"unified session evidence unavailable"}
	}
	content, err := readAuditBOMFile(path)
	if err != nil {
		return nil, unresolvedAuditBOMEntries(nil), []string{"unified session evidence unreadable"}
	}
	info, entries, err := parseAuditBOMEvidence(content, runID)
	if err != nil {
		return nil, unresolvedAuditBOMEntries(nil), []string{"unified session evidence invalid or conflicting"}
	}
	return info, unresolvedAuditBOMEntries(entries), nil
}

func parseAuditBOMEvidence(content []byte, runID int64) (map[string]any, []bom.Entry, error) {
	reader := bufio.NewReader(bytes.NewReader(content))
	header := false
	var info map[string]any
	var entries []bom.Entry
	for {
		line, oversized, readErr := readUnifiedSessionLine(reader)
		if oversized {
			return nil, nil, errors.New("oversized session record")
		}
		if len(bytes.TrimSpace(line)) > 0 {
			var event unifiedDetectionEvent
			if json.Unmarshal(line, &event) != nil {
				return nil, nil, errors.New("malformed session record")
			}
			if !header {
				if err := validateUnifiedDetectionHeader(event); err != nil {
					return nil, nil, err
				}
				header = true
			} else {
				var data map[string]any
				if json.Unmarshal(event.Data, &data) != nil {
					return nil, nil, errors.New("malformed session data")
				}
				if event.Type == "workflow.info" && event.Provenance.Component == "workflow" {
					if !auditBOMRunMatches(data, runID) {
						return nil, nil, errors.New("session run identity mismatch")
					}
					if info != nil {
						oldRef := auditBOMString(info, "workflow_ref", "workflowRef", "workflow_id", "workflowId")
						newRef := auditBOMString(data, "workflow_ref", "workflowRef", "workflow_id", "workflowId")
						if oldRef != newRef || auditBOMString(info, "workflow_sha", "workflowSha") != auditBOMString(data, "workflow_sha", "workflowSha") {
							return nil, nil, errors.New("conflicting workflow identity")
						}
					}
					info = data
					entries = append(entries, declaredAuditBOMEntries(data)...)
				}
				entries = append(entries, observedAuditBOMEntries(event, data)...)
				entries = append(entries, recordedAuditBOMContainer(event, data, info, runID)...)
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return nil, nil, readErr
			}
			break
		}
	}
	if !header {
		return nil, nil, errors.New("missing session header")
	}
	return info, entries, nil
}

func auditBOMRunMatches(info map[string]any, runID int64) bool {
	value, ok := info["run_id"]
	if !ok {
		value = info["runId"]
	}
	switch id := value.(type) {
	case string:
		return id == fmtRunID(runID)
	case float64:
		return id == float64(runID)
	default:
		return false
	}
}

func declaredAuditBOMEntries(data map[string]any) []bom.Entry {
	var entries []bom.Entry
	engine := auditBOMIdentifierValue(data, "engine_id", "engineId")
	if engine != "" {
		entries = append(entries, bom.Entry{Type: "application", Name: engine, Version: auditBOMIdentifierValue(data, "agent_version", "agentVersion"), State: "declared", Kind: "engine"})
	}
	for _, field := range []struct{ snake, camel, name string }{
		{"version", "compilerVersion", "gh-aw"},
		{"awf_version", "awfVersion", "agentic-workflows-firewall"},
		{"awmg_version", "mcpgVersion", "mcp-gateway"},
	} {
		if version := auditBOMIdentifierValue(data, field.snake, field.camel); version != "" {
			entries = append(entries, bom.Entry{Type: "application", Name: field.name, Version: version, State: "declared", Kind: "runtime-tool"})
		}
	}
	if model := auditBOMIdentifierValue(data, "model"); model != "" {
		entries = append(entries, bom.Entry{Type: "machine-learning-model", Name: model, State: "declared", Kind: "model"})
	}
	environment, ok := data["executionEnvironment"].(map[string]any)
	if !ok {
		environment, _ = data["execution_environment"].(map[string]any)
	}
	properties := map[string]string{"scope": "activation-runner; not engine-host attestation"}
	for _, key := range []string{"os", "architecture", "imageOS", "imageVersion"} {
		if value := auditBOMIdentifierValue(environment, key); value != "" {
			properties[key] = value
		}
	}
	if len(properties) > 1 {
		entries = append(entries, bom.Entry{Type: "platform", Name: "execution-environment", State: "observed", Kind: "execution-environment", Properties: properties})
	}
	return entries
}

func observedAuditBOMEntries(event unifiedDetectionEvent, data map[string]any) []bom.Entry {
	var entries []bom.Entry
	if event.Provenance.Component == "agent" && (event.Type == "session.start" || event.Type == "session.init") {
		engine := auditBOMIdentifierValue(data, "sourceEngine")
		if engine == "" && auditBOMString(data, "producer") == "copilot-agent" {
			engine = "copilot"
		}
		if engine != "" {
			version := auditBOMIdentifierValue(data, "copilotVersion", "claude_code_version", "cliVersion", "agentVersion")
			state := "observed"
			if version == "" {
				state = "unresolved"
			}
			entries = append(entries, bom.Entry{Type: "application", Name: engine, Version: version, State: state, Kind: "engine"})
		}
		if model := auditBOMIdentifierValue(data, "selectedModel", "model"); model != "" {
			entries = append(entries, bom.Entry{Type: "machine-learning-model", Name: model, State: "observed", Kind: "model", Properties: map[string]string{"identity": "runtime-reported-alias; not immutable weights"}})
		}
	}
	// Routing selections alone are not evidence of an inference request.
	if event.Provenance.Component == "firewall" &&
		(event.Type == "firewall.token_usage" || (event.Type == "firewall.model_routing" && auditBOMString(data, "stage") == "request")) {
		if model := auditBOMIdentifierValue(data, "model", "wireModel", "wire_model"); model != "" {
			entries = append(entries, bom.Entry{Type: "machine-learning-model", Name: model, State: "observed", Kind: "model", Properties: map[string]string{"identity": "request-reported-alias; not immutable weights"}})
		}
		raw := auditBOMString(data, "upstreamEndpoint", "upstream_endpoint", "endpoint", "path")
		entry := bom.Entry{Type: "service", Name: "inference", State: "observed", Kind: "inference-endpoint"}
		if endpoint := auditBOMEndpoint(raw); endpoint != "" {
			entry.Endpoints = []string{endpoint}
			entries = append(entries, entry)
		} else if path := auditBOMInferencePath(raw); path != "" {
			entry.Properties = map[string]string{"api-path": path, "origin": "unknown"}
			entries = append(entries, entry)
		}
	}
	if event.Provenance.Component == "firewall" && event.Type == "firewall.http_access" {
		raw := auditBOMString(data, "host")
		u, err := url.Parse("//" + raw)
		if err == nil && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && auditBOMIdentifier.MatchString(raw) {
			entries = append(entries, bom.Entry{Type: "service", Name: u.Host, State: "observed", Kind: "network-endpoint", Properties: map[string]string{"scope": "network access; inference attribution unknown"}})
		}
	}
	return entries
}

func auditBOMInferencePath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return ""
	}
	switch u.Path {
	case "/chat/completions", "/v1/chat/completions", "/responses", "/v1/responses", "/messages", "/v1/messages":
		return u.Path
	default:
		return ""
	}
}

func auditBOMEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return ""
	}
	// Endpoint paths and query strings can contain credentials. An origin
	// identifies the observed service without retaining request secrets.
	return u.Scheme + "://" + u.Host
}

// Runtime observations describe recorded telemetry, not authenticated
// attestations. Invocation matching rejects stale evidence, not hostile writes.
func recordedAuditBOMContainer(event unifiedDetectionEvent, data, info map[string]any, runID int64) []bom.Entry {
	if event.Type != "runtime.container" || event.Provenance.Component != "runtime" ||
		event.Provenance.Phase != "agent" || event.Provenance.Path != "mcp-logs/runtime-container.json" ||
		auditBOMString(data, "component") != "mcp-gateway" || !auditBOMRunMatches(data, runID) {
		return nil
	}
	attempt := auditBOMAttempt(info)
	if attempt == "" || attempt != auditBOMAttempt(data) {
		return nil
	}
	id := auditBOMImageID.FindStringSubmatch(auditBOMString(data, "imageId"))
	if id == nil {
		return nil
	}
	entries := []bom.Entry{{
		Type: "container", Name: "mcp-gateway-image-config", State: "observed", Kind: "container",
		Hashes: map[string]string{"SHA-256": id[1]},
		Properties: map[string]string{
			"digest-kind": "image-config; not registry manifest",
			"source":      "runner-reported runtime.container; not cryptographic attestation",
		},
	}}
	if digests, ok := data["repoDigests"].([]any); ok && len(digests) <= 100 {
		for _, value := range digests {
			digest, ok := value.(string)
			if !ok {
				continue
			}
			match := auditBOMRepoDigest.FindStringSubmatch(digest)
			if match != nil {
				entries = append(entries, bom.Entry{
					Type: "container", Name: match[1], State: "observed", Kind: "container",
					Hashes: map[string]string{"SHA-256": match[2]},
					Properties: map[string]string{
						"digest-kind": "registry-repodigest", "image-config-sha256": id[1],
						"source": "runner-reported runtime.container; not cryptographic attestation",
					},
				})
			}
		}
	}
	if len(entries) == 1 {
		entries[0].Properties["registry-manifest-digest"] = "unknown"
	}
	return entries
}

func auditBOMAttempt(data map[string]any) string {
	for _, key := range []string{"runAttempt", "run_attempt"} {
		var raw string
		switch value := data[key].(type) {
		case string:
			raw = value
		case float64:
			if value < 1 || value > 9007199254740991 || float64(int64(value)) != value {
				return ""
			}
			raw = strconv.FormatInt(int64(value), 10)
		}
		if attempt, err := strconv.ParseUint(raw, 10, 64); err == nil && attempt > 0 {
			return strconv.FormatUint(attempt, 10)
		}
	}
	return ""
}

func unresolvedAuditBOMEntries(entries []bom.Entry) []bom.Entry {
	for _, kind := range []string{"engine", "container", "model", "inference-endpoint", "execution-environment"} {
		observed := false
		for _, entry := range entries {
			if entry.Kind == kind && entry.State == "observed" {
				observed = true
			}
		}
		if !observed {
			entries = append(entries, bom.Entry{Type: "application", Name: kind + "-observation-unknown", State: "unresolved", Kind: kind})
		}
	}
	return entries
}

func fmtRunID(runID int64) string {
	// Keep run identities decimal without accepting rounded JSON identifiers.
	return strconv.FormatInt(runID, 10)
}
