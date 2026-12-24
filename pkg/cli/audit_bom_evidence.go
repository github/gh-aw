package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/lockmanifest"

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

type auditInventoryChange struct {
	Source  string   `json:"source"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

func parseAuditBOMEvidence(content []byte, runID int64) (map[string]any, []bom.Entry, []auditInventoryChange, error) {
	return parseAuditBOMEvidenceWithSource(content, runID, nil)
}

func parseAuditBOMEvidenceWithSource(content []byte, runID int64, trusted func(component, phase, path string) bool) (map[string]any, []bom.Entry, []auditInventoryChange, error) {
	reader := bufio.NewReader(bytes.NewReader(content))
	header := false
	var info map[string]any
	var entries []bom.Entry
	var pendingMCP []unifiedDetectionEvent
	var changes []auditInventoryChange
	inventories := make(map[string][]string)
	for {
		line, oversized, readErr := readUnifiedSessionLine(reader)
		if oversized {
			return nil, nil, nil, errors.New("oversized session record")
		}
		if len(bytes.TrimSpace(line)) > 0 {
			var event unifiedDetectionEvent
			if json.Unmarshal(line, &event) != nil {
				return nil, nil, nil, errors.New("malformed session record")
			}
			if !header {
				if err := validateUnifiedDetectionHeader(event); err != nil {
					return nil, nil, nil, err
				}
				header = true
			} else {
				var data map[string]any
				if json.Unmarshal(event.Data, &data) != nil {
					return nil, nil, nil, errors.New("malformed session data")
				}
				p := event.Provenance
				if event.Type == "workflow.info" && p.Component == "workflow" && (trusted == nil || trusted(p.Component, p.Phase, p.Path)) {
					if !auditBOMRunMatches(data, runID) {
						return nil, nil, nil, errors.New("session run identity mismatch")
					}
					if info != nil {
						oldRef := auditBOMString(info, "workflow_ref", "workflowRef", "workflow_id", "workflowId")
						newRef := auditBOMString(data, "workflow_ref", "workflowRef", "workflow_id", "workflowId")
						if oldRef != newRef || auditBOMString(info, "workflow_sha", "workflowSha") != auditBOMString(data, "workflow_sha", "workflowSha") {
							return nil, nil, nil, errors.New("conflicting workflow identity")
						}
					}
					info = data
					entries = append(entries, declaredAuditBOMEntries(data)...)
				}
				if event.Provenance.Phase != "detection" {
					entries = append(entries, observedAuditBOMEntries(event, data)...)
				}
				if event.Type == "runtime.container" || event.Type == "mcp.inventory" {
					pendingMCP = append(pendingMCP, event)
					continue
				}
				runtime := runtimeAgBOMEntries(event, data)
				entries = append(entries, runtime...)
				if (event.Type == "session.init" || event.Type == "session.start") && event.Provenance.Component == "agent" && event.Provenance.Phase == "agent" {
					if _, ok := data["availableTools"].([]any); ok {
						source := "agent:" + auditBOMIdentifierValue(data, "sourceEngine")
						changes = append(changes, recordAuditInventoryChange(inventories, source, runtime)...)
					}
				}
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return nil, nil, nil, readErr
			}
			break
		}
	}
	if !header {
		return nil, nil, nil, errors.New("missing session header")
	}
	for _, event := range pendingMCP {
		var data map[string]any
		if err := json.Unmarshal(event.Data, &data); err != nil {
			return nil, nil, nil, errors.New("malformed gateway evidence")
		}
		if event.Type == "runtime.container" {
			entries = append(entries, recordedAuditBOMContainer(event, data, info, runID)...)
		} else if event.Provenance.Component == "mcp" && event.Provenance.Phase == "agent" &&
			(event.Provenance.Path == "mcp-logs/runtime-inventory.json" || event.Provenance.Path == "agent/mcp-logs/runtime-inventory.json") &&
			auditBOMRunMatches(data, runID) && auditBOMAttempt(info) != "" && auditBOMAttempt(data) == auditBOMAttempt(info) {
			entries = append(entries, auditMCPInventory(data)...)
		}
	}
	return info, unresolvedAuditBOMEntries(entries), changes, nil
}

func recordAuditInventoryChange(inventories map[string][]string, source string, entries []bom.Entry) []auditInventoryChange {
	var current []string
	for _, entry := range entries {
		if entry.Kind == "tool" && entry.State == "available" {
			current = append(current, entry.Properties["owner"]+"/"+entry.Name)
		}
	}
	slices.Sort(current)
	current = slices.Compact(current)
	previous, seen := inventories[source]
	inventories[source] = current
	if !seen || slices.Equal(previous, current) {
		return nil
	}
	change := auditInventoryChange{Source: source}
	for _, name := range current {
		if _, ok := slices.BinarySearch(previous, name); !ok {
			change.Added = append(change.Added, name)
		}
	}
	for _, name := range previous {
		if _, ok := slices.BinarySearch(current, name); !ok {
			change.Removed = append(change.Removed, name)
		}
	}
	return []auditInventoryChange{change}
}

func auditBOMRunMatches(info map[string]any, runID int64) bool {
	value, ok := info["run_id"]
	if !ok {
		value = info["runId"]
	}
	return auditBOMRunIDMatches(value, runID)
}

func auditBOMRunIDMatches(value any, runID int64) bool {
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
		{"cli_version", "cliVersion", "gh-aw"},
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
	if data["cacheMemory"] == true {
		entries = append(entries, bom.Entry{Kind: "memory_store", Name: "cache-memory", State: "declared", Properties: map[string]string{"store_type": "actions-cache"}})
	}
	peers, _ := data["subagentModels"].([]any)
	for _, value := range peers {
		peer, _ := value.(map[string]any)
		if name := auditBOMIdentifierValue(peer, "name"); name != "" {
			entries = append(entries, bom.Entry{Kind: "a2a_peer", Name: name, State: "declared", Properties: map[string]string{"model_alias": auditBOMIdentifierValue(peer, "model")}})
		}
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
			entries = append(entries, bom.Entry{Type: "machine-learning-model", Name: model, State: "observed", Kind: "model", Properties: map[string]string{"identity": "runtime-reported-alias; not immutable weights", "provider": auditBOMIdentifierValue(data, "provider")}})
		}
	}
	// Routing selections alone are not evidence of an inference request.
	if event.Provenance.Component == "firewall" &&
		(event.Type == "firewall.token_usage" || (event.Type == "firewall.model_routing" && auditBOMString(data, "stage") == "request")) {
		if model := auditBOMIdentifierValue(data, "model", "wireModel", "wire_model"); model != "" {
			entries = append(entries, bom.Entry{Type: "machine-learning-model", Name: model, State: "used", Kind: "model", Properties: map[string]string{"identity": "request-reported-alias; not immutable weights", "provider": auditBOMIdentifierValue(data, "provider", "selectedProvider", "selected_provider")}})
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

func declaredManifestAgBOMEntries(lock []byte) ([]bom.Entry, error) {
	manifest, err := lockmanifest.Extract(string(lock))
	if err != nil || manifest == nil {
		return nil, err
	}
	var entries []bom.Entry
	for _, server := range manifest.MCPServers {
		if !auditBOMIdentifier.MatchString(server.Name) {
			continue
		}
		entries = append(entries, bom.Entry{Name: server.Name, Kind: "mcp_server", State: "declared"})
		capability := bom.Entry{Name: server.Name, Kind: "agent_capability", State: "declared", Properties: map[string]string{"owner": server.Name}}
		var allowed []string
		for _, tool := range server.Tools {
			if tool == "*" {
				allowed = append(allowed, tool)
			} else if auditBOMIdentifier.MatchString(tool) {
				allowed = append(allowed, tool)
				entries = append(entries, auditMCPTool(server.Name, tool, "declared"))
			}
		}
		slices.Sort(allowed)
		capability.Properties["allowed_tools"] = strings.Join(slices.Compact(allowed), ",")
		entries = append(entries, capability)
	}
	for _, spec := range manifest.Skills {
		if auditBOMIdentifier.MatchString(spec) {
			entries = append(entries, bom.Entry{Name: spec, Kind: "skill", State: "declared"})
		}
	}
	for _, memory := range manifest.MemoryValidationScripts {
		if auditBOMIdentifier.MatchString(memory.Memory) {
			entries = append(entries, bom.Entry{Name: memory.Memory, Kind: "memory_store", State: "declared"})
		}
	}
	return entries, nil
}

func auditMCPTool(server, name, state string) bom.Entry {
	return bom.Entry{Kind: "tool", Name: name, State: state, Properties: map[string]string{
		"owner": server, "provider": server, "capability": "mcp." + server + "." + name,
	}}
}

func runtimeAgBOMEntries(event unifiedDetectionEvent, data map[string]any) []bom.Entry {
	var entries []bom.Entry
	agent := event.Provenance.Component == "agent" && event.Provenance.Phase == "agent"
	add := func(kind, name, state string, properties map[string]string) {
		if name != "" {
			entries = append(entries, bom.Entry{Kind: kind, Name: name, State: state, Properties: properties})
		}
	}
	switch event.Type {
	case "session.start", "session.init":
		if agent {
			if id := auditBOMIdentifierValue(data, "sessionId", "session_id"); id != "" && data["parentToolUseId"] == nil && data["parentToolCallId"] == nil {
				entries = append(entries, bom.Entry{Kind: "execution-identity", Name: "session_id", Version: id})
			}
			tools, _ := data["availableTools"].([]any)
			for _, raw := range tools {
				if name, ok := raw.(string); ok && auditBOMIdentifier.MatchString(name) {
					if server, tool, ok := splitAuditMCPTool(name); ok {
						entries = append(entries, auditMCPTool(server, tool, "available"))
					} else {
						add("tool", name, "available", map[string]string{"owner": "agent-native"})
					}
				}
			}
		}
	case "workflow.job_result":
		if event.Provenance.Component == "workflow" && auditBOMString(data, "jobId") == "agent" {
			entries = append(entries, bom.Entry{Kind: "execution-identity", Name: "job_id", Version: "agent"})
		}
	case "model.inventory":
		if event.Provenance.Component != "firewall" || event.Provenance.Phase != "agent" {
			break
		}
		endpoints, _ := data["endpoints"].([]any)
		for _, value := range endpoints {
			endpoint, _ := value.(map[string]any)
			provider := auditBOMIdentifierValue(endpoint, "provider")
			if endpoint["configured"] == false {
				add("agent_capability", provider, "unavailable", map[string]string{"capability": "model.inference", "availability": "unavailable"})
				continue
			}
			models, _ := endpoint["models"].([]any)
			if endpoint["configured"] == true || len(models) > 0 {
				add("agent_capability", provider, "available", map[string]string{"capability": "model.inference"})
			}
			for _, value := range models {
				if name, ok := value.(string); ok && auditBOMIdentifier.MatchString(name) {
					add("model", name, "available", map[string]string{"provider": provider})
				}
			}
		}
	case "mcp.configuration":
		if event.Provenance.Component == "mcp" && event.Provenance.Phase == "agent" {
			entries = append(entries, auditMCPConfiguration(data)...)
		}
	case "mcp.tool_call", "mcp.rpc.request", "tool.execution_start":
		if event.Type == "tool.execution_start" && !agent ||
			event.Type != "tool.execution_start" && (event.Provenance.Component != "mcp" || event.Provenance.Phase != "agent") ||
			event.Type == "mcp.rpc.request" && auditBOMString(data, "method") != "tools/call" {
			break
		}
		name := auditBOMIdentifierValue(data, "toolName")
		server := auditBOMIdentifierValue(data, "serverName", "mcpServerName")
		if server == "" && agent {
			if owner, tool, ok := splitAuditMCPTool(name); ok {
				server, name = owner, tool
			}
		}
		if name != "" && server != "" {
			entries = append(entries, auditMCPTool(server, name, "used"))
		} else if agent {
			add("tool", name, "used", map[string]string{"owner": "agent-native"})
		}
	case "safe_output.result":
		if event.Provenance.Component == "safe_output" && auditBOMString(data, "status") == "success" {
			if name := auditBOMIdentifierValue(data, "type", "operation", "name"); name != "" {
				entries = append(entries, auditMCPTool("safeoutputs", name, "used"))
			}
		}
	case "agbom.skills":
		if event.Provenance.Component != "skill" || event.Provenance.Phase != "conclusion" {
			break
		}
		items, _ := data["skills"].([]any)
		seen := make(map[string]struct{})
		for i, item := range items {
			skill, _ := item.(map[string]any)
			spec := auditBOMString(skill, "skill")
			enabled, ok := skill["enabled"].(bool)
			status := auditBOMString(skill, "loadStatus")
			if !ok || !auditBOMIdentifier.MatchString(strings.TrimPrefix(strings.TrimPrefix(spec, "./"), ".")) ||
				(!enabled && status != "disabled") || (enabled && status != "loaded" && status != "not_loaded" && status != "unknown") {
				continue
			}
			// Keep the first declaration linked to its manifest component. Repeated
			// references can have independent gates and must not overwrite it.
			owner := ""
			if _, duplicate := seen[spec]; duplicate {
				owner = "frontmatter-" + strconv.Itoa(i+1)
			}
			seen[spec] = struct{}{}
			add("skill", spec, "declared", map[string]string{"owner": owner, "enabled": strconv.FormatBool(enabled), "load_status": status})
			if names, _ := skill["names"].([]any); enabled && len(names) > 0 {
				add("skill", spec, "available", map[string]string{"owner": owner})
			}
		}
	case "skill.inventory":
		if event.Provenance.Component != "skill" {
			break
		}
		items, _ := data["skills"].([]any)
		for _, item := range items {
			skill, _ := item.(map[string]any)
			fields := map[string]string{"owner": auditBOMIdentifierValue(skill, "source"), "scope": auditBOMIdentifierValue(skill, "scope")}
			if match := auditBOMImageID.FindStringSubmatch(auditBOMString(skill, "digest")); match != nil {
				fields["skill_md_sha256"] = match[1]
			}
			add("skill", auditBOMIdentifierValue(skill, "name"), "available", fields)
		}
	case "skill.invoked":
		if agent {
			add("skill", auditBOMIdentifierValue(data, "name"), "used", map[string]string{"owner": auditBOMIdentifierValue(data, "source")})
		}
	case "memory.push":
		if event.Provenance.Component == "memory" {
			add("memory_store", auditBOMIdentifierValue(data, "memoryId"), "observed", nil)
		}
	case "history.retrieval":
		if agent && auditBOMString(data, "status") == "success" {
			add("knowledge_source", "session-history", "used", map[string]string{"source_type": "other"})
		}
	case "subagent.started", "subagent.start":
		if agent {
			add("a2a_peer", auditBOMIdentifierValue(data, "agentName", "agentType", "name", "subagentType"), "used", nil)
		}
	}
	return entries
}

func auditMCPConfiguration(data map[string]any) []bom.Entry {
	var entries []bom.Entry
	servers, _ := data["servers"].([]any)
	for _, value := range servers {
		server, _ := value.(map[string]any)
		name := auditBOMIdentifierValue(server, "serverName")
		if name == "" {
			continue
		}
		fields := make(map[string]string)
		if required, ok := server["required"].(bool); ok {
			fields["required"] = strconv.FormatBool(required)
		}
		switch transport := auditBOMString(server, "transport"); transport {
		case "stdio", "http", "sse", "streamable-http":
			fields["transport"] = transport
		}
		entries = append(entries, bom.Entry{Kind: "mcp_server", Name: name, State: "declared", Properties: fields})
		tools, _ := server["tools"].([]any)
		for _, value := range tools {
			if tool, ok := value.(string); ok && auditBOMIdentifier.MatchString(tool) {
				entries = append(entries, auditMCPTool(name, tool, "declared"))
			}
		}
	}
	return entries
}

func splitAuditMCPTool(name string) (string, string, bool) {
	if rest, found := strings.CutPrefix(name, "mcp__"); found {
		server, tool, ok := strings.Cut(rest, "__")
		if ok && auditBOMIdentifier.MatchString(server) && auditBOMIdentifier.MatchString(tool) {
			return server, tool, true
		}
	}
	return "", "", false
}

func auditMCPInventory(data map[string]any) []bom.Entry {
	var entries []bom.Entry
	servers, _ := data["servers"].([]any)
	for _, value := range servers {
		server, _ := value.(map[string]any)
		name := auditBOMIdentifierValue(server, "name")
		if name == "" {
			continue
		}
		availability := auditBOMString(server, "availability")
		if availability != "available" && availability != "unavailable" {
			continue
		}
		version := auditBOMIdentifierValue(server, "version")
		entry := bom.Entry{Kind: "mcp_server", Name: name, Version: version, State: availability, Properties: map[string]string{"availability": availability}}
		if endpoint := "urn:gh-aw:mcp-gateway:" + name; server["endpoint"] == endpoint {
			entry.Endpoints = []string{endpoint}
		}
		if server["toolListComplete"] == false {
			entry.Properties["tool_list"] = "partial"
		}
		entries = append(entries, entry)
		if availability == "available" {
			tools, _ := server["tools"].([]any)
			for _, value := range tools {
				if tool, ok := value.(string); ok && auditBOMIdentifier.MatchString(tool) {
					entries = append(entries, auditMCPTool(name, tool, "available"))
				}
			}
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
