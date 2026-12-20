package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
)

func ResolveSecurityAdvisoryGitHubToken(config *model.SafeOutputsConfig, key string, handler *model.BaseSafeOutputConfig) string {
	if token := ResolveHandlerGitHubToken(handler.GitHubApp, key, handler.GitHubToken); token != "" {
		return token
	}
	if config.GitHubApp != nil || config.TokenBroker {
		return "${{ steps.safe-outputs-app-token.outputs.token }}"
	}
	return config.GitHubToken
}
