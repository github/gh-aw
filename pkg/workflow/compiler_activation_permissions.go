package workflow

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/github/gh-aw/pkg/workflow/ghaccess"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

// compiler_activation_permissions contains activation permission calculation and app-token minting gates.

func (c *compilation) maybeAddActivationAppTokenMintStep(data *WorkflowData, ctx *activationJobBuildContext) {
	if !activationJobNeedsAppToken(data, ctx) {
		compilerActivationJobLog.Print("Skipping activation app-token mint step (no reaction/status-comment/label/access/guardrail trigger requires it)")
		return
	}
	compilerActivationJobLog.Print("Adding activation app-token mint step")
	appPerms := buildActivationAppTokenPermissions(data, ctx)
	ctx.addGenerated(c.jobRefs().buildActivationAppTokenMintStep(data.Triggers.ActivationCredentials.GitHubApp, appPerms))
	ctx.outputs["activation_app_token_minting_failed"] = "${{ steps.activation-app-token.outcome == 'failure' }}"
}

// activationJobNeedsAppToken gates app-token minting and must stay in sync with
// buildActivationAppTokenPermissions. Any new trigger added here (reaction,
// status-comment, remove-label, repo-access, guardrail) must also add the
// corresponding permission grants there; drift causes either unnecessary minting
// or runtime 403s from missing scopes. TestActivationJobNeedsAppToken locks the
// gate behavior for these triggers.
func activationJobNeedsAppToken(data *WorkflowData, ctx *activationJobBuildContext) bool {
	if data.Triggers.ActivationCredentials.GitHubApp == nil {
		return false
	}
	return ctx.hasReaction ||
		ctx.hasStatusComment ||
		ctx.shouldRemoveLabel ||
		ctx.needsAppTokenForAccess ||
		data.DailyAICredits.GuardrailEnabled()
}

// interactionPermissionsOptions builds the reaction/status-comment options for the
// given "on" section (empty when the trigger is unknown, e.g. workflow_call).
func (ctx *activationJobBuildContext) interactionPermissionsOptions(trigger TriggerSummary, onSection string) activationInteractionPermissionsOptions {
	sc := trigger.ActivationFeedback.StatusComment
	return activationInteractionPermissionsOptions{
		onSection:                         onSection,
		hasReaction:                       ctx.hasReaction,
		reactionIncludesIssues:            ctx.reactionIssues,
		reactionIncludesPullRequests:      ctx.reactionPullRequests,
		reactionIncludesDiscussions:       ctx.reactionDiscussions,
		hasStatusComment:                  ctx.hasStatusComment,
		statusCommentIncludesIssues:       sc.IncludesIssues(),
		statusCommentIncludesPullRequests: sc.IncludesPullRequests(),
		statusCommentIncludesDiscussions:  sc.IncludesDiscussions(),
	}
}

func buildActivationAppTokenPermissions(data *WorkflowData, ctx *activationJobBuildContext) *Permissions {
	appPerms := permissions.New()
	addActivationAppInteractionPermissions(data.Triggers, appPerms, ctx)
	addActivationAppLabelAndGuardrailPermissions(data.DailyAICredits, appPerms, ctx)
	addActivationAppInferredPermissions(appPerms, ctx)
	return appPerms
}

func addActivationAppInteractionPermissions(trigger TriggerSummary, appPerms *Permissions, ctx *activationJobBuildContext) {
	addActivationInteractionPermissions(
		appPerms,
		ctx.interactionPermissionsOptions(trigger, trigger.YAML),
	)
	if trigger.Commands.Slash.Centralized && (ctx.hasReaction || ctx.hasStatusComment) {
		syntheticOn := buildCentralizedCommandOnSection(trigger.Commands.Slash.Events)
		if syntheticOn != "" {
			addActivationInteractionPermissions(
				appPerms,
				ctx.interactionPermissionsOptions(trigger, syntheticOn),
			)
		}
	}
	if hasWorkflowCallTrigger(trigger.YAML) && (ctx.hasReaction || ctx.hasStatusComment) {
		addActivationInteractionPermissions(
			appPerms,
			ctx.interactionPermissionsOptions(trigger, ""),
		)
	}
}

func addActivationAppLabelAndGuardrailPermissions(credits dailyaicredits.Resolved, appPerms *Permissions, ctx *activationJobBuildContext) {
	if ctx.shouldRemoveLabel {
		if slices.Contains(ctx.filteredLabelEvents, "issues") || slices.Contains(ctx.filteredLabelEvents, "pull_request") {
			appPerms.Set(PermissionIssues, PermissionWrite)
		}
		if slices.Contains(ctx.filteredLabelEvents, "discussion") {
			appPerms.Set(PermissionDiscussions, PermissionWrite)
		}
	}
	if ctx.needsAppTokenForAccess {
		appPerms.Set(PermissionContents, PermissionRead)
	}
	if credits.GuardrailEnabled() {
		appPerms.Set(PermissionActions, PermissionRead)
	}
}

