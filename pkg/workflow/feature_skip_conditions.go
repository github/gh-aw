package workflow

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
)

var skipConditionsLog = logger.New("workflow:skip_conditions")

func (c *Compiler) resolveSkipConditions(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	mainCfg, err := skipconditions.Decode(lookupSkipConditionsOnSection(workflowData, frontmatter))
	if err != nil {
		return err
	}
	// Non-workflow Markdown imports may declare arbitrary non-mapping `on:` metadata
	// (such as `on: true`); ignore non-mapping values on imports while still decoding
	// every imported `on:` mapping through skipconditions.Decode.
	importedCfgs, err := decodeImportedSections(importsResult, "on", func(section any) (skipconditions.Config, error) {
		if _, ok := section.(map[string]any); !ok {
			return skipconditions.Config{}, nil
		}
		return skipconditions.Decode(section)
	})
	if err != nil {
		return err
	}
	resolved := skipconditions.Resolve(mainCfg, importedCfgs, acceptsImportedSkipSearchGates(frontmatter, workflowData))
	workflowData.Slices.SkipConditions = resolved
	logResolvedSkipConditions(resolved)
	return nil
}

// acceptsImportedSkipSearchGates reports whether the main workflow's on:
// section inherits imported skip-if-match and skip-if-no-match gates.
// Absent on: and mapping on: inherit them; scalar, list, and explicit null
// on: (such as `on: push`) ignore imported search gates while still unioning
// skip-roles and skip-bots.
func acceptsImportedSkipSearchGates(frontmatter map[string]any, data *WorkflowData) bool {
	if frontmatter != nil {
		onVal, exists := frontmatter["on"]
		if !exists {
			return true
		}
		_, isMap := onVal.(map[string]any)
		return isMap
	}
	return data != nil && data.ParsedFrontmatter != nil && data.ParsedFrontmatter.On != nil
}

// addDisplayImportedSkipSearchGates populates a caller-owned trigger render map
// with resolved skip-if-match and skip-if-no-match entries absent from onMap,
// so trigger YAML cleanup renders them as comments where they appear today
// without mutating authored frontmatter or feeding any decoder.
func addDisplayImportedSkipSearchGates(onMap map[string]any, data *WorkflowData) {
	if data == nil || onMap == nil {
		return
	}
	s := data.Slices.SkipConditions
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

func lookupSkipConditionsOnSection(data *WorkflowData, frontmatter map[string]any) any {
	if data != nil && data.ParsedFrontmatter != nil {
		if data.ParsedFrontmatter.On == nil {
			return nil
		}
		return data.ParsedFrontmatter.On
	}
	if frontmatter == nil {
		return nil
	}
	return frontmatter["on"]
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
	s := data.Slices.SkipConditions
	// IfCheckFailing is omitted here to preserve existing behavior where it
	// runs only when pre-activation is otherwise created.
	return s.IfMatch != nil || s.IfNoMatch != nil || len(s.Roles) > 0 || len(s.Bots) > 0 || len(s.AuthorAssociations) > 0
}

func hasSkipConditionsSearchGate(data *WorkflowData) bool {
	s := data.Slices.SkipConditions
	return s.IfMatch != nil || s.IfNoMatch != nil
}

func hasSkipAuthorAssociations(data *WorkflowData) bool {
	return len(data.Slices.SkipConditions.AuthorAssociations) > 0
}

func applySkipConditionsPreActivationPermissions(data *WorkflowData, perms *Permissions) *Permissions {
	if !hasSkipConditionsSearchGate(data) {
		return perms
	}
	if perms == nil {
		perms = NewPermissions()
	}
	perms.Set(PermissionIssues, PermissionRead)
	perms.Set(PermissionPullRequests, PermissionRead)
	return perms
}

func applySkipConditionsIfGuard(data *WorkflowData, jobIfCondition string) string {
	if len(data.Slices.SkipConditions.AuthorAssociations) == 0 {
		return jobIfCondition
	}
	return combinePreActivationIfCondition(
		RenderCondition(buildSkipAuthorAssociationsCondition(data.Slices.SkipConditions.AuthorAssociations)),
		jobIfCondition,
	)
}

func appendSkipConditionsActivatedConditions(conditions []ConditionNode, data *WorkflowData) []ConditionNode {
	s := data.Slices.SkipConditions
	conditions = appendPreActivationCondition(conditions, s.IfMatch != nil, constants.CheckSkipIfMatchStepID, constants.SkipCheckOkOutput)
	conditions = appendPreActivationCondition(conditions, s.IfNoMatch != nil, constants.CheckSkipIfNoMatchStepID, constants.SkipNoMatchCheckOkOutput)
	conditions = appendPreActivationCondition(conditions, s.IfCheckFailing != nil, constants.CheckSkipIfCheckFailingStepID, constants.SkipIfCheckFailingOkOutput)
	conditions = appendPreActivationCondition(conditions, len(s.Roles) > 0, constants.CheckSkipRolesStepID, constants.SkipRolesOkOutput)
	return appendPreActivationCondition(conditions, len(s.Bots) > 0, constants.CheckSkipBotsStepID, constants.SkipBotsOkOutput)
}

func (c *Compiler) appendSkipConditionsPreActivationSteps(data *WorkflowData, steps []string, skipIfToken string) []string {
	s := data.Slices.SkipConditions
	if s.IfMatch != nil {
		compilerActivationJobsLog.Printf("Adding skip-if-match check step: query=%s, max=%d", s.IfMatch.Query, s.IfMatch.Max)
		steps = c.appendSkipIfMatchStep(data, s.IfMatch, steps, skipIfToken)
	}
	if s.IfNoMatch != nil {
		compilerActivationJobsLog.Printf("Adding skip-if-no-match check step: query=%s, min=%d", s.IfNoMatch.Query, s.IfNoMatch.Min)
		steps = c.appendSkipIfNoMatchStep(data, s.IfNoMatch, steps, skipIfToken)
	}
	if s.IfCheckFailing != nil {
		steps = c.appendSkipIfCheckFailingStep(data, s.IfCheckFailing, steps)
	}
	if len(s.Roles) > 0 {
		steps = c.appendSkipRolesStep(data, s.Roles, steps)
	}
	if len(s.Bots) > 0 {
		steps = c.appendSkipBotsStep(data, s.Bots, steps)
	}
	return steps
}

func (c *Compiler) appendSkipIfMatchStep(data *WorkflowData, cfg *skipconditions.MatchConfig, steps []string, skipIfToken string) []string {
	steps = append(steps, "      - name: Check skip-if-match query\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckSkipIfMatchStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_QUERY: %q\n", cfg.Query))
	steps = append(steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", data.Name))
	steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_MAX_MATCHES: \"%d\"\n", cfg.Max))
	if cfg.Scope != "" {
		steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_SCOPE: %q\n", cfg.Scope))
	}
	steps = append(steps, "        with:\n")
	if skipIfToken != "" {
		steps = append(steps, fmt.Sprintf("          github-token: %s\n", skipIfToken))
	}
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_skip_if_match.cjs"))
}

