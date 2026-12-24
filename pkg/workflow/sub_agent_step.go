package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var subAgentStepLog = logger.New("workflow:sub_agent_step")

// generateRestoreInlineSubAgentsStep emits a step that copies inline sub-agent files
// from the activation artifact into the workspace after the base-branch restore.
//
// Sub-agent files are written by interpolate_prompt.cjs into /tmp/gh-aw/<engineDir>/
// during the activation job and uploaded as part of the activation artifact.
// This step restores them so the engine CLI can discover them.
//
// Inline sub-agents are enabled by default. The shell logic lives in
// restore_inline_sub_agents.sh for maintainability and testability.
func generateRestoreInlineSubAgentsStep(engines engineBinding, id string, routing inlineRouting) actions.RunStep {
	engineID := engines.engineRuntimeID(id)
	subAgentDir := engineConfigBaseDirForRegistry(engines.engineRegistry, engineID) + "/agents"
	subAgentExt := parser.GetEngineSubAgentExt(engineID)
	subAgentStepLog.Printf("Generating restore inline sub-agents step: engine=%s, dir=%s, ext=%s", engineID, subAgentDir, subAgentExt)

	var step actions.RunStep
	step.Name = "Restore inline sub-agents from activation artifact"
	step.SetEnv("GH_AW_SUB_AGENT_DIR", actions.Literal(subAgentDir))
	step.SetEnv("GH_AW_SUB_AGENT_EXT", actions.Literal(subAgentExt))
	if routing.Staged() && routing.provider != "" {
		step.SetEnv("GH_AW_ROUTING_SUBAGENTS_FILE", actions.Literal("${{ runner.temp }}/awf-routing-subagents.json"))
		step.SetEnv("GH_AW_ROUTING_SUBAGENTS_PROVIDER", actions.Literal(routing.provider))
		step.SetEnv("GH_AW_ENGINE_ID", actions.Literal(strings.ToLower(engineID)))
		if agents := routing.Implicit; len(agents) > 0 {
			stems := make([]string, 0, len(agents))
			for _, agent := range agents {
				stems = append(stems, agent.Stem)
			}
			step.SetEnv("GH_AW_ROUTING_SUBAGENTS_AUTO", actions.Literal(strings.Join(stems, ",")))
		}
	}
	step.Run = `bash "${RUNNER_TEMP}/gh-aw/actions/restore_inline_sub_agents.sh"`
	return step
}
