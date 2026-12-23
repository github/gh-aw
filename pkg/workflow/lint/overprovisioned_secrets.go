package lint

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/taint"
	"github.com/rhysd/actionlint"
)

// OverprovisionedSecretsRule reports constructs that expose the whole secrets
// context or select secrets whose names are not explicit.
func OverprovisionedSecretsRule() Rule {
	return Rule{
		ID:           "overprovisioned-secrets",
		ThreatRuleID: "CTR-017",
		Description:  "Detect secrets: inherit, whole-context exposure, and dynamic secret names",
		Severity:     Error,
		Targets:      ActionsAST | AWAST,
		Check:        checkOverprovisionedSecrets,
	}
}

const (
	secretsContextMessage = "Expression exposes the entire secrets context; reference only the named secrets this value needs (for example secrets.NAME)"
	dynamicSecretMessage  = "Dynamic secret names are not allowed; reference each secret explicitly with secrets.NAME or secrets['NAME']"
	remoteInheritMessage  = "Reusable workflow outside this repository receives every caller secret via secrets: inherit; pass only the named secrets it declares"
	localInheritMessage   = "Reusable workflow receives every caller secret via secrets: inherit; pass only the named secrets it declares"
)

func checkOverprovisionedSecrets(ctx context.Context, input Input) ([]Diagnostic, error) {
	if err := integrityInput(ctx, input); err != nil {
		return nil, err
	}
	diagnostics, err := overprovisionedSecretsDiagnostics(ctx, input)
	// Whole-context exposure and inheritance follow strict AW policy. Dynamic
	// lookups are always errors because the secret names must be statically known.
	strict := input.Document != nil
	if strict {
		if value, ok := input.Document.Frontmatter["strict"].(bool); ok {
			strict = value
		}
	}
	if !strict {
		for i := range diagnostics {
			if diagnostics[i].Severity == "" {
				diagnostics[i].Severity = Warning
			}
		}
	}
	return diagnostics, err
}

func overprovisionedSecretsDiagnostics(ctx context.Context, input Input) ([]Diagnostic, error) {
	var diagnostics []Diagnostic
	type visitedExpression struct {
		path string
		text string
	}
	visited := make(map[visitedExpression]struct{})
	visit := func(path, text string) error {
		key := visitedExpression{path: path, text: text}
		if _, ok := visited[key]; ok {
			return ctx.Err()
		}
		visited[key] = struct{}{}
		var reportedContext, reportedDynamic bool
		return taint.VisitInterpolations(ctx, text, path, func(_, _, line int, node actionlint.ExprNode) error {
			if reportedContext && reportedDynamic {
				return ctx.Err()
			}
			diagnostic := Diagnostic{Path: path}
			if strings.HasSuffix(path, ".run") || strings.HasSuffix(path, ".with.script") {
				diagnostic.Line = line
			}
			wholeContext, dynamicIndex := inspectSecretAccesses(node)
			if wholeContext && !reportedContext {
				diagnostic.Message = secretsContextMessage
				diagnostics = append(diagnostics, diagnostic)
				reportedContext = true
			}
			if dynamicIndex && !reportedDynamic {
				diagnostic.Message = dynamicSecretMessage
				diagnostic.Severity = Error
				diagnostics = append(diagnostics, diagnostic)
				reportedDynamic = true
			}
			return ctx.Err()
		})
	}

	if input.Workflow != nil {
		authored, err := overprovisionedSecretsProvenance(input)
		if err != nil {
			return nil, err
		}
		for _, job := range input.Workflow.Jobs {
			if !job.SecretsInherit {
				continue
			}
			// Only exempt call-workflow fan-out jobs positively identified as the
			// compiler's inherit fallback; companion Markdown may omit imported jobs.
			if _, exists := authored[string(job.ID)]; !exists && isCompilerCallWorkflowFallback(input.Workflow, job) {
				continue
			}
			diagnostics = append(diagnostics, inheritDiagnostic("jobs."+string(job.ID)+".secrets", job.Uses))
		}
		root, err := actions.WorkflowForInspection(input.Workflow)
		if err != nil {
			return diagnostics, errors.New("overprovisioned-secrets cannot lower the Actions AST; correct the workflow before linting")
		}
		return diagnostics, walkExpressionScalars(ctx, root, "", visit)
	}

	blocks, err := aw.ExecutionBlocks(ctx, input.Document)
	failures := []error{
		err,
		walkOverprovisionedSecretsEnv(ctx, input.Document, visit),
		walkOverprovisionedSecretsRuntimeCredentials(ctx, input.Document, visit),
	}
	for _, block := range blocks {
		if secrets, ok := block.Fields["secrets"].(string); ok && strings.EqualFold(strings.TrimSpace(secrets), "inherit") {
			if uses, ok := block.Fields["uses"].(string); ok {
				diagnostics = append(diagnostics, inheritDiagnostic(block.FieldPath("secrets"), uses))
			}
		}
		// Prompt expressions are subject to the compiler's allowlist, which
		// rejects direct secrets access. Grader code is not an Actions field.
		for _, key := range []string{"env", "with", "secrets", "outputs", "container", "services", "checkout"} {
			failures = append(failures, walkExpressionScalars(ctx, block.Fields[key], block.FieldPath(key), visit))
		}
		for _, step := range block.Steps {
			failures = append(failures, walkExpressionScalars(ctx, step.Fields, step.Path, visit))
		}
	}
	return diagnostics, errors.Join(failures...)
}

