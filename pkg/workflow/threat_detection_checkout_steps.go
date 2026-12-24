package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func isAuthoredCheckout(step map[string]any) bool {
	uses, _ := step["uses"].(string)
	return strings.HasPrefix(strings.ToLower(uses), "actions/checkout@")
}

// Runtime deduplication and checkout ID assignment both used to reformat the installer.
func sectionStepsChanged(data *WorkflowData, name string, steps stepList) bool {
	for _, section := range data.AgentStepSections() {
		if section.Path != name {
			continue
		}
		if len(section.Steps) != len(steps) {
			return true
		}
		for i, step := range steps {
			if section.Steps[i]["id"] == nil && step["id"] != nil {
				return true
			}
		}
	}
	return false
}

type detectionCheckoutStepSections struct {
	preSteps      stepList
	customSteps   stepList
	preAgentSteps stepList
}

// Give authored checkouts stable identities without mutating WorkflowData.
// Existing IDs are preserved and every authored section participates in collision
// avoidance. Repeated calls produce identical sections.
func prepareDetectionCheckoutStepSections(data *WorkflowData) detectionCheckoutStepSections {
	var result detectionCheckoutStepSections
	var postSteps stepList
	// Replay only top-level setup, not job hooks. Post-step IDs still reserve names.
	for _, section := range data.AgentStepSections() {
		switch section.Path {
		case "pre-steps":
			result.preSteps = section.Steps
		case "steps":
			result.customSteps = section.Steps
		case "pre-agent-steps":
			result.preAgentSteps = section.Steps
		case "post-steps":
			postSteps = section.Steps
		}
	}
	if !needsDetectionCheckoutState(data.SafeOutputs) {
		return result
	}
	used := map[string]bool{}
	for _, section := range []stepList{result.preSteps, result.customSteps, result.preAgentSteps, postSteps} {
		for _, step := range section {
			if id, ok := step["id"].(string); ok {
				used[id] = true
			}
		}
	}
	for _, target := range []*stepList{&result.preSteps, &result.customSteps, &result.preAgentSteps} {
		steps := slices.Clone(*target)
		for i, step := range steps {
			if !isAuthoredCheckout(step) || step["id"] != nil {
				continue
			}
			for index := 0; ; index++ {
				id := fmt.Sprintf("gh-aw-captured-checkout-%d", index)
				if !used[id] {
					steps[i] = maps.Clone(step)
					steps[i]["id"], used[id] = id, true
					break
				}
			}
		}
		*target = steps
	}
	return result
}
