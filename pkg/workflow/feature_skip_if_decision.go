package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/feature/skipifdecision"
)

func (c *Compiler) resolveSkipIfDecision(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	engine CodingAgentEngine,
) error {
	var cfg skipifdecision.Config
	if frontmatter != nil {
		if raw, exists := frontmatter["skip-if-decision"]; exists {
			var err error
			cfg, err = skipifdecision.Decode(raw)
			if err != nil {
				return err
			}
		}
	}
	resolved, err := skipifdecision.Resolve(cfg, skipifdecision.Capabilities{
		FirewallEnabled:         workflowFirewallEnabled(workflowData),
		ProtectedSessionCapture: engineHasProtectedSessionCapture(engine),
	})
	if err != nil {
		return err
	}
	workflowData.SkipIfDecision = resolved
	return nil
}

func engineHasProtectedSessionCapture(engine CodingAgentEngine) bool {
	behaviorEngine, ok := engine.(*BehaviorDefinedEngine)
	return ok && behaviorEngine.protectedSessionCaptureEnabled()
}

func skipIfDecisionRunKind(data *EngineRun) skipifdecision.RunKind {
	switch workflowRunPhase(data) {
	case runPhaseDetection:
		return skipifdecision.RunKindDetection
	case runPhaseEvals:
		return skipifdecision.RunKindEvals
	default:
		return skipifdecision.RunKindAgent
	}
}

func isSkipIfDecisionEnabled(data *EngineRun) bool {
	if data == nil {
		return false
	}
	return (skipifdecision.Config{Questions: data.SkipQuestions()}).EnabledFor(skipIfDecisionRunKind(data))
}

func wrapCustomHarnessDecisionCommand(data *EngineRun, engineName, defaultHarness, command string) string {
	if isSkipIfDecisionEnabled(data) && data.EngineConfig() != nil &&
		data.EngineConfig().HarnessScript != "" && data.EngineConfig().HarnessScript != defaultHarness {
		return buildShellHarnessCommand(engineName, command)
	}
	return command
}

func applySkipIfDecisionEnv(env map[string]string, data *EngineRun) {
	if !isSkipIfDecisionEnabled(data) {
		return
	}
	// The questions remain data, not shell source or an AWF host-side step.
	encoded, err := json.Marshal(data.SkipQuestions())
	if err != nil {
		panic(fmt.Sprintf("BUG: failed to marshal skip-if-decision questions: %v", err))
	}
	env["GH_AW_SKIP_IF_DECISION"] = string(encoded)
	env["AWF_REFLECT_ENABLED"] = "1"
}
