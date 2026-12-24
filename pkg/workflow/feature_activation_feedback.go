package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func resolveActivationFeedback(
	onMap map[string]any,
	hasCommandTrigger bool,
) (activationfeedback.Config, error) {
	cfg, err := activationfeedback.Decode(onMap)
	if err != nil {
		return activationfeedback.Config{}, err
	}
	return activationfeedback.Resolve(cfg, hasCommandTrigger)
}

func (ctx *activationJobBuildContext) statusCommentStep(data *WorkflowData, pin string) (actions.ActionStep, error) {
	sc := data.Triggers.ActivationFeedback.StatusComment
	statusCommentCondition := BuildStatusCommentCondition(
		sc.IncludesIssues(),
		sc.IncludesPullRequests(),
		sc.IncludesDiscussions(),
		data.Triggers.Commands.Slash.Centralized,
	)
	step := activationScript(pin, "Add comment with workflow run link", "add-comment", "add_workflow_run_comment.cjs", ctx.customActivationToken(data.Triggers.ActivationCredentials))
	step.If = actions.Context(RenderCondition(dailyAICQuotaStepCondition(data.DailyAICredits, statusCommentCondition)))
	step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(data.DisplayName))
	if data.Emoji != "" {
		step.SetEnv("GH_AW_WORKFLOW_EMOJI", actions.Literal(data.Emoji))
	}
	if data.TrackerID != "" {
		step.SetEnv("GH_AW_TRACKER_ID", actions.Literal(data.TrackerID))
	}
	if data.Triggers.ActivationFeedback.LockForAgent {
		step.SetEnv("GH_AW_LOCK_FOR_AGENT", actions.Literal("true"))
	}
	if err := setActivationMessages(&step, data.SafeOutputs); err != nil {
		return actions.ActionStep{}, err
	}
	ctx.outputs["comment_id"] = "${{ steps.add-comment.outputs.comment-id }}"
	ctx.outputs["comment_url"] = "${{ steps.add-comment.outputs.comment-url }}"
	ctx.outputs["comment_repo"] = "${{ steps.add-comment.outputs.comment-repo }}"
	return step, nil
}

func (ctx *activationJobBuildContext) issueLockStep(credits dailyaicredits.Resolved, pin string) actions.ActionStep {
	lockCondition := BuildOr(
		BuildEventTypeEquals("issues"),
		BuildEventTypeEquals("issue_comment"),
	)
	step := activationScript(pin, "Lock issue for agentic workflow", "lock-issue", "lock-issue.cjs", "")
	step.If = actions.Context(RenderCondition(dailyAICQuotaStepCondition(credits, lockCondition)))
	ctx.outputs["issue_locked"] = "${{ steps.lock-issue.outputs.locked }}"
	return step
}

func (ctx *activationJobBuildContext) reactionStep(data *WorkflowData, pin string) actions.ActionStep {
	reactionCondition := BuildReactionConditionForTargets(
		ctx.reactionIssues,
		ctx.reactionPullRequests,
		ctx.reactionDiscussions,
		data.Triggers.Commands.Slash.Centralized,
	)
	reactionType := data.Triggers.ActivationFeedback.Reaction.Type
	step := activationScript(pin, fmt.Sprintf("Add %s reaction for immediate feedback", reactionType), "react", "add_reaction.cjs", resolveActivationToken(data.Triggers.ActivationCredentials))
	step.If = actions.Context(RenderCondition(dailyAICQuotaStepCondition(data.DailyAICredits, reactionCondition)))
	step.SetEnv("GH_AW_REACTION", actions.Literal(reactionType))
	if reactionCleanupEnabled(data.Triggers) {
		ctx.outputs["reaction_id"] = "${{ steps.react.outputs.reaction-id }}"
	}
	return step
}

func reactionCleanupEnabled(trigger TriggerSummary) bool {
	return trigger.ActivationFeedback.Reaction.CleanupEnabled()
}

func addReactionCleanupPermissions(data *WorkflowData, permissions *Permissions) {
	ctx := newActivationBuildContext(data, false, "", "")
	ctx.hasStatusComment = false
	addActivationAppInteractionPermissions(data.Triggers, permissions, ctx)
}

func addReactionCleanupJobPermissions(data *WorkflowData, permissions *Permissions) {
	if reactionCleanupEnabled(data.Triggers) && data.Triggers.ActivationCredentials.MayUseGitHubToken() {
		addReactionCleanupPermissions(data, permissions)
	}
}

func withReactionCleanupCondition(trigger TriggerSummary, condition conditions.ConditionNode) conditions.ConditionNode {
	if !reactionCleanupEnabled(trigger) {
		return condition
	}
	hasReaction := BuildNotEquals(BuildPropertyAccess("needs.activation.outputs.reaction_id"), BuildStringLiteral(""))
	return BuildOr(condition, BuildAnd(BuildFunctionCall("always"), hasReaction))
}

func (refs jobActionRefs) buildReactionCleanupSteps(appTokens *appTokenOrigins, data *WorkflowData) []actions.Step {
	if !reactionCleanupEnabled(data.Triggers) {
		return nil
	}
	const condition = "always() && needs.activation.outputs.reaction_id != ''"
	var mint []actions.Step

	if app := data.Triggers.ActivationCredentials.GitHubApp; app != nil {
		permissions := tokenperms.New()
		addReactionCleanupPermissions(data, permissions)
		mint = refs.buildGitHubAppTokenMintStepForJob(appTokens,
			"conclusion", app, permissions, "",
			"",
			"Generate GitHub App token for reaction cleanup", "activation-app-token",
			condition,
		)
	}
	step := activationScript(refs.Pin("actions/github-script"), "Remove trigger reaction on completion", "remove-trigger-reaction", "add_reaction.cjs", resolveActivationToken(data.Triggers.ActivationCredentials))
	step.If = actions.Context(condition)
	step.SetEnv("GH_AW_REACTION", actions.Literal(data.Triggers.ActivationFeedback.Reaction.Type))
	step.SetEnv("GH_AW_REMOVE_REACTION_ID", actions.Context("needs.activation.outputs.reaction_id"))
	return append(mint, step)
}

func resolveCentralizedEventFeedback(feedback activationfeedback.Config, eventName string) (reaction string, statusComment bool) {
	r, sc := feedback.Reaction, feedback.StatusComment
	switch eventName {
	case "issues", "issue_comment":
		if r.Active() && r.IncludesIssues() {
			reaction = string(r.Type)
		}
		statusComment = sc.Started() && sc.IncludesIssues()
	case "pull_request", "pull_request_comment", "pull_request_review_comment":
		if r.Active() && r.IncludesPullRequests() {
			reaction = string(r.Type)
		}
		statusComment = sc.Started() && sc.IncludesPullRequests()
	case "discussion", "discussion_comment":
		if r.Active() && r.IncludesDiscussions() {
			reaction = string(r.Type)
		}
		statusComment = sc.Started() && sc.IncludesDiscussions()
	}

	return reaction, statusComment
}
