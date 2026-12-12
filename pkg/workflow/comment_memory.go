package workflow

// CommentMemoryConfig holds parsed tools.comment-memory configuration.
type CommentMemoryConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	Target               string   `yaml:"target,omitempty"`        // Target: "triggering" (default), "*" or explicit issue/PR number
	TargetRepoSlug       string   `yaml:"target-repo,omitempty"`   // Target repository in owner/repo format
	AllowedRepos         []string `yaml:"allowed-repos,omitempty"` // Additional allowed repositories
	MemoryID             string   `yaml:"memory-id,omitempty"`     // Default memory identifier when item does not provide memory_id
}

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
		AddIfNotEmpty("body_footer", appendBodyFooters(config.BodyFooter, globalBodyFooter)).
		AddTemplatableBool("footer", getEffectiveFooterForTemplatable(config.Footer, globalFooter)).
		AddIfNotEmpty("github-token", resolveHandlerGitHubTokenWithStepID(config.GitHubApp, "comment-memory-app-token", config.GitHubToken)).
		AddTemplatableBool("staged", templatableBoolPtrToStringPtr(config.Staged)).
		Build()
}