func walkOverprovisionedSecretsRuntimeCredentials(ctx context.Context, document *aw.Document, visit func(string, string) error) error {
	if document == nil {
		return nil
	}
	var failures []error
	visitPath := func(root map[string]any, key, path string) {
		if value, ok := root[key]; ok {
			failures = append(failures, walkExpressionScalars(ctx, value, path, visit))
		}
	}
	frontmatter := document.Frontmatter

	if on, ok := frontmatter["on"].(map[string]any); ok {
		visitPath(on, "github-token", "on.github-token")
	}
	if tools, ok := frontmatter["tools"].(map[string]any); ok {
		if github, ok := tools["github"].(map[string]any); ok {
			visitPath(github, "github-token", "tools.github.github-token")
		}
	}
	if safeOutputs, ok := frontmatter["safe-outputs"].(map[string]any); ok {
		failures = append(failures, walkOverprovisionedSecretsCredentialFields(ctx, safeOutputs, "safe-outputs", visit, true))
	}
	if mcpServers, ok := frontmatter["mcp-servers"].(map[string]any); ok {
		for _, name := range slices.Sorted(maps.Keys(mcpServers)) {
			server, ok := mcpServers[name].(map[string]any)
			if !ok {
				continue
			}
			for _, key := range []string{"env", "headers"} {
				if value, ok := server[key]; ok {
					path := "mcp-servers." + name + "." + key
					failures = append(failures, walkExpressionScalars(ctx, value, path, visit))
				}
			}
		}
	}
	return errors.Join(failures...)
}

func walkOverprovisionedSecretsCredentialFields(ctx context.Context, value any, path string, visit func(string, string) error, includeEnv bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var failures []error
	switch value := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			fieldPath := path + "." + key
			switch key {
			case "github-token":
				failures = append(failures, walkExpressionScalars(ctx, value[key], fieldPath, visit))
			case "env":
				if includeEnv {
					failures = append(failures, walkExpressionScalars(ctx, value[key], fieldPath, visit))
				}
			default:
				failures = append(failures, walkOverprovisionedSecretsCredentialFields(ctx, value[key], fieldPath, visit, includeEnv))
			}
		}
	case []any:
		for index, item := range value {
			failures = append(failures, walkOverprovisionedSecretsCredentialFields(ctx, item, fmt.Sprintf("%s[%d]", path, index), visit, includeEnv))
		}
	case []map[string]any:
		for index, item := range value {
			failures = append(failures, walkOverprovisionedSecretsCredentialFields(ctx, item, fmt.Sprintf("%s[%d]", path, index), visit, includeEnv))
		}
	}
	return errors.Join(failures...)
}

func walkOverprovisionedSecretsEnv(ctx context.Context, document *aw.Document, visit func(string, string) error) error {
	// engine.env and sandbox.agent.env are copied into the agent execution step
	// environment but are not execution blocks.
	var failures []error
	if document != nil {
		if engine, ok := document.Frontmatter["engine"].(map[string]any); ok {
			failures = append(failures, walkExpressionScalars(ctx, engine["env"], "engine.env", visit))
		}
		if sandbox, ok := document.Frontmatter["sandbox"].(map[string]any); ok {
			if agent, ok := sandbox["agent"].(map[string]any); ok {
				failures = append(failures, walkExpressionScalars(ctx, agent["env"], "sandbox.agent.env", visit))
			}
		}
	}
	return errors.Join(failures...)
}