func addActivationAppInferredPermissions(appPerms *Permissions, ctx *activationJobBuildContext) {
	for scope, level := range ctx.activationInferredPerms {
		if permissions.IsGitHubAppOnlyScope(scope) {
			appPerms.Set(scope, level)
		}
	}
}

// buildActivationPermissions builds activation job permissions from workflow features and selected interactions.
// Returns an error if any activation job step section contains write gh CLI commands that would require write permissions.
func (c *compilation) buildActivationPermissions(data *WorkflowData, ctx *activationJobBuildContext) (*Permissions, error) {
	permsMap := c.buildActivationBasePermissions(data, ctx)
	addCentralizedCommandActivationPermissions(data, permsMap, ctx)
	addWorkflowCallActivationPermissions(data.Triggers, permsMap, ctx)
	addActivationLabelPermissions(data.Triggers, permsMap, ctx)
	if err := addActivationScriptPermissions(permsMap, ctx); err != nil {
		return nil, err
	}
	compilerActivationJobLog.Printf("Computed activation job permissions across %d scope(s)", len(permsMap))
	return permissions.NewFromMap(permsMap), nil
}

func (c *compilation) buildActivationBasePermissions(data *WorkflowData, ctx *activationJobBuildContext) map[PermissionScope]PermissionLevel {
	permsMap := map[PermissionScope]PermissionLevel{
		PermissionContents: PermissionRead,
	}
	// Preserve existing activation permissions outside broker mode. Broker previews
	// use only the local picker and must not receive broker OIDC credentials.
	if data.Experiments.EffectiveStorage() != experiments.StorageBroker || usesExperimentsBroker(data.Experiments) || c.compileState.features.admission || usesTokenBrokerSafeOutputs(data.SafeOutputs) {
		permsMap[PermissionIdToken] = PermissionWrite
	}
	if workQueueRequiresAssignment(data) {
		permsMap[PermissionContents] = PermissionWrite
	}
	if data.EffectiveTools().WorkQueue.Enabled() || data.Triggers.ActivationChecks.StaleCheckEnabled() || data.DailyAICredits.GuardrailEnabled() {
		permsMap[PermissionActions] = PermissionRead
	}
	if isSteeringIssueEnabled(data.SafeOutputs) {
		permsMap[PermissionIssues] = PermissionWrite
	}
	if activationBlockedVersionIssueEnabled(data, c.settings.release) {
		permsMap[PermissionIssues] = PermissionWrite
	}
	addActivationInteractionPermissionsMap(permsMap, ctx.interactionPermissionsOptions(data.Triggers, data.Triggers.YAML))
	return permsMap
}

// activationBlockedVersionIssueEnabled reports whether the activation-stage
// blocked-version check may create/update a notification issue, and is used
// to conservatively grant issues: write at compile time. It reuses
// conclusionReportFailureAsIssueEnabled, which only detects a literal "false"
// for safe-outputs.report-failure-as-issue. It intentionally does NOT honor
// that setting's category-filter arrays (ReportFailureAsIssueCategories /
// ReportFailureAsIssueExcludedCategories, e.g. report-failure-as-issue:
// ["!blocked_version"]): those categories describe failures detected by the
// downstream conclusion job and are not available this early in the
// workflow. A workflow that only wants to suppress blocked-version
// notifications must set report-failure-as-issue to a literal false, or set
// on.report-blocked-version: false, which is a narrower toggle that only
// affects this notification and does not disable check-for-updates or its
// hard failure.
func activationBlockedVersionIssueEnabled(data *WorkflowData, release bool) bool {
	checks := data.Triggers.ActivationChecks
	return checks.UpdateCheckEnabled() && checks.ReportBlockedVersionEnabled() && release && conclusionReportFailureAsIssueEnabled(data.SafeOutputs)
}

// activationBlockedVersionReportAsIssueValue returns the templatable
// report-failure-as-issue value to embed in the blocked-version check step's
// environment. Unlike activationBlockedVersionIssueEnabled (used to
// conservatively grant issues: write at compile time), this preserves runtime
// expressions (e.g. "${{ inputs.report-failure-as-issue }}") instead of
// collapsing them to a compile-time boolean, so the value is only resolved
// once GitHub Actions evaluates the expression at runtime. Defaults to "true"
// when report-failure-as-issue is unset. When on.report-blocked-version: false
// is set in frontmatter, this always returns a literal "false", overriding any
// report-failure-as-issue value, since that flag is a dedicated off-switch for
// this notification.
func activationBlockedVersionReportAsIssueValue(data *WorkflowData) string {
	if !data.Triggers.ActivationChecks.ReportBlockedVersionEnabled() {
		return "false"
	}
	if data.SafeOutputs == nil || data.SafeOutputs.ReportFailureAsIssue == nil {
		return "true"
	}
	return data.SafeOutputs.ReportFailureAsIssue.String()
}

