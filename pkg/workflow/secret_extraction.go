package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
)

var secretLog = logger.New("workflow:secret_extraction")

type SecretExpression struct {
	VarName  string
	FullExpr string
}

func ExtractSecretName(value string) string {
	var name string
	conditions.VisitValueExpressions(value, func(_ string, expression *actionslanguageservice.Expression) {
		if path, ok := conditions.LeadingValueReference(expression); ok && len(path) == 2 && path[0] == "secrets" && conditions.SecretIdentifier(path[1]) && name == "" {
			name = path[1]
		}
	})
	return name
}

func ExtractSecretsFromValue(value string) map[string]string {
	return conditions.ExtractSecretsFromValue(value)
}

func ExtractDynamicSecretReferencesFromValue(value string) []string {
	spans, err := actionslanguageservice.ExtractExpressions(value)
	if err != nil {
		secretLog.Printf("Cannot scan complete expression value: %v", err)
	}
	references := make(map[string]struct{})
	for _, span := range spans {
		expression, err := actionslanguageservice.ParseSyntax(span.Content)
		if err != nil || expression == nil {
			continue
		}
		actionslanguageservice.Walk(expression, func(node *actionslanguageservice.Expression) bool {
			if node.Kind != "index" || node.Child(1).Kind == "literal" || node.Child(1).Kind == "star" {
				return true
			}
			path, ok := actionslanguageservice.Reference(node.Child(0))
			if !ok || len(path) != 1 || !strings.EqualFold(path[0], "secrets") {
				return true
			}
			references["${{ "+span.Content[node.Start:node.End]+" }}"] = struct{}{}
			return true
		})
	}
	return sliceutil.SortedKeys(references)
}

func ExtractSecretsFromMap(values map[string]string) map[string]string {
	result := make(map[string]string)
	for _, value := range values {
		maps.Copy(result, ExtractSecretsFromValue(value))
	}
	return result
}

// Job objects, output collections and individual outputs can carry upstream
// values that must be excluded from the agent container, just like secrets.
func ContainsJobOutputExpr(value string) bool {
	found := false
	conditions.VisitValueExpressions(value, func(_ string, expression *actionslanguageservice.Expression) {
		for _, path := range actionslanguageservice.References(expression) {
			if conditions.ReferenceHasPrefix(path, []string{"needs"}) &&
				(len(path) < 3 || !strings.EqualFold(path[2], "result")) {
				found = true
				break
			}
		}
	})
	return found
}

func ExtractEnvExpressionsFromValue(value string) map[string]string {
	return conditions.ExtractEnvExpressionsFromValue(value)
}

func ExtractEnvExpressionsFromMap(values map[string]string) map[string]string {
	result := make(map[string]string)
	for _, value := range values {
		for name, expression := range ExtractEnvExpressionsFromValue(value) {
			existing, exists := result[name]
			if !exists || (!strings.Contains(existing, "||") && strings.Contains(expression, "||")) {
				result[name] = expression
			}
		}
	}
	return result
}

func ReplaceSecretsWithShellEnvVars(value string, secrets map[string]string) string {
	return conditions.ReplaceSecretsWithPrefix(value, secrets, "${")
}

var gitHubContextExprPattern = conditions.ContextAccessPattern("github", 1, 10, true)
var workflowInputExpressionPattern = conditions.ContextAccessPattern("inputs", 1, 1, true)

var gitHubContextEnvVarMap = map[string]string{
	"workflow": "GITHUB_WORKFLOW", "run_id": "GITHUB_RUN_ID",
	"run_number": "GITHUB_RUN_NUMBER", "run_attempt": "GITHUB_RUN_ATTEMPT",
	"actor": "GITHUB_ACTOR", "repository": "GITHUB_REPOSITORY",
	"event_name": "GITHUB_EVENT_NAME", "sha": "GITHUB_SHA",
	"ref": "GITHUB_REF", "ref_name": "GITHUB_REF_NAME", "ref_type": "GITHUB_REF_TYPE",
	"head_ref": "GITHUB_HEAD_REF", "base_ref": "GITHUB_BASE_REF",
	"server_url": "GITHUB_SERVER_URL", "job": "GITHUB_JOB", "action": "GITHUB_ACTION",
	"workspace": "GITHUB_WORKSPACE", "workflow_ref": "GITHUB_WORKFLOW_REF",
	"workflow_sha": "GITHUB_WORKFLOW_SHA", "repository_owner": "GITHUB_REPOSITORY_OWNER",
	"triggering_actor": "GITHUB_TRIGGERING_ACTOR", "token": "GITHUB_TOKEN",
}

func ExtractGitHubContextExpressionsFromValue(value string) map[string]string {
	result := make(map[string]string)
	for _, match := range gitHubContextExprPattern.FindAllStringSubmatch(value, -1) {
		if name, ok := gitHubContextEnvVarMap[match[1]]; ok {
			result[name] = match[0]
		}
	}
	return result
}

func ExtractWorkflowInputExpressionsFromValue(value string) map[string]string {
	result := make(map[string]string)
	for _, match := range workflowInputExpressionPattern.FindAllStringSubmatch(value, -1) {
		result[formatInputNameAsEnvVar(match[1])] = match[0]
	}
	return result
}

func formatInputNameAsEnvVar(inputName string) string {
	normalized := strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return '_'
	}, inputName)
	return "GH_AW_INPUT_" + strings.ToUpper(normalized)
}

func ReplaceTemplateExpressionsWithEnvVars(value string) string {
	return mcpconfig.ReplaceTemplateExpressionsWithEnvVars(value)
}
