package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/bom"
)

type auditAgBOMEvidence struct {
	info        map[string]any
	entries     []bom.Entry
	missing     []string
	execution   map[string]any
	changes     []auditInventoryChange
	compiledRAI *bom.RAIRecord
}

func readAuditAgBOMEvidence(ctx context.Context, dir string, runID int64) (auditAgBOMEvidence, error) {
	evidence := auditAgBOMEvidence{execution: map[string]any{"run_id": fmtRunID(runID), "uas_integrity": "unverified"}}
	path, err := findUnifiedSessionPath(dir)
	if err != nil {
		return evidence, fmt.Errorf("locate OBOM session evidence: %w", err)
	}
	if path == "" {
		evidence.missing = append(evidence.missing, "unified session evidence unavailable", "workflow_id unavailable", "job_id unavailable", "session_id unavailable")
		return evidence, nil
	}
	content, err := readAuditBOMFile(path)
	if err != nil {
		return evidence, fmt.Errorf("read OBOM session evidence: %w", err)
	}
	output, err := runSessionParserWithInput(ctx, content, nil, "inspect-checkpoint")
	if err != nil {
		return evidence, fmt.Errorf("inspect OBOM session checkpoint: %w", err)
	}
	var check struct {
		Status     string `json:"status"`
		Reason     string `json:"reason"`
		Checkpoint *struct {
			Algorithm  string `json:"algorithm"`
			Digest     string `json:"digest"`
			EventCount int    `json:"eventCount"`
			Version    int    `json:"version"`
		} `json:"checkpoint"`
	}
	if err := json.Unmarshal(output, &check); err != nil {
		return evidence, errors.New("invalid response from UAS checkpoint verifier")
	}
	switch check.Status {
	case "valid":
		if check.Checkpoint == nil {
			return evidence, errors.New("missing result from UAS checkpoint verifier")
		}
		evidence.execution["uas_integrity"] = "verified"
		evidence.execution["uas_checkpoint"] = check.Checkpoint
	case "absent":
		evidence.missing = append(evidence.missing, "terminal UAS checkpoint unavailable")
	case "invalid":
		return evidence, fmt.Errorf("invalid UAS checkpoint evidence: %s", check.Reason)
	default:
		return evidence, errors.New("unexpected response from UAS checkpoint verifier")
	}
	evidence.info, evidence.entries, evidence.changes, err = parseAuditBOMEvidence(content, runID)
	if err != nil {
		return evidence, fmt.Errorf("invalid OBOM session evidence: %w", err)
	}
	for key, value := range map[string]string{
		"workflow_id":      auditWorkflowID(evidence.info),
		"run_attempt":      auditBOMAttempt(evidence.info),
		"compiler_version": auditBOMIdentifierValue(evidence.info, "cliVersion", "cli_version"),
	} {
		if value != "" {
			evidence.execution[key] = value
		}
	}
	for _, entry := range evidence.entries {
		if entry.Kind == "execution-identity" {
			evidence.execution[entry.Name] = entry.Version
		}
	}
	for _, key := range []string{"workflow_id", "job_id", "session_id"} {
		if _, exists := evidence.execution[key]; !exists {
			evidence.missing = append(evidence.missing, key+" unavailable")
		}
	}
	return evidence, nil
}

const ghAWAgBOMExtension = "x-gh-aw"

type auditAgBOMComponent struct {
	component map[string]any
	partial   map[string]any
	states    map[string]bool
	owner     string
}

