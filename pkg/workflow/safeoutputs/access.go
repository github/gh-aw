package safeoutputs

import (
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

const (
	RouteIssue    = "issue"
	RouteDispatch = "dispatch"
)

func Staged(global, local *model.TemplatableBool) bool {
	return global != nil && global.String() == "true" || local != nil && local.String() == "true"
}

type GrantTarget int

const (
	Job GrantTarget = iota
	SharedApp
	HandlerApp
)

// Includes filters a handler's contribution to each credential.
// Explicit expressions can fall back to GITHUB_TOKEN even under the broker.
func (target GrantTarget) Includes(brokered, ownApp, explicitToken bool) bool {
	switch target {
	case HandlerApp:
		return ownApp
	case SharedApp:
		return !ownApp && !explicitToken
	default:
		return !brokered || !ownApp && explicitToken
	}
}

func DispatchToolPermissions(config *model.SafeOutputsConfig, tool *model.DispatchRepositoryToolConfig, target GrantTarget) *permission.Permissions {
	if tool == nil || Staged(config.Staged, tool.Staged) || !target.Includes(config.TokenBroker, tool.GitHubApp != nil, tool.GitHubToken != "") {
		return nil
	}
	return permissions.NewContentsWrite()
}

func DispatchPermissions(config *model.SafeOutputsConfig, target GrantTarget) *permission.Permissions {
	if config == nil || config.DispatchRepository == nil {
		return nil
	}
	for _, tool := range config.DispatchRepository.Tools {
		if grant := DispatchToolPermissions(config, tool, target); grant != nil {
			return grant
		}
	}
	return nil
}

// ContinuationPermissions returns the safe-output publisher's grant
// for a routed continuation: issues: write to open an approval Issue, actions: write to
// dispatch a follow-up workflow. Queue successors use the ledger's existing grants.
// Staged routes only preview and need no write.
func ContinuationPermissions(safeOutputs *model.SafeOutputsConfig, target GrantTarget) *permission.Permissions {
	if safeOutputs == nil || target == HandlerApp {
		return nil
	}
	config := safeOutputs.RequestContinuation
	if config == nil || config.Route == "" || Staged(safeOutputs.Staged, config.Staged) {
		return nil
	}
	// Broker policy, not GITHUB_TOKEN job permissions, authorizes brokered effects.
	if safeOutputs.TokenBroker && target == Job {
		return nil
	}
	switch config.Route {
	case RouteIssue:
		return permissions.NewIssuesWrite()
	case RouteDispatch:
		return permissions.NewActionsWrite()
	default:
		return nil
	}
}
