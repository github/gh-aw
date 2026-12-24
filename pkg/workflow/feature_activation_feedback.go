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

func (c *compilation) addActivationStatusCommentStep(ctx *activationJobBuildContext) error {
	if !ctx.hasStatusComment {
		return nil
	}
	sc := ctx.data.Triggers.ActivationFeedback.StatusComment
	statusCommentCondition := BuildStatusCommentCondition(
		sc.IncludesIssues(),
		sc.IncludesPullRequests(),
		sc.IncludesDiscussions(),
		ctx.data.Triggers.Commands.Slash.Centralized,
	)
	ctx.steps = append(ctx.steps, "      - name: Add comment with workflow run link\n")
	ctx.steps = append(ctx.steps, "        id: add-comment\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        if: %s\n", RenderCondition(dailyAICQuotaStepCondition(ctx.data, statusCommentCondition))))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        env:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", ctx.data.DisplayName))
	if ctx.data.Emoji != "" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_WORKFLOW_EMOJI: %q\n", ctx.data.Emoji))
	}
	if ctx.data.TrackerID != "" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_TRACKER_ID: %q\n", ctx.data.TrackerID))
	}
	if ctx.data.Triggers.ActivationFeedback.LockForAgent {
		ctx.steps = append(ctx.steps, "          GH_AW_LOCK_FOR_AGENT: \"true\"\n")
	}
	addActivationSafeOutputMessagesEnv(ctx)
	ctx.steps = append(ctx.steps, "        with:\n")
	commentToken := c.resolveActivationToken(ctx.data)
	if commentToken != "${{ secrets.GITHUB_TOKEN }}" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          github-token: %s\n", commentToken))
	}
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("add_workflow_run_comment.cjs"))
	ctx.outputs["comment_id"] = "${{ steps.add-comment.outputs.comment-id }}"
	ctx.outputs["comment_url"] = "${{ steps.add-comment.outputs.comment-url }}"
	ctx.outputs["comment_repo"] = "${{ steps.add-comment.outputs.comment-repo }}"
	return nil
}

func (c *compilation) addActivationIssueLockStep(ctx *activationJobBuildContext) {
	if !ctx.data.Triggers.ActivationFeedback.LockForAgent {
		return
	}
	lockCondition := BuildOr(
		BuildEventTypeEquals("issues"),
		BuildEventTypeEquals("issue_comment"),
	)
	ctx.steps = append(ctx.steps, "      - name: Lock issue for agentic workflow\n")
	ctx.steps = append(ctx.steps, "        id: lock-issue\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        if: %s\n", RenderCondition(dailyAICQuotaStepCondition(ctx.data, lockCondition))))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("lock-issue.cjs"))
	ctx.outputs["issue_locked"] = "${{ steps.lock-issue.outputs.locked }}"
	if ctx.data.Triggers.ActivationFeedback.Reaction.Active() {
		compilerActivationJobLog.Print("Adding lock notification to reaction message")
	}
}

func (c *compilation) addActivationReactionStep(ctx *activationJobBuildContext) {
	if !ctx.hasReaction {
		return
	}
	reactionCondition := BuildReactionConditionForTargets(
		ctx.reactionIssues,
		ctx.reactionPullRequests,
		ctx.reactionDiscussions,
		ctx.data.Triggers.Commands.Slash.Centralized,
	)
	reactionType := ctx.data.Triggers.ActivationFeedback.Reaction.Type
	ctx.steps = append(ctx.steps, fmt.Sprintf("      - name: Add %s reaction for immediate feedback\n", reactionType))
	ctx.steps = append(ctx.steps, "        id: react\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        if: %s\n", RenderCondition(dailyAICQuotaStepCondition(ctx.data, reactionCondition))))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")))
	ctx.steps = append(ctx.steps, "        env:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_REACTION: %q\n", reactionType))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          github-token: %s\n", c.resolveActivationToken(ctx.data)))
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("add_reaction.cjs"))
	if reactionCleanupEnabled(ctx.data) {
		ctx.outputs["reaction_id"] = "${{ steps.react.outputs.reaction-id }}"
	}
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
	var steps []string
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
	steps = append(steps,
		"      - name: Remove trigger reaction on completion\n",
		"        id: remove-trigger-reaction\n",
		"        if: always() && needs.activation.outputs.reaction_id != ''\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script")),
		"        env:\n",
		fmt.Sprintf("          GH_AW_REACTION: %q\n", data.Triggers.ActivationFeedback.Reaction.Type),
		"          GH_AW_REMOVE_REACTION_ID: ${{ needs.activation.outputs.reaction_id }}\n",
		"        with:\n",
		fmt.Sprintf("          github-token: %s\n", c.resolveActivationToken(data)),
		"          script: |\n",
	)
	return preparedJobSteps{steps: append(steps, generateGitHubScriptWithRequire("add_reaction.cjs")), stepSlots: []jobsteps.Slot{{Steps: mint}}}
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