func exportAuditAgBOM(evidence auditAgBOMEvidence, runID int64, now time.Time) ([]byte, error) {
	agent := map[string]any{"agent_id": "gh-aw"}
	if match := auditBOMWorkflowRef.FindStringSubmatch(auditBOMString(evidence.info, "workflowRef", "workflow_ref", "workflowId", "workflow_id")); match != nil {
		agent["agent_id"] = match[1] + "/" + match[2]
	}
	components := make(map[string]*auditAgBOMComponent)
	var runtime []map[string]any
	for _, entry := range evidence.entries {
		if entry.Kind == "execution-identity" {
			continue
		}
		key := auditComponentType(entry.Kind)
		if key == "" {
			runtime = append(runtime, map[string]any{"kind": entry.Kind, "name": entry.Name, "version": entry.Version,
				"state": entry.State, "properties": entry.Properties, "hashes": entry.Hashes, "endpoints": entry.Endpoints})
			continue
		}
		owner := entry.Properties["owner"]
		if key == "model" && entry.Properties["provider"] != "" {
			owner = entry.Properties["provider"]
		}
		id, err := auditComponentID(key, owner, entry.Name)
		if err != nil {
			return nil, err
		}
		c := components[id]
		if c == nil {
			c = &auditAgBOMComponent{
				component: map[string]any{"type": key, "id": id, "name": entry.Name},
				partial:   make(map[string]any),
				states:    make(map[string]bool),
				owner:     owner,
			}
			components[id] = c
		}
		c.states[entry.State] = true
		for _, field := range []string{"provider", "capability", "scope", "store_type", "source_type", "skill_md_sha256", "transport", "required", "allowed_tools", "availability", "tool_list", "model_alias"} {
			if value := entry.Properties[field]; value != "" {
				c.partial[field] = value
			}
		}
		if identity := entry.Properties["identity"]; identity != "" {
			runtime = append(runtime, map[string]any{"component_id": id, "identity": identity, "state": entry.State})
		}
		if entry.Kind == "inference-endpoint" {
			runtime = append(runtime, map[string]any{"component_id": id, "kind": entry.Kind, "properties": entry.Properties, "endpoints": entry.Endpoints})
		}
		if entry.Version != "" && (c.component["version"] == nil || entry.State != "declared") {
			c.component["version"] = entry.Version
		}
		if len(entry.Endpoints) > 0 {
			c.component["endpoint"] = entry.Endpoints[0]
		}
	}
	graph := make([]map[string]any, 0, len(components))
	var partial []map[string]any
	var inventory, inventoryPartial []map[string]any
	usage := make(map[string][]string)
	for _, id := range slices.Sorted(maps.Keys(components)) {
		c := components[id]
		if c.states["used"] {
			usage["used"] = append(usage["used"], id)
		}
		if c.states["observed"] {
			usage["observed"] = append(usage["observed"], id)
		}
		origin, source := "system", "workflow-configuration"
		if c.states["available"] {
			origin, source = "tool_output", "runtime-discovery"
		} else if !c.states["declared"] {
			origin, source = "tool_output", "unified-session-observation"
		}
		c.component["registration_provenance"] = map[string]any{"provenance_id": id + ":registration", "origin": origin, "source_id": source}
		c.partial["declared"] = c.states["declared"]
		c.partial["available"] = c.states["available"]
		if c.owner != "" {
			c.partial["owner"] = c.owner
		}
		c.component[ghAWAgBOMExtension] = c.partial
		if completeAuditAgBOMComponent(c) {
			graph = append(graph, c.component)
			if c.states["available"] || c.states["declared"] {
				inventory = append(inventory, c.component)
			}
		} else {
			partial = append(partial, c.component)
			if c.states["available"] || c.states["declared"] {
				inventoryPartial = append(inventoryPartial, c.component)
			}
		}
	}
	linkAuditAgBOMTools(graph, partial)
	projection := map[string]any{"projection_version": 1, "agent": agent, "components": inventory, "partial_components": inventoryPartial}
	inventoryHash, err := bom.AgBOMDigest(projection)
	if err != nil {
		return nil, err
	}
	raiRecord := runtimeRAIRecord(evidence.compiledRAI, evidence.info, evidence.execution)
	evidence.execution["run_id"] = fmtRunID(runID)
	if len(partial) > 0 {
		evidence.missing = append(evidence.missing, "required ACS fields unavailable for partial components")
	}
	if evidence.execution["lock_sha256"] == nil {
		evidence.missing = append(evidence.missing, "lock-sha256 unavailable")
	}
	for _, category := range []string{"native tool availability", "knowledge sources", "memory stores", "agent peers"} {
		evidence.missing = append(evidence.missing, category+" may be incomplete; engine metadata varies")
	}
	slices.Sort(evidence.missing)
	extension := map[string]any{
		"projection_version": 1, "inventory_sha256": inventoryHash, "partial_components": partial,
		"execution": evidence.execution, "usage": usage, "runtime_observations": runtime,
		"inventory_changes": evidence.changes,
		"completeness":      "incomplete", "missing": slices.Compact(evidence.missing),
	}
	if raiRecord != nil {
		extension["rai"] = raiRecord
	}
	return bom.ExportAgBOM(map[string]any{
		"agbom_version": bom.ACSAgBOMVersion, "agent": agent, "components": graph,
		"generated_at":     now.UTC().Format(time.RFC3339Nano),
		ghAWAgBOMExtension: extension,
	})
}

