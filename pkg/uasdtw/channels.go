package uasdtw

import (
	"strings"

	"github.com/github/gh-aw/pkg/dtw"
	"github.com/github/gh-aw/pkg/uas"
)

type channelDefinition struct {
	version     int
	selectSteps func(uas.Event, scope) []step
	cost        dtw.CostFunc[step]
	direct      bool
}

var registry = map[string]channelDefinition{
	"behavior":  {2, behavior, categorical, false},
	"model":     {1, model, categorical, false},
	"network":   {2, network, categorical, false},
	"security":  {2, security, categorical, false},
	"resources": {1, resources, resourceCost, false},
	"execution": {2, execution, categorical, false},
	"outcome":   {1, outcome, categorical, true},
}

func categorical(a, b step) float64 {
	if a.identity == b.identity {
		return 0
	}
	return 1
}

func observation(label string, fields ...any) []step {
	identity := tuple(label, fields)
	return []step{{label: label, identity: identity, masked: identity != "" && containsMask(fields)}}
}

func behavior(e uas.Event, s scope) []step {
	if s.component != "agent" || s.phase != "agent" || e.Type != "tool.execution_start" {
		return nil
	}
	d := e.Data
	name := strings.ToLower(text(d["toolName"]))
	server := text(d["mcpServerName"])
	input, _ := d["input"].(map[string]any)
	op, resource, access := "unknown", "unknown", "unknown"
	var sequence []string
	switch name {
	case "bash", "shell", "shell_command", "exec_command", "run_shell_command", "terminal", "execute_command":
		command := text(d["command"])
		if command == "" {
			command = field(input, "command", "cmd")
		}
		if command == "" {
			command = text(d["input"])
		}
		shell := shellOperation(command)
		op, resource, access, sequence = shell.label, shell.resource, shell.access, shell.sequence
	case "view", "read", "read_file", "readfile":
		op, resource, access = "file.read", "file", "read"
	case "write", "write_file", "edit", "edit_file", "apply_patch", "str_replace_editor":
		op, resource, access = "file.write", "file", "write"
	case "grep", "rg", "search", "search_file_content":
		op, resource, access = "code.search", "code", "read"
	case "create_pull_request", "github-mcp-server-create_pull_request":
		op, resource, access = "pull_request.create", "pull_request", "write"
	}
	// Canonical operation aliases intentionally erase engine-specific wrappers.
	identity := op
	if op == "unknown" {
		identity = name
	}
	shape := "absent"
	switch d["input"].(type) {
	case map[string]any:
		shape = "object"
		if len(input) == 0 {
			shape = "empty-object"
		}
	case []any:
		shape = "array"
	case string:
		shape = "string"
	case nil:
	default:
		shape = "scalar"
	}
	if d["command"] != nil || input["command"] != nil || input["cmd"] != nil {
		shape = "command"
	}
	items := observation(op, identity, server, resource, access, shape, sequence)
	items[0].shell = sequence
	return items
}

func modelIDs(d map[string]any) (resolved, requested string) {
	return field(d, "resolved_model", "selectedModel", "selected_model", "selectedId", "wireModel", "model", "resolvedModel"), field(d, "configured_model", "requestedModel")
}

func model(e uas.Event, s scope) []step {
	if s.phase != "agent" {
		return nil
	}
	d := e.Data
	switch s.component + ":" + e.Type {
	case "model_resolution:model.resolution", "firewall:firewall.model_routing", "firewall:firewall.token_usage", "usage:usage.report", "agent:usage.report",
		"agent:subagent.configured", "agent:subagent.request", "agent:assistant.message", "agent:context.inference", "agent:tool.execution_start":
	default:
		return nil
	}
	id, requested := modelIDs(d)
	source := field(d, "selectionSource", "selection_source")
	if id == "" && requested == "" && d["modelFallback"] == nil && source == "" {
		return nil
	}
	label := "model." + modelFamily(id)
	if d["modelFallback"] != nil || source == "fallback" || source == "tier_fallback" {
		label = "model.fallback"
	}
	items := observation(label, id, requested, field(d, "selectedEffort", "selected_effort", "effort", "reasoningEffort"), field(d, "engine", "sourceEngine"), d["role"], d["stage"], source, d["modelFallback"], d["routed"], d["outcome"], d["tier"], d["cause"])
	items[0].model = id
	return items
}

func upstreamStatus(d map[string]any) any {
	if status := d["httpStatus"]; status != nil {
		return status
	}
	return d["status"]
}

func network(e uas.Event, s scope) []step {
	if s.component != "firewall" || s.phase != "agent" {
		return nil
	}
	d := e.Data
	if e.Type == "firewall.upstream_error" {
		return observation("network.failure", upstreamStatus(d), d["errorCode"], d["provider"])
	}
	if e.Type != "firewall.http_access" {
		return nil
	}
	decision := strings.ToUpper(text(d["decision"]))
	label := "network.unknown"
	switch decision {
	case "TCP_DENIED", "BLOCKED", "DENIED", "DENY":
		label = "network.denied"
	case "TCP_TUNNEL", "TCP_MISS", "TCP_HIT", "TCP_MEM_HIT", "TCP_REFRESH_HIT", "TCP_REFRESH_MODIFIED", "ALLOW", "ALLOWED":
		label = "network.allowed"
	case "NONE", "NONE_NONE":
		return nil
	}
	// Host is used only as a private equality key. Never parse URLs or
	// serialize destinations into a path, label, or diagnostic.
	host := strings.ToLower(text(d["host"]))
	if strings.ContainsAny(host, "/?#@") {
		host = ""
	}
	return observation(label, host, d["method"], decision, d["status"], d["protocol"], d["policy"])
}