func (c *Compiler) appendSkipIfNoMatchStep(data *WorkflowData, cfg *skipconditions.NoMatchConfig, steps []string, skipIfToken string) []string {
	steps = append(steps, "      - name: Check skip-if-no-match query\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckSkipIfNoMatchStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_QUERY: %q\n", cfg.Query))
	steps = append(steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", data.Name))
	steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_MIN_MATCHES: \"%d\"\n", cfg.Min))
	if cfg.Scope != "" {
		steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_SCOPE: %q\n", cfg.Scope))
	}
	steps = append(steps, "        with:\n")
	if skipIfToken != "" {
		steps = append(steps, fmt.Sprintf("          github-token: %s\n", skipIfToken))
	}
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_skip_if_no_match.cjs"))
}

func (c *Compiler) appendSkipIfCheckFailingStep(data *WorkflowData, cfg *skipconditions.CheckFailingConfig, steps []string) []string {
	compilerActivationJobsLog.Printf("Adding skip-if-check-failing check step: include=%v, exclude=%v", cfg.Include, cfg.Exclude)
	steps = append(steps, "      - name: Check skip-if-check-failing\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckSkipIfCheckFailingStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	if len(cfg.Include) > 0 || len(cfg.Exclude) > 0 || cfg.Branch != "" || cfg.AllowPending {
		steps = append(steps, "        env:\n")
		if len(cfg.Include) > 0 {
			includeJSON, _ := json.Marshal(cfg.Include) //nolint:jsonmarshalignoredeerror // marshaling a string slice cannot fail
			steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_CHECK_INCLUDE: %q\n", string(includeJSON)))
		}
		if len(cfg.Exclude) > 0 {
			excludeJSON, _ := json.Marshal(cfg.Exclude) //nolint:jsonmarshalignoredeerror // marshaling a string slice cannot fail
			steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_CHECK_EXCLUDE: %q\n", string(excludeJSON)))
		}
		if cfg.Branch != "" {
			steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_BRANCH: %q\n", cfg.Branch))
		}
		if cfg.AllowPending {
			steps = append(steps, "          GH_AW_SKIP_CHECK_ALLOW_PENDING: \"true\"\n")
		}
	}
	steps = append(steps, "        with:\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_skip_if_check_failing.cjs"))
}

func (c *Compiler) appendSkipRolesStep(data *WorkflowData, roles []string, steps []string) []string {
	steps = append(steps, "      - name: Check skip-roles\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckSkipRolesStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_ROLES: %q\n", strings.Join(roles, ",")))
	steps = append(steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", data.Name))
	steps = append(steps, "        with:\n")
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_skip_roles.cjs"))
}

func (c *Compiler) appendSkipBotsStep(data *WorkflowData, bots []string, steps []string) []string {
	steps = append(steps, "      - name: Check skip-bots\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckSkipBotsStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_SKIP_BOTS: %q\n", strings.Join(bots, ",")))
	steps = append(steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", data.Name))
	if data.Slices.TriggerAccess.AllowBotAuthoredTriggerComment {
		steps = append(steps, "          GH_AW_ALLOW_BOT_AUTHORED_TRIGGER_COMMENT: \"true\"\n")
	}
	steps = append(steps, "        with:\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_skip_bots.cjs"))
}