func runtimeRAIRecord(compiled *bom.RAIRecord, info, execution map[string]any) *bom.RAIRecord {
	if compiled == nil {
		return nil
	}
	record := *compiled
	record.Phase = "runtime_posture"
	record.Assessment = nil
	record.SafeOutputs.Outputs = slices.Clone(compiled.SafeOutputs.Outputs)
	record.SBOM = &bom.RAISBOMLink{State: bom.RAIStateUnresolved}
	if ref, ok := execution["sbom_ref"].(string); ok && ref != "" {
		if digest, ok := execution["sbom_sha256"].(string); ok && auditBOMSHA.MatchString(digest) {
			record.SBOM = &bom.RAISBOMLink{State: bom.RAIStateResolved, Ref: ref, SHA256: strings.ToLower(digest)}
		}
	}
	if staged, ok := info["staged"].(bool); ok &&
		record.SafeOutputs.State != bom.RAIStateDisabled && record.SafeOutputs.State != bom.RAIStateNotApplicable {
		value := "direct"
		if staged {
			value = "staged"
		}
		record.SafeOutputs.GlobalStaging = bom.RAISetting{State: bom.RAIStateResolved, Value: value}
		for i := range record.SafeOutputs.Outputs {
			output := &record.SafeOutputs.Outputs[i]
			if staged {
				output.Staging = bom.RAISetting{State: bom.RAIStateResolved, Value: "staged"}
			} else if output.LocalStaging != nil {
				output.Staging = *output.LocalStaging
			}
		}
		if len(record.SafeOutputs.Outputs) > 0 {
			record.SafeOutputs.State = bom.RAIStateResolved
			for _, output := range record.SafeOutputs.Outputs {
				if output.Staging.State == bom.RAIStateUnresolved {
					record.SafeOutputs.State = bom.RAIStateUnresolved
					break
				}
			}
		}
	}
	if runtime, ok := info["agent_runtime"].(string); ok && runtime != "" {
		record.Sandbox.AgentRuntime = bom.RAISetting{State: bom.RAIStateResolved, Value: runtime}
	}
	if enabled, ok := info["firewall_enabled"].(bool); ok {
		value := "disabled"
		if enabled {
			value = "enabled"
		}
		record.Sandbox.Firewall = bom.RAISetting{State: bom.RAIStateResolved, Value: value}
		if enabled {
			if firewallType, ok := info["firewall_type"].(string); ok && firewallType == "squid" {
				record.Sandbox.State = bom.RAIStateResolved
				record.Sandbox.Selected = bom.RAISetting{State: bom.RAIStateResolved, Value: "awf"}
			}
		}
	}
	return &record
}

func auditComponentID(kind, owner, name string) (string, error) {
	digest, err := bom.AgBOMDigest(map[string]string{"kind": kind, "owner": owner, "name": name})
	return "gh-aw:" + kind + ":" + digest, err
}

func auditComponentType(kind string) string {
	switch kind {
	case "model", "mcp_server", "tool", "knowledge_source", "memory_store", "agent_capability", "skill", "a2a_peer":
		return kind
	case "inference-endpoint":
		return "agent_capability"
	default:
		return ""
	}
}

