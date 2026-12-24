package workflow

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/model"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	cond "github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var skipConditionsLog = logger.New("workflow:skip_conditions")

func resolveSkipConditions(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (skipconditions.Config, error) {
	on, present := frontmatter["on"]
	mainCfg, err := skipconditions.Decode(on)
	if err != nil {
		return skipconditions.Config{}, err
	}
	importedCfgs, err := decodeImportedOnMappings(importsResult, func(onMap map[string]any) (skipconditions.Config, error) {
		return skipconditions.Decode(onMap)
	})
	if err != nil {
		return skipconditions.Config{}, err
	}
	_, mapping := on.(map[string]any)
	resolved := skipconditions.Resolve(mainCfg, importedCfgs, !present || mapping)
	logResolvedSkipConditions(resolved)
	return resolved, nil
}

// addDisplayImportedSkipSearchGates populates a caller-owned trigger render map
// with resolved skip-if-match and skip-if-no-match entries absent from onMap,
// so trigger YAML cleanup renders them as comments where they appear today
// without mutating authored frontmatter or feeding any decoder.
func addDisplayImportedSkipSearchGates(onMap map[string]any, s skipconditions.Config) {
	if _, exists := onMap["skip-if-match"]; !exists && s.IfMatch != nil {
		onMap["skip-if-match"] = formatDisplaySkipSearchGate(s.IfMatch.Query, "max", s.IfMatch.Max, s.IfMatch.Scope)
	}
	if _, exists := onMap["skip-if-no-match"]; !exists && s.IfNoMatch != nil {
		onMap["skip-if-no-match"] = formatDisplaySkipSearchGate(s.IfNoMatch.Query, "min", s.IfNoMatch.Min, s.IfNoMatch.Scope)
	}
}

func formatDisplaySkipSearchGate(query, boundField string, bound int, scope string) any {
	if bound == 1 && scope == "" {
		return query
	}
	entry := map[string]any{"query": query}
	if bound != 1 {
		entry[boundField] = bound
	}
	if scope != "" {
		entry["scope"] = scope
	}
	return entry
}

func logResolvedSkipConditions(cfg skipconditions.Config) {
	if cfg.IfMatch != nil {
		skipConditionsLog.Printf("Skip-if-match query configured: %s (max: %d)", cfg.IfMatch.Query, cfg.IfMatch.Max)
	}
	if cfg.IfNoMatch != nil {
		skipConditionsLog.Printf("Skip-if-no-match query configured: %s (min: %d)", cfg.IfNoMatch.Query, cfg.IfNoMatch.Min)
	}
	if cfg.IfCheckFailing != nil {
		skipConditionsLog.Printf(
			"Skip-if-check-failing configured: include=%v, exclude=%v, branch=%q, allow-pending=%v",
			cfg.IfCheckFailing.Include,
			cfg.IfCheckFailing.Exclude,
			cfg.IfCheckFailing.Branch,
			cfg.IfCheckFailing.AllowPending,
		)
	}
	if len(cfg.Roles) > 0 {
		skipConditionsLog.Printf("Resolved skip-roles: %v", cfg.Roles)
	}
	if len(cfg.Bots) > 0 {
		skipConditionsLog.Printf("Resolved skip-bots: %v", cfg.Bots)
	}
}

func skipConditionsRequirePreActivationJob(data *WorkflowData) bool {
	s := data.Triggers.SkipConditions
	// IfCheckFailing is omitted here to preserve existing behavior where it
	// runs only when pre-activation is otherwise created.
	return s.IfMatch != nil || s.IfNoMatch != nil || len(s.Roles) > 0 || len(s.Bots) > 0 || len(s.AuthorAssociations) > 0
}

func hasSkipConditionsSearchGate(s skipconditions.Config) bool {
	return s.IfMatch != nil || s.IfNoMatch != nil
}

func hasSkipAuthorAssociations(data *WorkflowData) bool {
	return len(data.Triggers.SkipConditions.AuthorAssociations) > 0
}

func applySkipConditionsPreActivationPermissions(data *WorkflowData, perms *Permissions) *Permissions {
	if !hasSkipConditionsSearchGate(data.Triggers.SkipConditions) {
		return perms
	}
	if perms == nil {
		perms = permissions.New()
	}
	perms.Set(PermissionIssues, PermissionRead)
	perms.Set(PermissionPullRequests, PermissionRead)
	return perms
}

func applySkipConditionsIfGuard(data *WorkflowData, jobIfCondition string) string {
	if len(data.Triggers.SkipConditions.AuthorAssociations) == 0 {
		return jobIfCondition
	}
	return combinePreActivationIfCondition(
		RenderCondition(buildSkipAuthorAssociationsCondition(data.Triggers.SkipConditions.AuthorAssociations)),
		jobIfCondition,
	)
}

func appendSkipConditionsActivatedConditions(conditions []cond.ConditionNode, data *WorkflowData) []cond.ConditionNode {
	s := data.Triggers.SkipConditions
	conditions = appendPreActivationCondition(conditions, s.IfMatch != nil, constants.CheckSkipIfMatchStepID, constants.SkipCheckOkOutput)
	conditions = appendPreActivationCondition(conditions, s.IfNoMatch != nil, constants.CheckSkipIfNoMatchStepID, constants.SkipNoMatchCheckOkOutput)
	conditions = appendPreActivationCondition(conditions, s.IfCheckFailing != nil, constants.CheckSkipIfCheckFailingStepID, constants.SkipIfCheckFailingOkOutput)
	conditions = appendPreActivationCondition(conditions, len(s.Roles) > 0, constants.CheckSkipRolesStepID, constants.SkipRolesOkOutput)
	return appendPreActivationCondition(conditions, len(s.Bots) > 0, constants.CheckSkipBotsStepID, constants.SkipBotsOkOutput)
}

func skipConditionSteps(pin, name, token string, triggers model.TriggerSummary) []actions.Step {
	s := triggers.SkipConditions
	var steps []actions.Step
	if cfg := s.IfMatch; cfg != nil {
		step := activationScript(pin, "Check skip-if-match query", actions.StepID(constants.CheckSkipIfMatchStepID), "check_skip_if_match.cjs", token)
		step.SetEnv("GH_AW_SKIP_QUERY", actions.Literal(cfg.Query))
		step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(name))
		step.SetEnv("GH_AW_SKIP_MAX_MATCHES", actions.Literal(strconv.Itoa(cfg.Max)))
		if cfg.Scope != "" {
			step.SetEnv("GH_AW_SKIP_SCOPE", actions.Literal(cfg.Scope))
		}
		steps = append(steps, step)
	}
	if cfg := s.IfNoMatch; cfg != nil {
		step := activationScript(pin, "Check skip-if-no-match query", actions.StepID(constants.CheckSkipIfNoMatchStepID), "check_skip_if_no_match.cjs", token)
		step.SetEnv("GH_AW_SKIP_QUERY", actions.Literal(cfg.Query))
		step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(name))
		step.SetEnv("GH_AW_SKIP_MIN_MATCHES", actions.Literal(strconv.Itoa(cfg.Min)))
		if cfg.Scope != "" {
			step.SetEnv("GH_AW_SKIP_SCOPE", actions.Literal(cfg.Scope))
		}
		steps = append(steps, step)
	}
	if cfg := s.IfCheckFailing; cfg != nil {
		step := activationScript(pin, "Check skip-if-check-failing", actions.StepID(constants.CheckSkipIfCheckFailingStepID), "check_skip_if_check_failing.cjs", "")
		if len(cfg.Include) > 0 {
			step.SetEnv("GH_AW_SKIP_CHECK_INCLUDE", stringListEnv(cfg.Include))
		}
		if len(cfg.Exclude) > 0 {
			step.SetEnv("GH_AW_SKIP_CHECK_EXCLUDE", stringListEnv(cfg.Exclude))
		}
		if cfg.Branch != "" {
			step.SetEnv("GH_AW_SKIP_BRANCH", actions.Literal(cfg.Branch))
		}
		if cfg.AllowPending {
			step.SetEnv("GH_AW_SKIP_CHECK_ALLOW_PENDING", actions.Literal("true"))
		}
		steps = append(steps, step)
	}
	if len(s.Roles) > 0 {
		step := activationScript(pin, "Check skip-roles", actions.StepID(constants.CheckSkipRolesStepID), "check_skip_roles.cjs", "${{ secrets.GITHUB_TOKEN }}")
		step.SetEnv("GH_AW_SKIP_ROLES", actions.Literal(strings.Join(s.Roles, ",")))
		step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(name))
		steps = append(steps, step)
	}
	if len(s.Bots) > 0 {
		step := activationScript(pin, "Check skip-bots", actions.StepID(constants.CheckSkipBotsStepID), "check_skip_bots.cjs", "")
		step.SetEnv("GH_AW_SKIP_BOTS", actions.Literal(strings.Join(s.Bots, ",")))
		step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(name))
		if triggers.TriggerAccess.AllowBotAuthoredTriggerComment {
			step.SetEnv("GH_AW_ALLOW_BOT_AUTHORED_TRIGGER_COMMENT", actions.Literal("true"))
		}
		steps = append(steps, step)
	}
	return steps
}

func stringListEnv(values []string) actions.Literal {
	b, _ := json.Marshal(values) //nolint:jsonmarshalignoredeerror // A string slice cannot fail to marshal.
	return actions.Literal(b)
}
