package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
)

func (c *Compiler) resolveActivationFeedback(
	workflowData *WorkflowData,
	hasCommandTrigger bool,
) error {
	var onMap map[string]any
	if workflowData.ParsedFrontmatter != nil {
		onMap = workflowData.ParsedFrontmatter.On
	}
	cfg, err := activationfeedback.Decode(onMap)
	if err != nil {
		return err
	}
	resolved, err := activationfeedback.Resolve(cfg, hasCommandTrigger)
	if err != nil {
		return err
	}
	workflowData.Slices.ActivationFeedback = resolved
	return nil
}

func (c *Compiler) addActivationStatusCommentStep(ctx *activationJobBuildContext) error {
	if !ctx.hasStatusComment {
		return nil
	}
	sc := ctx.data.Slices.ActivationFeedback.StatusComment
	statusCommentCondition := BuildStatusCommentCondition(
		sc.IncludesIssues(),
		sc.IncludesPullRequests(),
		sc.IncludesDiscussions(),
		ctx.data.CommandCentralized,
	)
	ctx.steps = append(ctx.steps, "      - name: Add comment with workflow run link\n")
	ctx.steps = append(ctx.steps, "        id: add-comment\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        if: %s\n", RenderCondition(dailyAICQuotaStepCondition(ctx.data, statusCommentCondition))))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", ctx.data)))
	ctx.steps = append(ctx.steps, "        env:\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_WORKFLOW_NAME: %q\n", ctx.data.Name))
	if ctx.data.FrontmatterEmoji != "" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_WORKFLOW_EMOJI: %q\n", ctx.data.FrontmatterEmoji))
	}
	if ctx.data.TrackerID != "" {
		ctx.steps = append(ctx.steps, fmt.Sprintf("          GH_AW_TRACKER_ID: %q\n", ctx.data.TrackerID))
	}
	if ctx.data.Slices.ActivationFeedback.LockForAgent {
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

func (c *Compiler) addActivationIssueLockStep(ctx *activationJobBuildContext) {
	if !ctx.data.Slices.ActivationFeedback.LockForAgent {
		return
	}
	lockCondition := BuildOr(
		BuildEventTypeEquals("issues"),
		BuildEventTypeEquals("issue_comment"),
	)
	ctx.steps = append(ctx.steps, "      - name: Lock issue for agentic workflow\n")
	ctx.steps = append(ctx.steps, "        id: lock-issue\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        if: %s\n", RenderCondition(dailyAICQuotaStepCondition(ctx.data, lockCondition))))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", ctx.data)))
	ctx.steps = append(ctx.steps, "        with:\n")
	ctx.steps = append(ctx.steps, "          script: |\n")
	ctx.steps = append(ctx.steps, generateGitHubScriptWithRequire("lock-issue.cjs"))
	ctx.outputs["issue_locked"] = "${{ steps.lock-issue.outputs.locked }}"
	if ctx.data.Slices.Reactions.Active() {
		compilerActivationJobLog.Print("Adding lock notification to reaction message")
	}
}

func resolveCentralizedEventStatusComment(wd *WorkflowData, eventName string) bool {
	if wd == nil || !wd.Slices.ActivationFeedback.StatusComment.Started() {
		return false
	}
	sc := wd.Slices.ActivationFeedback.StatusComment

	switch eventName {
	case "issues", "issue_comment":
		return sc.IncludesIssues()
	case "pull_request", "pull_request_comment", "pull_request_review_comment":
		return sc.IncludesPullRequests()
	case "discussion", "discussion_comment":
		return sc.IncludesDiscussions()
	}

	return false
}
