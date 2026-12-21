package workflow

import (
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var authorizationInventoryLog = logger.New("workflow:authorization_inventory")

// AuthorizationRoute describes a compiler-resolved output or generated executor.
// Authority values are deliberately excluded from JSON; callers publish fingerprints.
type AuthorizationRoute struct {
	Name          string                   `json:"name"`
	Executor      string                   `json:"executor"`
	Coverage      string                   `json:"coverage"`
	Exempt        bool                     `json:"exempt"`
	Staged        bool                     `json:"staged"`
	Authorization *SafeOutputAuthorization `json:"-"`
}

// InspectEffectiveAuthorization reads the existing resolution and coverage model.
// It never supplies defaults or changes the candidate's authorization requirements.
func InspectEffectiveAuthorization(data *WorkflowData) []AuthorizationRoute {
	routes := []AuthorizationRoute{}
	if data.SafeOutputs == nil {
		authorizationInventoryLog.Print("No safe outputs configured; authorization inventory is empty")
		return routes
	}
	config := data.SafeOutputs
	authorizationInventoryLog.Printf("Inspecting effective authorization: coverage_entries=%d", len(config.AuthorizationCoverage))
	for name, coverage := range config.AuthorizationCoverage {
		base, _, _ := strings.Cut(name, ":")
		requirement := config.AuthorizationRequirements[base]
		if requirement != nil {
			copy := *requirement
			requirement = &copy
		}
		executor, staged := inspectAuthorizationCustomExecutor(config, base)
		if name == safeoutputs.RequestContinuationAdmitAuthorization {
			executor = safeoutputs.SafeOutputAuthorizationExecutor(name)
		}
		staged = staged || safeoutputs.TemplatableBoolIsTrue(config.Staged) || coverage == safeoutputs.CoverageStaged
		builtin, local := safeoutputs.NativeAuthorizationStatus(config, base)
		staged = staged || safeoutputs.TemplatableBoolIsTrue(local)
		if config.DispatchRepository != nil {
			for name, tool := range config.DispatchRepository.Tools {
				if stringutil.NormalizeSafeOutputIdentifier(name) == base {
					staged = staged || safeoutputs.TemplatableBoolIsTrue(tool.Staged)
				}
			}
		}
		if base == safeoutputs.CommentMemoryHandlerKey && data.EffectiveTools().Memory.Comment != nil {
			staged = staged || data.EffectiveTools().Memory.Comment.IsStaged()
		}
		routes = append(routes, AuthorizationRoute{
			Name: name, Executor: executor, Coverage: coverage, Authorization: requirement,
			Exempt: builtin && requirement == nil, Staged: staged,
		})
	}
	slices.SortFunc(routes, func(a, b AuthorizationRoute) int { return strings.Compare(a.Name, b.Name) })
	return routes
}

func inspectAuthorizationCustomExecutor(config *SafeOutputsConfig, base string) (executor string, staged bool) {
	executor = safeoutputs.SafeOutputAuthorizationExecutor(base)
	for name, script := range config.Scripts {
		if stringutil.NormalizeSafeOutputIdentifier(name) == base {
			executor = safeoutputs.AuthorizationExecutorScript
			staged = staged || safeoutputs.TemplatableBoolIsTrue(safeoutputs.SafeScriptAuthorizationStaged(script))
		}
	}
	for name, action := range config.Actions {
		if stringutil.NormalizeSafeOutputIdentifier(name) == base {
			executor = safeoutputs.AuthorizationExecutorAction
			staged = staged || safeoutputs.TemplatableBoolIsTrue(action.Staged)
		}
	}
	for name, job := range config.Jobs {
		if stringutil.NormalizeSafeOutputIdentifier(name) == base {
			executor = safeoutputs.AuthorizationExecutorJob
			staged = staged || safeoutputs.TemplatableBoolIsTrue(job.Staged)
		}
	}
	return executor, staged
}
