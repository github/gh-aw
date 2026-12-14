package parser

import (
	"fmt"
	"strings"
)

func (acc *importAccumulator) extractDetectionPrerequisites(fm map[string]any) error {
	engine, ok := fm["engine"].(map[string]any)
	if !ok {
		return nil
	}
	id, ok := engine["id"].(string)
	if !ok || id == "" || engine["behaviors"] == nil {
		return nil
	}
	steps, err := extractYAMLFieldFromMap(fm, "pre-agent-steps")
	if err != nil {
		return err
	}
	prereqs := EnginePrerequisites{PreAgentSteps: steps}
	if runtimes, ok := fm["runtimes"].(map[string]any); ok {
		prereqs.Runtimes = runtimes
	}
	if acc.enginePrerequisites == nil {
		acc.enginePrerequisites = make(map[string]EnginePrerequisites)
	}
	if existing, exists := acc.enginePrerequisites[id]; exists {
		if existing.PreAgentSteps != prereqs.PreAgentSteps || !importInputsEqual(existing.Runtimes, prereqs.Runtimes) {
			return fmt.Errorf("conflicting detection prerequisites for imported engine %q", id)
		}
		return nil
	}
	acc.enginePrerequisites[id] = prereqs
	return nil
}

func (acc *importAccumulator) appendYAMLBuilderField(fm map[string]any, field string, builder *strings.Builder) {
	content, err := extractYAMLFieldFromMap(fm, field)
	if err != nil || content == "" {
		return
	}
	builder.WriteString(content + "\n")
}
