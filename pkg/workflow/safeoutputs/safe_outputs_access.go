package safeoutputs

import (
	"iter"

	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
)

type HandlerGrant struct {
	Key         string
	App         *model.GitHubAppConfig
	Permissions *permission.Permissions
}

// Catalog order is also the minting order for per-handler Apps.
func HandlerGrants(config *model.SafeOutputsConfig, target GrantTarget) iter.Seq[HandlerGrant] {
	return func(yield func(HandlerGrant) bool) {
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
			if grant := handler.PermissionBuilder(config); grant != nil && !yield(HandlerGrant{handler.Key, base.GitHubApp, grant}) {
				return
			}
		}
	}
}

func SafeOutputTokenReferences(config *model.SafeOutputsConfig) iter.Seq[string] {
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

func NativeAuthorizationStatus(config *model.SafeOutputsConfig, name string) (builtin bool, staged *model.TemplatableBool) {
	handler, ok := lookupSafeOutputTool(name)
	if !ok {
		return false, nil
	}
	staged, _ = handlerStaging(config, handler.StructField)
	return safeOutputHandlerBuiltin(config, handler), staged
}
