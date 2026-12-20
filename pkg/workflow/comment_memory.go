package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

// CommentMemoryConfig holds parsed tools.comment-memory configuration.
type CommentMemoryConfig = memory.CommentConfig

const commentMemoryHandlerKey = "comment_memory"

func buildCommentMemoryHandlerConfig(config *CommentMemoryConfig, globalFooter *bool, globalBodyFooter string) map[string]any {
	if config == nil {
		return nil
	}
	return newHandlerConfigBuilder().
		AddTemplatableInt("max", config.Max).
		AddIfNotEmpty("target", config.Target).
		AddIfNotEmpty("target-repo", config.TargetRepoSlug).
		AddStringSlice("allowed_repos", config.AllowedRepos).
		AddIfNotEmpty("memory_id", config.MemoryID).
		AddIfNotEmpty("body_footer", safeoutputs.AppendBodyFooters(config.BodyFooter, globalBodyFooter)).
		AddTemplatableBool("footer", getEffectiveFooterForTemplatable(config.Footer, globalFooter)).
		AddIfNotEmpty("github-token", resolveHandlerGitHubTokenWithStepID(config.GitHubApp, "comment-memory-app-token", config.GitHubToken)).
		AddTemplatableBool("staged", config.Staged).
		Build()
}
