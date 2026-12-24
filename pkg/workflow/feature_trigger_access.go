package workflow

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/actions"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/botalias"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
)

var triggerAccessLog = logger.New("workflow:trigger_access")

func resolveTriggerAccess(
	frontmatter map[string]any,
	importsResult *parser.ImportsResult,
) (triggeraccess.Config, error) {
	mainCfg, err := triggeraccess.Decode(frontmatter["on"], frontmatter["user-rate-limit"])
	if err != nil {
		return triggeraccess.Config{}, err
	}
	importedBots, err := decodeImportedOnMappings(importsResult, triggeraccess.DecodeBots)
	if err != nil {
		return triggeraccess.Config{}, err
	}
	resolved := triggeraccess.Resolve(mainCfg, importedBots)
	logResolvedTriggerAccess(resolved)
	return resolved, nil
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

func membershipCheck(pin string, access triggeraccess.Config, hasCommand bool) actions.ActionStep {
	step := activationScript(pin, "Check team membership for workflow", actions.StepID(constants.CheckMembershipStepID), "check_membership.cjs", "${{ secrets.GITHUB_TOKEN }}")
	// Do not report an access denial for comments without a command.
	if hasCommand {
		step.Name = "Check team membership for command workflow"
		step.If = actions.Context(fmt.Sprintf("steps.%s.outputs.%s == 'true'", constants.CheckCommandPositionStepID, constants.CommandPositionOkOutput))
	}
	step.SetEnv("GH_AW_REQUIRED_ROLES", actions.Literal(strings.Join(access.Roles, ",")))
	if len(access.Bots) > 0 {
		step.SetEnv("GH_AW_ALLOWED_BOTS", actions.Literal(strings.Join(access.Bots, ",")))
		if botalias.HasCopilot(access.Bots) {
			step.SetEnv("GH_AW_COPILOT_BOT_NAMES", actions.Literal(strings.Join(constants.CopilotBotNames, ",")))
		}
	}
	if access.AllowBotAuthoredTriggerComment {
		step.SetEnv("GH_AW_ALLOW_BOT_AUTHORED_TRIGGER_COMMENT", actions.Literal("true"))
	}
	return step
}

func rateLimitCheck(pin string, limit *triggeraccess.RateLimitConfig) actions.ActionStep {
	step := activationScript(pin, "Check user rate limit", actions.StepID(constants.CheckRateLimitStepID), "check_rate_limit.cjs", "${{ secrets.GITHUB_TOKEN }}")
	step.SetEnv("GH_AW_RATE_LIMIT_MAX", actions.Literal(strconv.Itoa(limit.EffectiveMax())))
	step.SetEnv("GH_AW_RATE_LIMIT_WINDOW", actions.Literal(strconv.Itoa(limit.EffectiveWindow())))
	if len(limit.Events) > 0 {
		step.SetEnv("GH_AW_RATE_LIMIT_EVENTS", actions.Literal(strings.Join(slices.Sorted(slices.Values(limit.Events)), ",")))
	}
	if len(limit.IgnoredRoles) > 0 {
		step.SetEnv("GH_AW_RATE_LIMIT_IGNORED_ROLES", actions.Literal(strings.Join(slices.Sorted(slices.Values(limit.IgnoredRoles)), ",")))
	}
	return step
}