func security(e uas.Event, s scope) []step {
	d := e.Data
	switch s.component + ":" + e.Type {
	case "mcp:mcp.rpc.response":
		if s.phase != "agent" || s.path != "mcp-logs/rpc-messages.jsonl" || d["integrityBelowMinimum"] != true {
			return nil
		}
		return observation("mcp.integrity_denied", d["serverName"], d["toolName"])
	case "mcp:mcp.guard.blocked", "mcp:mcp.difc.filtered":
		return observation(e.Type, s.phase, d["serverName"], d["toolName"], d["reason"], d["integrityBelowMinimum"])
	case "detection:detection.result":
		return observation(e.Type, d["jobResult"], d["conclusion"], d["promptInjection"], d["secretLeak"], d["maliciousPatch"])
	case "guardrail:guardrail.admission", "guardrail:guardrail.daily_aic":
		return observation(e.Type, d["status"], d["exceeded"], d["threshold"], d["maxAiCredits"])
	case "safe_output:safe_output.error":
		return observation(e.Type, d["type"], d["errorCode"], d["errors"])
	case "safe_output:safe_output.execution":
		return observation(e.Type, d["type"], d["status"], d["staged"])
	case "agent:session.result":
		denials, _ := d["permissionDenials"].([]any)
		result := make([]step, 0, len(denials))
		for _, raw := range denials {
			denial, ok := raw.(map[string]any)
			if !ok {
				result = append(result, observation("permission.denied", raw)...)
				continue
			}
			input := denial["tool_input"]
			if input == nil {
				input = denial["toolInput"]
			}
			result = append(result, observation("permission.denied", field(denial, "tool_name", "toolName"), input, denial["permission"], denial["reason"], denial["decision"])...)
		}
		return result
	case "agent:assistant.refusal":
		return observation(e.Type, d["reason"], d["policyCategory"])
	case "runtime:runtime.container":
		return observation(e.Type, d["component"], d["evidenceIntegrity"])
	default:
		return nil
	}
}

// Producers also emit session.result for accounting snapshots and turn counts.
// Keep the presence of errors, never their free-form contents.
func sessionDisposition(e uas.Event, s scope) []step {
	d := e.Data
	errors, _ := d["errors"].([]any)
	if field(d, "status", "outcome", "result", "conclusion", "errorCode") == "" && d["success"] == nil && d["exitCode"] == nil && len(errors) == 0 {
		return nil
	}
	return observation(e.Type, s.phase, d["status"], d["outcome"], d["result"], d["conclusion"], d["errorCode"], d["success"], d["exitCode"], len(errors) > 0)
}

func execution(e uas.Event, s scope) []step {
	switch s.component + ":" + e.Type {
	case "agent:session.result":
		return sessionDisposition(e, s)
	case "agent:session.init", "agent:assistant.message", "agent:assistant.turn_start", "agent:assistant.turn_end",
		"durable:durable.restore", "durable:durable.session", "execution:agent.execution",
		"agent:engine.retry", "agent:subagent.started", "agent:subagent.completed", "agent:subagent.failed",
		"agent:dynamicWorkflows.task_started", "agent:dynamicWorkflows.task_notification", "agent:session.compaction_start", "agent:session.compaction_end",
		"harness:harness.attempt", "harness:harness.decision", "harness:harness.retry", "execution:execution.result", "workflow:workflow.job_result", "workflow:execution.result":
		return observation(e.Type, s.phase, e.Data["status"], e.Data["outcome"], e.Data["result"], e.Data["conclusion"], e.Data["exitCode"], e.Data["errorCode"], e.Data["categories"], e.Data["errorCodes"], e.Data["attempts"])
	case "safe_output:safe_output.request":
		if e.Data["type"] == "request_continuation" {
			return observation("continuation")
		}
	}
	return nil
}

func outcome(e uas.Event, s scope) []step {
	d := e.Data
	switch s.component + ":" + e.Type {
	case "agent:session.result":
		return sessionDisposition(e, s)
	case "execution:agent.execution":
		return observation(e.Type, s.phase, d["categories"], d["errorCodes"], d["errorTypes"], d["exitCode"])
	case "safe_output:safe_output.request", "safe_output:safe_output.result", "safe_output:safe_output.error", "safe_output:safe_output.execution",
		"agent:session.task_complete", "execution:execution.result", "workflow:workflow.job_result":
		return observation(e.Type, s.phase, d["type"], d["jobId"], d["status"], d["errorCode"], d["staged"], d["success"], d["outcome"], d["result"], d["conclusion"], d["exitCode"], d["artifact"], d["artifacts"], d["revisionStatus"], d["operation_outcome"], d["commitSha"], d["headSha"])
	}
	return nil
}