func addCentralizedCommandActivationPermissions(data *WorkflowData, permsMap map[PermissionScope]PermissionLevel, ctx *activationJobBuildContext) {
	slash := data.Triggers.Commands.Slash
	if slash.Centralized && data.NeedsTextOutput {
		for _, event := range FilterCommentEvents(slash.Events) {
			var scope PermissionScope
			switch event.EventName {
			case "issues", "issue_comment":
				scope = PermissionIssues
			case "pull_request", "pull_request_comment", "pull_request_review", "pull_request_review_comment":
				scope = PermissionPullRequests
			case "discussion", "discussion_comment":
				scope = PermissionDiscussions
			default:
				continue
			}
			if _, exists := permsMap[scope]; !exists {
				permsMap[scope] = PermissionRead
			}
		}
	}
	// For centralized slash_command workflows, the compiled "on" section only contains
	// workflow_dispatch, so addActivationInteractionPermissionsMap above cannot detect the
	// original event types and skips write permissions. Supplement with a synthetic section
	// built from the declared command events so reactions and status-comments work correctly.
	if slash.Centralized && (ctx.hasReaction || ctx.hasStatusComment) {
		syntheticOn := buildCentralizedCommandOnSection(slash.Events)
		if syntheticOn != "" {
			addActivationInteractionPermissionsMap(permsMap, ctx.interactionPermissionsOptions(data.Triggers, syntheticOn))
		}
	}
}

// addWorkflowCallActivationPermissions supplements the activation job's permission map when the
// workflow is triggered via workflow_call (i.e. it is used as a reusable workflow).
//
// At compile time it is impossible to know which GitHub event will fire in the *calling* workflow,
// so the compiler cannot restrict permissions to a specific event type (e.g. "issues" or
// "pull_request"). Instead it falls back to the broad permission set: all permission scopes that
// the configured reactions / status-comments could ever need are granted, respecting the per-type
// opt-out flags (reaction.issues, reaction.pull-requests, etc.).
//
// Because the caller event type is unknown at compile time, this path always uses the broad
// fallback (addBroadActivationInteractionPermissions) instead of event-aware trigger parsing.
func addWorkflowCallActivationPermissions(trigger TriggerSummary, permsMap map[PermissionScope]PermissionLevel, ctx *activationJobBuildContext) {
	if !hasWorkflowCallTrigger(trigger.YAML) {
		return
	}
	if !ctx.hasReaction && !ctx.hasStatusComment {
		return
	}
	compilerActivationJobLog.Print("workflow_call trigger detected; applying broad interaction permissions for reactions/status-comments")
	addBroadActivationInteractionPermissions(permsMap, ctx.interactionPermissionsOptions(trigger, ""))
}

func addActivationLabelPermissions(trigger TriggerSummary, permsMap map[PermissionScope]PermissionLevel, ctx *activationJobBuildContext) {
	if trigger.ActivationFeedback.LockForAgent {
		permsMap[PermissionIssues] = PermissionWrite
	}
	if ctx.shouldRemoveLabel && trigger.ActivationCredentials.GitHubApp == nil {
		if slices.Contains(ctx.filteredLabelEvents, "issues") || slices.Contains(ctx.filteredLabelEvents, "pull_request") {
			permsMap[PermissionIssues] = PermissionWrite
		}
		if slices.Contains(ctx.filteredLabelEvents, "discussion") {
			permsMap[PermissionDiscussions] = PermissionWrite
		}
	}
}

func addActivationScriptPermissions(permsMap map[PermissionScope]PermissionLevel, ctx *activationJobBuildContext) error {
	// Infer permissions required by gh CLI calls in jobs.activation step sections
	// (pre-steps, steps, post-steps). This ensures that user-defined steps that call
	// `gh pr diff`, `gh issue view`, etc. get the permissions they need without requiring
	// manual permission declarations.
	// Scripts and inferred permissions are cached in ctx to avoid redundant computation.
	if len(ctx.activationAllScripts) > 0 {
		// Detect write commands first — these are not permitted in the activation job
		// because it intentionally operates with read-only permissions.
		writeCmds, err := ghaccess.WriteCommands(ctx.activationAllScripts)
		if err != nil {
			return err
		}
		if len(writeCmds) > 0 {
			compilerActivationJobLog.Printf("Rejecting activation job: %d write gh command(s) detected in activation step scripts", len(writeCmds))
			return fmt.Errorf(
				"activation job uses write gh command(s) [%s]; write operations are not permitted in activation job steps because the activation job runs with read-only permissions. Move write operations to the agent job steps or use safe-outputs. See: https://github.github.com/gh-aw/reference/safe-outputs/",
				strings.Join(writeCmds, ", "),
			)
		}
		for scope, level := range ctx.activationInferredPerms {
			if _, exists := permsMap[scope]; !exists {
				permsMap[scope] = level
			}
		}
	}
	return nil
}
