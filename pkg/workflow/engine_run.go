package workflow

import (
	"maps"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

// EngineRun describes one engine invocation. Detection must construct its own
// run rather than inheriting the main agent's tools, mounts or retry policy.
type EngineRun struct {
	EngineID          string
	Model             string
	ModelPolicy       modelpolicy.Resolved
	PromptPath        string
	Network           NetworkPermissions
	Sandbox           SandboxConfig
	Budgets           budgets.Config
	HarnessMaxRetries string
	Tools             []string
	MCPServers        []string
	Env               map[string]string
	SkipQuestions     []string
}

func newMainEngineRun(data *WorkflowData) EngineRun {
	run := EngineRun{
		EngineID:      ResolveEngineID(data),
		Model:         data.Model,
		ModelPolicy:   data.Slices.ModelPolicy,
		PromptPath:    constants.AwPromptsFile,
		Network:       data.Slices.Network.Clone(),
		Sandbox:       data.Slices.Sandbox.Clone(),
		Budgets:       data.Slices.Budgets,
		Tools:         data.Tools.GetToolNames(),
		MCPServers:    slices.Sorted(maps.Keys(data.effectiveTools().resolvedMCPServers)),
		Env:           maps.Clone(getEngineEnvOverrides(data)),
		SkipQuestions: slices.Clone(data.Slices.SkipIfDecision.Questions),
	}
	if data.EngineConfig != nil {
		run.HarnessMaxRetries = data.EngineConfig.HarnessMaxRetries
	}
	return run
}
