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

// Give authored checkouts stable identities before emitting any agent steps.
// Existing IDs are preserved and every authored section participates in collision
// avoidance. Repeated calls do not rewrite already prepared sections.
func prepareDetectionCheckoutStepIDs(data *WorkflowData) error {
	if !needsDetectionCheckoutState(data) {
		return nil
	}
	sections := []*string{&data.PreSteps, &data.CustomSteps, &data.PreAgentSteps, &data.GeneratedPreSteps, &data.PostSteps}
	documents := make([]map[string][]map[string]any, len(sections))
	comments := make([]yaml.CommentMap, len(sections))
	used := map[string]bool{}
	for index, section := range sections {
		if *section == "" {
			continue
		}
		comments[index] = yaml.CommentMap{}
		if err := yaml.UnmarshalWithOptions([]byte(*section), &documents[index], yaml.CommentToMap(comments[index])); err != nil {
			return fmt.Errorf("reading checkout step identities for detection: %w", err)
		}
		for _, steps := range documents[index] {
			for _, step := range steps {
				if id, ok := step["id"].(string); ok {
					used[id] = true
				}
			}
		}
	}
	for index, document := range documents[:3] {
		if !assignDetectionCheckoutStepIDs(document, used) {
			continue
		}
		content, err := yaml.MarshalWithOptions(document, yaml.WithComment(comments[index]))
		if err != nil {
			return fmt.Errorf("serializing checkout step identities for detection: %w", err)
		}
		*sections[index] = string(content)
	}
	return nil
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
