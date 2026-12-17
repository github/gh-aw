package parser

import "fmt"

func (acc *importAccumulator) extractDetectionPrerequisites(index int) error {
	fm := acc.frontmatters[index].Frontmatter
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
	if acc.enginePrerequisites == nil {
		acc.enginePrerequisites = make(map[string]EnginePrerequisites)
	}
	if existing, exists := acc.enginePrerequisites[id]; exists {
		// Compare authored inputs before decoding collapses distinct declarations.
		previous, _ := acc.frontmatters[existing.FrontmatterIndex].Frontmatter["runtimes"].(map[string]any)
		current, _ := fm["runtimes"].(map[string]any)
		if existing.PreAgentSteps != steps || !importInputsEqual(previous, current) {
			return fmt.Errorf("conflicting detection prerequisites for imported engine %q", id)
		}
		return nil
	}
	acc.enginePrerequisites[id] = EnginePrerequisites{FrontmatterIndex: index, PreAgentSteps: steps}
	return nil
}
