package workflow

import (
	"iter"

	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

type handlerGrant struct {
	key         string
	app         *GitHubAppConfig
	permissions *Permissions
}

// Catalog order is also the minting order for per-handler Apps.
func handlerGrants(config *SafeOutputsConfig, target safeoutputs.GrantTarget) iter.Seq[handlerGrant] {
	return func(yield func(handlerGrant) bool) {
		for _, handler := range safeOutputHandlers {
			if handler.PermissionBuilder == nil {
				continue
			}
			base := handler.typed.base(config)
			if base == nil {
				continue
			}
			// Copilot task endpoints use their own credential source.
			brokered := config.TokenBroker && handler.Key != "assign-to-agent" && handler.Key != "create-agent-session"
			if !target.Includes(brokered, base.GitHubApp != nil, base.GitHubToken != "") {
				continue
			}
			if grant := handler.PermissionBuilder(config); grant != nil && !yield(handlerGrant{handler.Key, base.GitHubApp, grant}) {
				return
			}
		}
	}
}

func safeOutputTokenReferences(config *SafeOutputsConfig) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !yield(config.GitHubToken) {
			return
		}
		if config.Mentions != nil && !yield(config.Mentions.GitHubToken) {
			return
		}
		if pr := config.CreatePullRequests; pr != nil && pr.Review != nil && !yield(pr.Review.GitHubToken) {
			return
		}
		for _, handler := range safeOutputHandlers {
			if base := handler.typed.base(config); base != nil && !yield(base.GitHubToken) {
				return
			}
		}
	}
}

func nativeAuthorizationStatus(config *SafeOutputsConfig, name string) (builtin bool, staged *TemplatableBool) {
	handler, ok := lookupSafeOutputTool(name)
	if !ok {
		return false, nil
	}
	staged, _ = handlerStaging(config, handler.StructField)
	return safeOutputHandlerBuiltin(config, handler), staged
}
