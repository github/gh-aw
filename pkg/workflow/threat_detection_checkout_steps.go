package workflow

import (
	"fmt"
	"strings"

	yaml "github.com/goccy/go-yaml"
)

func isAuthoredCheckout(step map[string]any) bool {
	uses, _ := step["uses"].(string)
	return strings.HasPrefix(strings.ToLower(uses), "actions/checkout@")
}

type detectionCheckoutStepSections struct {
	preSteps      string
	customSteps   string
	preAgentSteps string
}

// Give authored checkouts stable identities without mutating WorkflowData.
// Existing IDs are preserved and every authored section participates in collision
// avoidance. Repeated calls produce identical sections.
func prepareDetectionCheckoutStepSections(data *WorkflowData) (detectionCheckoutStepSections, error) {
	var result detectionCheckoutStepSections
	var postSteps string
	// Replay only top-level setup, not job hooks. Post-step IDs still reserve names.
	for _, section := range data.AgentStepSections() {
		switch section.Path {
		case "pre-steps":
			result.preSteps = section.YAML
		case "steps":
			result.customSteps = section.YAML
		case "pre-agent-steps":
			result.preAgentSteps = section.YAML
		case "post-steps":
			postSteps = section.YAML
		}
	}
	if !needsDetectionCheckoutState(data) {
		return result, nil
	}
	sections := []string{result.preSteps, result.customSteps, result.preAgentSteps, generatedPreSteps(data), postSteps}
	documents := make([]map[string][]map[string]any, len(sections))
	comments := make([]yaml.CommentMap, len(sections))
	used := map[string]bool{}
	for index, section := range sections {
		if section == "" {
			continue
		}
		comments[index] = yaml.CommentMap{}
		if err := yaml.UnmarshalWithOptions([]byte(section), &documents[index], yaml.CommentToMap(comments[index])); err != nil {
			return detectionCheckoutStepSections{}, fmt.Errorf("reading checkout step identities for detection: %w", err)
		}
		for _, steps := range documents[index] {
			for _, step := range steps {
				if id, ok := step["id"].(string); ok {
					used[id] = true
				}
			}
		}
	}
	targets := []*string{&result.preSteps, &result.customSteps, &result.preAgentSteps}
	for index, document := range documents[:3] {
		if !assignDetectionCheckoutStepIDs(document, used) {
			continue
		}
		content, err := yaml.MarshalWithOptions(document, yaml.WithComment(comments[index]))
		if err != nil {
			return detectionCheckoutStepSections{}, fmt.Errorf("serializing checkout step identities for detection: %w", err)
		}
		*targets[index] = string(content)
	}
	return result, nil
}

func assignDetectionCheckoutStepIDs(document map[string][]map[string]any, used map[string]bool) bool {
	changed := false
	for _, steps := range document {
		for _, step := range steps {
			if !isAuthoredCheckout(step) || step["id"] != nil {
				continue
			}
			for index := 0; ; index++ {
				id := fmt.Sprintf("gh-aw-captured-checkout-%d", index)
				if !used[id] {
					step["id"], used[id], changed = id, true, true
					break
				}
			}
		}
	}
	return changed
}
