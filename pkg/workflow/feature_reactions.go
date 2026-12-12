package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/feature/reactions"
)

// ReactionType is a supported GitHub reaction.
//
// Deprecated: use reactions.Type instead.
type ReactionType = reactions.Type

// Deprecated: use the corresponding Type constants in package reactions.
const (
	ReactionTypePlusOne  = reactions.TypePlusOne
	ReactionTypeMinusOne = reactions.TypeMinusOne
	ReactionTypeLaugh    = reactions.TypeLaugh
	ReactionTypeConfused = reactions.TypeConfused
	ReactionTypeHeart    = reactions.TypeHeart
	ReactionTypeHooray   = reactions.TypeHooray
	ReactionTypeRocket   = reactions.TypeRocket
	ReactionTypeEyes     = reactions.TypeEyes
	ReactionTypeNone     = reactions.TypeNone
)

func (c *Compiler) resolveReactions(
	workflowData *WorkflowData,
	hasCommandTrigger bool,
) error {
	var cfg reactions.Config
	if workflowData.ParsedFrontmatter != nil && workflowData.ParsedFrontmatter.On != nil {
		if raw, exists := workflowData.ParsedFrontmatter.On["reaction"]; exists {
			var err error
			cfg, err = reactions.Decode(raw)
			if err != nil {
				return err
			}
		}
	}
	workflowData.Slices.Reactions = reactions.Resolve(cfg, hasCommandTrigger)
	return nil
}

func (c *Compiler) addActivationReactionStep(ctx *activationJobBuildContext) {
	if !ctx.hasReaction {
		return
	}
	reactionCondition := BuildReactionConditionForTargets(
		ctx.reactionIssues,
		ctx.reactionPullRequests,
		ctx.reactionDiscussions,
		ctx.data.CommandCentralized,
	)
	reactionType := ctx.data.Slices.Reactions.Type
	ctx.steps = append(ctx.steps, fmt.Sprintf("      - name: Add %s reaction for immediate feedback\n", reactionType))
	ctx.steps = append(ctx.steps, "        id: react\n")
	ctx.steps = append(ctx.steps, fmt.Sprintf("        if: %s\n", RenderCondition(dailyAICQuotaStepCondition(ctx.data, reactionCondition))))
	ctx.steps = append(ctx.steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", ctx.data)))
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
	return data != nil && data.Slices.Reactions.CleanupEnabled() && !data.DryRun
}

func addReactionCleanupPermissions(data *WorkflowData, permissions *Permissions) {
	ctx := newActivationBuildContext(data, false, "", "")
	ctx.hasStatusComment = false
	addActivationAppInteractionPermissions(permissions, ctx)
}

func addReactionCleanupJobPermissions(data *WorkflowData, permissions *Permissions) {
	if reactionCleanupEnabled(data) && data.Slices.ActivationCredentials.MayUseGitHubToken() {
		addReactionCleanupPermissions(data, permissions)
	}
}

func withReactionCleanupCondition(data *WorkflowData, condition ConditionNode) ConditionNode {
	if !reactionCleanupEnabled(data) {
		return condition
	}
	hasReaction := BuildNotEquals(BuildPropertyAccess("needs.activation.outputs.reaction_id"), BuildStringLiteral(""))
	return BuildOr(condition, BuildAnd(BuildFunctionCall("always"), hasReaction))
}

func (c *Compiler) buildReactionCleanupSteps(data *WorkflowData) []string {
	if !reactionCleanupEnabled(data) {
		return nil
	}
	var steps []string
	if app := data.Slices.ActivationCredentials.GitHubApp; app != nil {
		permissions := NewPermissions()
		addReactionCleanupPermissions(data, permissions)
		steps = append(steps, c.buildGitHubAppTokenMintStepForJob(
			"conclusion", app, permissions, "",
			"",
			"Generate GitHub App token for reaction cleanup", "activation-app-token",
			"always() && needs.activation.outputs.reaction_id != ''",
		)...)
	}
	steps = append(steps,
		"      - name: Remove trigger reaction on completion\n",
		"        id: remove-trigger-reaction\n",
		"        if: always() && needs.activation.outputs.reaction_id != ''\n",
		fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)),
		"        env:\n",
		fmt.Sprintf("          GH_AW_REACTION: %q\n", data.Slices.Reactions.Type),
		"          GH_AW_REMOVE_REACTION_ID: ${{ needs.activation.outputs.reaction_id }}\n",
		"        with:\n",
		fmt.Sprintf("          github-token: %s\n", c.resolveActivationToken(data)),
		"          script: |\n",
	)
	return append(steps, generateGitHubScriptWithRequire("add_reaction.cjs"))
}

func resolveCentralizedEventReaction(wd *WorkflowData, eventName string) string {
	if wd == nil || !wd.Slices.Reactions.Active() {
		return ""
	}
	r := wd.Slices.Reactions

	switch eventName {
	case "issues", "issue_comment":
		if r.IncludesIssues() {
			return string(r.Type)
		}
	case "pull_request", "pull_request_comment", "pull_request_review_comment":
		if r.IncludesPullRequests() {
			return string(r.Type)
		}
	case "discussion", "discussion_comment":
		if r.IncludesDiscussions() {
			return string(r.Type)
		}
	}

	return ""
}
