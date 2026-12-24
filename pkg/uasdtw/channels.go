package uasdtw

import (
	"strings"

	"github.com/github/gh-aw/pkg/dtw"
	"github.com/github/gh-aw/pkg/uas"
	"github.com/github/gh-aw/pkg/workflow/gradershell"
	"mvdan.cc/sh/v3/syntax"
)

type channelDefinition struct {
	version     int
	selectSteps func(uas.Event, scope) []step
	cost        dtw.CostFunc[step]
	direct      bool
}

var registry = map[string]channelDefinition{
	"behavior":  {1, behavior, categorical, false},
	"model":     {1, model, categorical, false},
	"network":   {1, network, categorical, false},
	"security":  {1, security, categorical, false},
	"resources": {1, resources, resourceCost, false},
	"execution": {1, execution, categorical, false},
	"outcome":   {1, outcome, categorical, true},
}

func categorical(a, b step) float64 {
	if a.identity == b.identity {
		return 0
	}
	return 1
}

func observation(label string, fields ...any) []step {
	return []step{{label: label, identity: tuple(label, fields)}}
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
	switch name {
	case "bash", "shell", "shell_command", "exec_command", "run_shell_command", "terminal", "execute_command":
		command := text(d["command"])
		if command == "" {
			command = field(input, "command", "cmd")
		}
		if command == "" {
			command = text(d["input"])
		}
		op, resource, access = shellOperation(command)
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
	return observation(op, identity, server, resource, access, shape)
}

// Only classify a single simple command; do not evaluate expansions, aliases,
// pipelines, compound commands or interpreter strings.
func shellOperation(command string) (string, string, string) {
	unknown := "unknown"
	if command == "" || len(command) > 8192 {
		return unknown, unknown, unknown
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) != 1 {
		return unknown, unknown, unknown
	}
	stmt := file.Stmts[0]
	call, ok := stmt.Cmd.(*syntax.CallExpr)
	if !ok || len(stmt.Redirs) > 0 || stmt.Background {
		return unknown, unknown, unknown
	}
	var words [3]string
	for i, arg := range call.Args[:min(3, len(call.Args))] {
		words[i], _ = gradershell.LiteralWord(arg)
	}
	switch {
	case words[0] == "git" && words[1] == "diff":
		return "vcs.diff", "repository", "read"
	case words[0] == "git" && words[1] == "status":
		return "vcs.status", "repository", "read"
	case words[0] == "rg" || words[0] == "grep":
		return "code.search", "code", "read"
	case (words[0] == "go" || words[0] == "npm") && words[1] == "test":
		return "test.execute", "code", "execute"
	case words == [3]string{"gh", "pr", "create"}:
		return "pull_request.create", "pull_request", "write"
	default:
		return unknown, unknown, unknown
	}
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
		for _, denial := range denials {
			result = append(result, step{label: "permission.denied", identity: tuple("permission.denied", denial)})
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
		return observation(e.Type, s.phase, e.Data["status"], e.Data["outcome"], e.Data["result"], e.Data["exitCode"], e.Data["errorCode"], e.Data["categories"], e.Data["errorCodes"], e.Data["attempts"])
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