func completeAuditAgBOMComponent(c *auditAgBOMComponent) bool {
	d, fields := c.component, c.partial
	switch d["type"] {
	case "model":
		if value, ok := fields["provider"]; ok {
			d["provider"] = value
		}
		return false // UAS aliases are not model versions or immutable weight identities.
	case "mcp_server":
		if d["endpoint"] == nil || d["version"] == nil {
			return false
		}
		d["mcp_server_fields"] = map[string]any{"tools": []string{}}
	case "tool":
		provider := fields["provider"]
		if provider != nil {
			d["provider"] = provider
		}
		if d["version"] == nil || provider == nil || fields["capability"] == nil {
			return false
		}
		d["tool_fields"] = map[string]any{"capability": fields["capability"]}
	case "knowledge_source":
		if fields["source_type"] == nil {
			return false
		}
		d["knowledge_source_fields"] = map[string]any{"source_type": fields["source_type"]}
	case "memory_store":
		if fields["store_type"] == nil || fields["scope"] != "session" {
			return false
		}
		d["memory_store_fields"] = map[string]any{"scope": fields["scope"], "store_type": fields["store_type"]}
	case "agent_capability":
		if !c.states["available"] && !c.states["declared"] {
			return false
		}
		description := "Capability recorded by GitHub Agentic Workflows"
		if fields["capability"] != nil {
			description = "Inference through the recorded provider"
		}
		d["agent_capability_fields"] = map[string]any{"description": description}
	case "skill":
		return false // Existing UAS records hash SKILL.md, not the complete loadable artifact.
	case "a2a_peer":
		return false // Native subagent events do not assert an A2A endpoint/version.
	}
	return true
}

func linkAuditAgBOMTools(graph, partial []map[string]any) {
	nativeTools, allTools := make(map[string][]string), make(map[string][]string)
	nativeServers := make(map[string]string)
	for _, component := range graph {
		addAuditAgBOMTool(nativeTools, component)
		addAuditAgBOMTool(allTools, component)
		if component["type"] == "mcp_server" {
			name, _ := component["name"].(string)
			id, _ := component["id"].(string)
			nativeServers[name] = id
		}
	}
	for _, component := range partial {
		addAuditAgBOMTool(allTools, component)
	}
	for _, list := range [][]map[string]any{graph, partial} {
		for _, component := range list {
			name, _ := component["name"].(string)
			fields, _ := component[ghAWAgBOMExtension].(map[string]any)
			if component["type"] == "mcp_server" {
				if ids := allTools[name]; len(ids) > 0 {
					slices.Sort(ids)
					fields["tools"] = ids
				}
				if native, ok := component["mcp_server_fields"].(map[string]any); ok && len(nativeTools[name]) > 0 {
					slices.Sort(nativeTools[name])
					native["tools"] = nativeTools[name]
				}
			}
			if native, ok := component["agent_capability_fields"].(map[string]any); ok {
				owner, _ := fields["owner"].(string)
				if id := nativeServers[owner]; id != "" {
					native["mcp_servers"] = []string{id}
				}
				if ids := nativeTools[owner]; len(ids) > 0 {
					slices.Sort(ids)
					native["tools"] = ids
				}
			}
		}
	}
}

func addAuditAgBOMTool(tools map[string][]string, component map[string]any) {
	fields, _ := component[ghAWAgBOMExtension].(map[string]any)
	if fields["available"] != true && fields["declared"] != true {
		return
	}
	owner, _ := fields["owner"].(string)
	id, _ := component["id"].(string)
	if component["type"] == "tool" && owner != "" && id != "" {
		tools[owner] = append(tools[owner], id)
	}
}

var auditWorkflowPath = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/\.github/workflows/[A-Za-z0-9_.-]+\.ya?ml$`)

func auditWorkflowID(info map[string]any) string {
	ref, _, _ := strings.Cut(auditBOMString(info, "workflowRef", "workflow_ref", "workflowId", "workflow_id"), "@")
	if auditWorkflowPath.MatchString(ref) {
		return ref
	}
	return ""
}
