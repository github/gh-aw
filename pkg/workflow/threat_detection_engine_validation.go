package workflow

import (
	"errors"
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
)

// The bundled path never silently substitutes a harness. Keep legacy inline
// selection separate until that path is removed.
func (c *Compiler) validateBundledDetectionEngine(data *WorkflowData) error {
	if !isFeatureEnabled(constants.GHAWDetectionFeatureFlag, data) || !IsDetectionJobEnabled(data.SafeOutputs) || data.SafeOutputs.ThreatDetection.EngineDisabled {
		return nil
	}
	mainID := normalizeThreatDetectionEngineID(data, ResolveEngineID(data))
	id := c.getThreatDetectionEngineID(data)
	if id != mainID && isThreatDetectionCapableEngineID(id) && !slices.Contains(declarableDetectionEngineIDs, id) {
		return fmt.Errorf("safe-outputs.threat-detection.engine %q cannot replace main engine %q; built-in cross-engine detection supports copilot, claude, and codex only", id, mainID)
	}
	engine, err := c.getAgenticEngine(id)
	if err != nil {
		return fmt.Errorf("safe-outputs.threat-detection.engine %q: %w", id, err)
	}
	config := resolveExternalDetectorEngineConfig(data, id)
	if builtinEnginePolicies[id].detection.rejectCommand && config.Command != "" {
		return fmt.Errorf("bundled %s detection does not yet support engine.command; remove the custom detector command or explicitly select a supported detector without a custom command", id)
	}
	switch builtinEngine(id).(type) {
	case *AgyEngine:
		if config.Command != "" {
			return errors.New("bundled agy detection does not yet support engine.command; use the verified default installation or select an explicit copilot, claude, or codex detector")
		}
		if err := validateAgyEngineConfig(config, budgets.Config{}); err != nil {
			return fmt.Errorf("safe-outputs.threat-detection: %w", err)
		}
	case *PiEngine:
		if err := validatePiJSONConfig(config.Config); err != nil {
			return fmt.Errorf("safe-outputs.threat-detection: %w", err)
		}
	}
	if isThreatDetectionCapableEngineID(id) {
		return nil
	}
	imported, ok := engine.(*BehaviorDefinedEngine)
	if !ok {
		return fmt.Errorf("bundled detection engine %q requires a behavior-defined imported engine", id)
	}
	def := imported.definition
	if def.Behaviors == nil || def.Behaviors.Execution == nil || def.Behaviors.Execution.CommandName == "" || def.Behaviors.HarnessScript == "" {
		return fmt.Errorf("bundled detection for imported engine %q requires behaviors.execution.command-name and behaviors.harness-script; set safe-outputs.threat-detection.engine to copilot, claude, codex, or false", id)
	}
	if !imported.usesUniversalLLMConsumer() || len(def.Auth) > 0 || def.Provider.Auth != nil || config.Auth != nil {
		return fmt.Errorf("bundled detection for imported engine %q requires universal-llm-consumer authentication without direct auth; set safe-outputs.threat-detection.engine to copilot, claude, codex, or false", id)
	}
	return nil
}

func detectorUsesHostPublication(engineID string) bool {
	return !slices.Contains(declarableDetectionEngineIDs, engineID)
}
