package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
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

func (ctx *activationJobBuildContext) statusCommentStep(pin string) (actions.ActionStep, error) {
	sc := ctx.data.Triggers.ActivationFeedback.StatusComment
	statusCommentCondition := BuildStatusCommentCondition(
		sc.IncludesIssues(),
		sc.IncludesPullRequests(),
		sc.IncludesDiscussions(),
		ctx.data.Triggers.Commands.Slash.Centralized,
	)
	step := activationScript(pin, "Add comment with workflow run link", "add-comment", "add_workflow_run_comment.cjs", ctx.customActivationToken())
	step.If = actions.Context(RenderCondition(dailyAICQuotaStepCondition(ctx.data, statusCommentCondition)))
	step.SetEnv("GH_AW_WORKFLOW_NAME", actions.Literal(ctx.data.DisplayName))
	if ctx.data.Emoji != "" {
		step.SetEnv("GH_AW_WORKFLOW_EMOJI", actions.Literal(ctx.data.Emoji))
	}
	if ctx.data.TrackerID != "" {
		step.SetEnv("GH_AW_TRACKER_ID", actions.Literal(ctx.data.TrackerID))
	}
	if ctx.data.Triggers.ActivationFeedback.LockForAgent {
		step.SetEnv("GH_AW_LOCK_FOR_AGENT", actions.Literal("true"))
	}
	if err := setActivationMessages(&step, ctx.data.SafeOutputs); err != nil {
		return actions.ActionStep{}, err
	}
	ctx.outputs["comment_id"] = "${{ steps.add-comment.outputs.comment-id }}"
	ctx.outputs["comment_url"] = "${{ steps.add-comment.outputs.comment-url }}"
	ctx.outputs["comment_repo"] = "${{ steps.add-comment.outputs.comment-repo }}"
	return step, nil
}

func (ctx *activationJobBuildContext) issueLockStep(pin string) actions.ActionStep {
	lockCondition := BuildOr(
		BuildEventTypeEquals("issues"),
		BuildEventTypeEquals("issue_comment"),
	)
	step := activationScript(pin, "Lock issue for agentic workflow", "lock-issue", "lock-issue.cjs", "")
	step.If = actions.Context(RenderCondition(dailyAICQuotaStepCondition(ctx.data, lockCondition)))
	ctx.outputs["issue_locked"] = "${{ steps.lock-issue.outputs.locked }}"
	return step
}

func (ctx *activationJobBuildContext) reactionStep(pin string) actions.ActionStep {
	reactionCondition := BuildReactionConditionForTargets(
		ctx.reactionIssues,
		ctx.reactionPullRequests,
		ctx.reactionDiscussions,
		ctx.data.Triggers.Commands.Slash.Centralized,
	)
	reactionType := ctx.data.Triggers.ActivationFeedback.Reaction.Type
	step := activationScript(pin, fmt.Sprintf("Add %s reaction for immediate feedback", reactionType), "react", "add_reaction.cjs", resolveActivationToken(ctx.data))
	step.If = actions.Context(RenderCondition(dailyAICQuotaStepCondition(ctx.data, reactionCondition)))
	step.SetEnv("GH_AW_REACTION", actions.Literal(reactionType))
	if reactionCleanupEnabled(ctx.data) {
		ctx.outputs["reaction_id"] = "${{ steps.react.outputs.reaction-id }}"
	}
	return step
}

func reactionCleanupEnabled(data *WorkflowData) bool {
	return data != nil && data.Triggers.ActivationFeedback.Reaction.CleanupEnabled()
}

func addReactionCleanupPermissions(data *WorkflowData, permissions *Permissions) {
	ctx := newActivationBuildContext(data, false, "", "")
	ctx.hasStatusComment = false
	addActivationAppInteractionPermissions(permissions, ctx)
}

func addReactionCleanupJobPermissions(data *WorkflowData, permissions *Permissions) {
	if reactionCleanupEnabled(data) && data.Triggers.ActivationCredentials.MayUseGitHubToken() {
		addReactionCleanupPermissions(data, permissions)
	}
}

func withReactionCleanupCondition(data *WorkflowData, condition conditions.ConditionNode) conditions.ConditionNode {
	if !reactionCleanupEnabled(data) {
		return condition
	}
	hasReaction := BuildNotEquals(BuildPropertyAccess("needs.activation.outputs.reaction_id"), BuildStringLiteral(""))
	return BuildOr(condition, BuildAnd(BuildFunctionCall("always"), hasReaction))
}

func (c *compilation) buildReactionCleanupSteps(appTokens *appTokenOrigins, data *WorkflowData) preparedJobSteps {
	if !reactionCleanupEnabled(data) {
		return preparedJobSteps{}
	}
	var mint []actions.Step

	if app := data.Triggers.ActivationCredentials.GitHubApp; app != nil {
		permissions := tokenperms.New()
		addReactionCleanupPermissions(data, permissions)
		mint = c.jobRefs().buildGitHubAppTokenMintStepForJob(appTokens,
			"conclusion", app, permissions, "",
			"",
			"Generate GitHub App token for reaction cleanup", "activation-app-token",
			"always() && needs.activation.outputs.reaction_id != ''",
		)
	}
	step := activationScript(c.getCachedActionPin("actions/github-script"), "Remove trigger reaction on completion", "remove-trigger-reaction", "add_reaction.cjs", resolveActivationToken(data))
	step.If = actions.Context("always() && needs.activation.outputs.reaction_id != ''")
	step.SetEnv("GH_AW_REACTION", actions.Literal(data.Triggers.ActivationFeedback.Reaction.Type))
	step.SetEnv("GH_AW_REMOVE_REACTION_ID", actions.Context("needs.activation.outputs.reaction_id"))
	return preparedJobSteps{stepSlots: []jobsteps.Slot{{Steps: append(mint, step)}}}
}

func resolveCentralizedEventFeedback(wd *WorkflowData, eventName string) (reaction string, statusComment bool) {
	if wd == nil {
		return "", false
	}
	r := wd.Triggers.ActivationFeedback.Reaction
	sc := wd.Triggers.ActivationFeedback.StatusComment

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