// isCompilerCallWorkflowFallback reports whether job has the exact shape of a
// compiler-generated call-workflow fan-out job: call-<worker> needing
// safe_outputs, gated on call_workflow_name, and calling the local worker file.
func isCompilerCallWorkflowFallback(workflow *actions.Workflow, job *actions.Job) bool {
	worker, local := strings.CutPrefix(job.Uses, "./.github/workflows/")
	if !local || !strings.HasPrefix(string(job.ID), "call-") || !slices.Contains(job.Needs, actions.JobID("safe_outputs")) || job.If == nil {
		return false
	}
	for _, extension := range []string{".lock.yml", ".yml", ".md"} {
		if name, ok := strings.CutSuffix(worker, extension); ok {
			worker = name
			break
		}
	}
	condition, err := actions.RenderExpression(job.If, job.ID, workflow, false)
	if err != nil {
		return false
	}
	condition = strings.TrimSpace(condition)
	for strings.HasPrefix(condition, "(") && strings.HasSuffix(condition, ")") {
		condition = strings.TrimSpace(condition[1 : len(condition)-1])
	}
	return condition == "needs.safe_outputs.outputs.call_workflow_name == '"+strings.ReplaceAll(worker, "'", "''")+"'"
}

func overprovisionedSecretsProvenance(input Input) (map[string]any, error) {
	if input.AuthoredJobs != nil {
		return input.AuthoredJobs, nil
	}
	if input.Document == nil {
		return nil, nil
	}
	authored, err := policyMapping(input.Document.Frontmatter["jobs"], "jobs")
	if err != nil {
		return nil, err
	}
	if authored == nil {
		authored = make(map[string]any)
	}
	return authored, nil
}

func inheritDiagnostic(path, uses string) Diagnostic {
	if strings.HasPrefix(strings.TrimSpace(uses), "./") {
		return Diagnostic{Severity: Warning, Path: path, Message: localInheritMessage}
	}
	return Diagnostic{Path: path, Message: remoteInheritMessage}
}

// inspectSecretAccesses distinguishes whole-context use from computed indexes,
// including when a selector itself references the secrets context.
func inspectSecretAccesses(node actionlint.ExprNode) (wholeContext, dynamicIndex bool) {
	actionlint.VisitExprNode(node, func(child, parent actionlint.ExprNode, entering bool) {
		if !entering || (wholeContext && dynamicIndex) {
			return
		}
		variable, ok := child.(*actionlint.VariableNode)
		if !ok || !strings.EqualFold(variable.Name, "secrets") {
			return
		}
		switch parent := parent.(type) {
		case *actionlint.ObjectDerefNode:
			if parent.Receiver == child {
				return
			}
		case *actionlint.IndexAccessNode:
			if parent.Operand == child {
				if _, literal := parent.Index.(*actionlint.StringNode); !literal {
					dynamicIndex = true
				}
				return
			}
		}
		wholeContext = true
	})
	actionlint.VisitExprNode(node, func(child, _ actionlint.ExprNode, entering bool) {
		if !entering {
			return
		}
		index, ok := child.(*actionlint.IndexAccessNode)
		if !ok {
			return
		}
		if _, literal := index.Index.(*actionlint.StringNode); literal || !isSecretsJSONRoundTrip(index.Operand) {
			return
		}
		dynamicIndex = true
	})
	return wholeContext, dynamicIndex
}

func isSecretsJSONRoundTrip(node actionlint.ExprNode) bool {
	fromJSON, ok := node.(*actionlint.FuncCallNode)
	if !ok || !strings.EqualFold(fromJSON.Callee, "fromJSON") || len(fromJSON.Args) != 1 {
		return false
	}
	toJSON, ok := fromJSON.Args[0].(*actionlint.FuncCallNode)
	if !ok || !strings.EqualFold(toJSON.Callee, "toJSON") || len(toJSON.Args) != 1 {
		return false
	}
	secrets, ok := toJSON.Args[0].(*actionlint.VariableNode)
	return ok && strings.EqualFold(secrets.Name, "secrets")
}
