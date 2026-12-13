package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/botalias"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
)

var triggerAccessLog = logger.New("workflow:trigger_access")

func (c *Compiler) resolveTriggerAccess(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var onSection, userRateLimit any
	if frontmatter != nil {
		onSection = frontmatter["on"]
		userRateLimit = frontmatter["user-rate-limit"]
	}
	mainCfg, err := triggeraccess.Decode(onSection, userRateLimit)
	if err != nil {
		return err
	}
	// Non-workflow Markdown imports may declare arbitrary non-mapping `on:` metadata
	// (such as `on: true`); ignore non-mapping values on imports while still decoding
	// every imported `on.bots` through triggeraccess.DecodeBots.
	importedBots, err := decodeImportedSections(importsResult, "on", func(section any) ([]string, error) {
		onMap, ok := section.(map[string]any)
		if !ok {
			return nil, nil
		}
		return triggeraccess.DecodeBots(onMap)
	})
	if err != nil {
		return err
	}
	resolved := triggeraccess.Resolve(mainCfg, importedBots)
	workflowData.Slices.TriggerAccess = resolved
	logResolvedTriggerAccess(resolved)
	return nil
}

func logResolvedTriggerAccess(cfg triggeraccess.Config) {
	triggerAccessLog.Printf("Resolved roles: %v", cfg.Roles)
	if len(cfg.Bots) > 0 {
		triggerAccessLog.Printf("Resolved bots: %v", cfg.Bots)
	}
	if cfg.RateLimit != nil {
		triggerAccessLog.Printf("Resolved user-rate-limit: max=%d, window=%d, events=%v, ignored-roles=%v",
			cfg.RateLimit.Max, cfg.RateLimit.Window, cfg.RateLimit.Events, cfg.RateLimit.IgnoredRoles)
	}
}

// generateMembershipCheck generates steps for the check_membership job that only sets outputs.
func (c *Compiler) generateMembershipCheck(data *WorkflowData, steps []string) []string {
	access := data.Slices.TriggerAccess
	hasCommand := data.Slices.Commands.Slash.Enabled()
	if hasCommand {
		steps = append(steps, "      - name: Check team membership for command workflow\n")
	} else {
		steps = append(steps, "      - name: Check team membership for workflow\n")
	}
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckMembershipStepID))
	// For command workflows the command position check runs first (before this step).
	// Only run the membership check when the command was actually triggered to avoid
	// a confusing "access denied" warning on every non-slash-command activation.
	if hasCommand {
		steps = append(steps, fmt.Sprintf("        if: steps.%s.outputs.%s == 'true'\n", constants.CheckCommandPositionStepID, constants.CommandPositionOkOutput))
	}
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))

	// Add environment variables for permission check
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_REQUIRED_ROLES: %q\n", strings.Join(access.Roles, ",")))
	if len(access.Bots) > 0 {
		steps = append(steps, fmt.Sprintf("          GH_AW_ALLOWED_BOTS: %q\n", strings.Join(access.Bots, ",")))
		if botalias.HasCopilot(access.Bots) {
			steps = append(steps, fmt.Sprintf("          GH_AW_COPILOT_BOT_NAMES: %q\n", strings.Join(constants.CopilotBotNames, ",")))
		}
	}
	if access.AllowBotAuthoredTriggerComment {
		steps = append(steps, "          GH_AW_ALLOW_BOT_AUTHORED_TRIGGER_COMMENT: \"true\"\n")
	}

	steps = append(steps, "        with:\n")
	// Explicitly use the GitHub Actions token (GITHUB_TOKEN) for role membership checks
	// This ensures we only use the action token and not any other custom secrets
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	steps = append(steps, generateGitHubScriptWithRequire("check_membership.cjs"))

	return steps
}

// generateRateLimitCheck generates steps for rate limiting check.
func (c *Compiler) generateRateLimitCheck(data *WorkflowData, steps []string) []string {
	rateLimit := data.Slices.TriggerAccess.RateLimit
	steps = append(steps, "      - name: Check user rate limit\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckRateLimitStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))

	// Add environment variables for rate limit check
	steps = append(steps, "        env:\n")
	steps = append(steps, fmt.Sprintf("          GH_AW_RATE_LIMIT_MAX: \"%d\"\n", rateLimit.EffectiveMax()))
	steps = append(steps, fmt.Sprintf("          GH_AW_RATE_LIMIT_WINDOW: \"%d\"\n", rateLimit.EffectiveWindow()))

	// Set events to check (if specified)
	if len(rateLimit.Events) > 0 {
		events := slices.Clone(rateLimit.Events)
		slices.Sort(events)
		steps = append(steps, fmt.Sprintf("          GH_AW_RATE_LIMIT_EVENTS: %q\n", strings.Join(events, ",")))
	}

	// Set ignored roles (if specified)
	if len(rateLimit.IgnoredRoles) > 0 {
		ignoredRoles := slices.Clone(rateLimit.IgnoredRoles)
		slices.Sort(ignoredRoles)
		steps = append(steps, fmt.Sprintf("          GH_AW_RATE_LIMIT_IGNORED_ROLES: %q\n", strings.Join(ignoredRoles, ",")))
	}

	steps = append(steps, "        with:\n")
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	steps = append(steps, generateGitHubScriptWithRequire("check_rate_limit.cjs"))

	return steps
}
