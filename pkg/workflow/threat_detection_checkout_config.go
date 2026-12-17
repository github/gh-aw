package workflow

import (
	"fmt"
	"strings"

	yaml "github.com/goccy/go-yaml"
)

// detectionCheckoutAuthFAQURL explains credentials unavailable to the detection job.
const detectionCheckoutAuthFAQURL = "https://github.github.com/gh-aw/reference/faq/#why-does-threat-detection-reject-my-checkout-credentials"

type detectionCheckout struct {
	key      string
	index    int
	entry    *resolvedCheckout
	stepID   string
	authored bool
}

// Describe the checkouts in agent execution order. Authored checkout actions are
// replayed as checkouts, without copying arbitrary setup commands into detection.
func (c *compilerInputs) detectionCheckouts(data *WorkflowData) ([]detectionCheckout, error) {
	sections, err := prepareDetectionCheckoutStepSections(data)
	if err != nil {
		return nil, err
	}
	manager := NewCheckoutManager(data.Checkout.Entries)
	var entries []detectionCheckout
	nextIndex := len(manager.ordered)
	addAuthored := func(section string) error {
		authored, err := detectionAuthoredCheckouts(section, nextIndex)
		entries = append(entries, authored...)
		nextIndex += len(authored)
		return err
	}
	if err := addAuthored(sections.preSteps); err != nil {
		return nil, err
	}
	if c.shouldAddCheckoutStep(data) {
		entry := manager.GetDefaultCheckoutOverride()
		index := nextIndex
		if entry == nil {
			entry = &resolvedCheckout{}
			nextIndex++
		} else {
			index = manager.defaultCheckoutIndex(entry)
		}
		entries = append(entries, detectionCheckout{key: "root", index: index, entry: entry})
	}
	for index, entry := range manager.ordered {
		if !entry.isDefault() {
			entries = append(entries, detectionCheckout{key: fmt.Sprintf("checkout_%d", index), index: index, entry: entry})
		}
	}
	for _, section := range []string{sections.customSteps, sections.preAgentSteps} {
		if err := addAuthored(section); err != nil {
			return nil, err
		}
	}
	for _, checkout := range entries {
		type authField struct{ name, value string }
		tokenField := "github-token"
		if checkout.authored {
			tokenField = "with.token"
		}
		fields := []authField{{tokenField, checkout.entry.token}}
		if app := checkout.entry.githubApp; app != nil {
			fields = append(fields,
				authField{"github-app.client-id", app.AppID},
				authField{"github-app.private-key", app.PrivateKey},
				authField{"github-app.owner", app.Owner},
			)
			for _, repository := range app.Repositories {
				fields = append(fields, authField{"github-app.repositories", repository})
			}
		}
		for _, field := range fields {
			for _, reference := range interpolationReferences(field.value) {
				switch strings.ToLower(reference[0]) {
				case "steps", "env", "job", "matrix", "strategy":
					return nil, fmt.Errorf("threat detection cannot replay checkout %q: %s references the %q context, which is not shared with the detection job. Use a credential the detection job can obtain independently for the same repository without broadening access. See %s", checkout.key, field.name, reference[0], detectionCheckoutAuthFAQURL)
				}
			}
		}
	}
	return entries, nil
}

// Only checkout inputs are copied; setup commands and credentials produced in
// the agent job cannot be replayed implicitly in a separate job.
func detectionAuthoredCheckouts(section string, nextIndex int) ([]detectionCheckout, error) {
	var entries []detectionCheckout
	if section == "" {
		return entries, nil
	}
	var document map[string][]map[string]any
	if err := yaml.Unmarshal([]byte(section), &document); err != nil {
		return nil, fmt.Errorf("reading authored checkouts for detection: %w", err)
	}
	for _, steps := range document {
		for _, step := range steps {
			if !isAuthoredCheckout(step) {
				continue
			}
			inputs, _ := step["with"].(map[string]any)
			entry, err := parseDetectionAuthoredCheckout(inputs)
			if err != nil {
				return nil, fmt.Errorf("authored checkout cannot be replayed for threat detection: %w", err)
			}
			stepID, _ := step["id"].(string)
			entries = append(entries, detectionCheckout{key: fmt.Sprintf("checkout_%d", nextIndex), index: nextIndex, entry: entry, stepID: stepID, authored: true})
			nextIndex++
		}
	}
	return entries, nil
}
