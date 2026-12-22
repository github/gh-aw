package workflow

import (
	"fmt"
	"slices"
	"strings"

	yaml "github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/workflow/conditions"
)

type detectionCheckout struct {
	key            string
	index          int
	entry          *resolvedCheckout
	stepID         string
	sparseConeMode *bool // nil preserves the authored action's default
	eventDefault   bool
}

// Describe the checkouts in agent execution order. Authored checkout actions are
// replayed as checkouts, without copying arbitrary setup commands into detection.
func (selected agentCheckouts) workspaceCheckouts(sections detectionCheckoutStepSections) ([]detectionCheckout, error) {
	merged := selected.merged
	var entries []detectionCheckout
	nextIndex := len(merged.Ordered)
	addAuthored := func(section string) error {
		authored, err := detectionAuthoredCheckouts(section, nextIndex)
		entries = append(entries, authored...)
		nextIndex += len(authored)
		return err
	}
	if err := addAuthored(sections.preSteps); err != nil {
		return nil, err
	}
	if selected.defaultEmitted {
		entry := merged.Default()
		index := nextIndex
		if entry == nil {
			entry = &resolvedCheckout{}
			nextIndex++
		} else {
			index = merged.DefaultIndex
		}
		if selected.trialDefault != nil {
			entry = selected.trialDefault
		}
		eventDefault := selected.trialDefault == nil && selected.defaultRef == "" &&
			entry.Ref == "" && entry.Repository == "" && entry.Path == "" && !entry.Wiki && !entry.Multi
		entries = append(entries, detectionCheckout{key: "root", index: index, entry: entry, eventDefault: eventDefault})
	}
	for index, entry := range merged.Ordered {
		if !entry.IsDefault() {
			entries = append(entries, detectionCheckout{key: fmt.Sprintf("checkout_%d", index), index: index, entry: entry})
		}
	}
	for _, section := range []string{sections.customSteps, sections.preAgentSteps} {
		if err := addAuthored(section); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func replayCheckouts(selected []detectionCheckout, workflowEnv *workflowEnvView) ([]detectionCheckout, error) {
	entries := slices.Clone(selected)
	for index := range entries {
		checkout := &entries[index]
		// Work on a copy: detection overrides must never affect capture, agent
		// authentication, or the safe-output checkout manager.
		entry := *checkout.entry
		if entry.DetectionToken != "" || entry.DetectionApp != nil {
			entry.Token, entry.GitHubApp = entry.DetectionToken, entry.DetectionApp
		}
		checkout.entry = &entry
		values := []string{checkout.entry.Token}
		if app := checkout.entry.GitHubApp; app != nil {
			values = append(values, app.AppID, app.PrivateKey, app.Owner)
			values = append(values, app.Repositories...)
		}
		for _, value := range values {
			if context := detectionCheckoutUnavailableContext(value, workflowEnv); context != "" {
				return nil, fmt.Errorf("threat detection cannot replay %s authentication from the agent-only %s context; configure checkout.github-token with a secret or checkout.github-app, or set checkout.detection-github-token or checkout.detection-github-app so detection can obtain its own credentials", checkout.key, context)
			}
		}
	}
	return entries, nil
}

func detectionCheckoutUnavailableContext(value string, workflowEnv *workflowEnvView) string {
	for _, reference := range conditions.InterpolationReferences(value) {
		switch strings.ToLower(reference[0]) {
		case "steps", "job", "matrix", "strategy":
			return reference[0]
		case "github":
			if conditions.ReferenceHasPrefix(reference, []string{"github", "job"}) {
				return "github.job"
			}
		case "env":
			// Workflow env is emitted above jobs and is available in detection.
			// Do not accept runtime-created variables, dynamic indexing, or env
			// declarations that themselves depend on job-local contexts.
			if len(reference) != 2 {
				return "env"
			}
			declared, ok := workflowEnv.values[reference[1]]
			if !ok {
				return "env"
			}
			for _, dependency := range conditions.InterpolationReferences(fmt.Sprint(declared)) {
				if conditions.ReferenceHasPrefix(dependency, []string{"github", "job"}) {
					return "github.job"
				}
				switch strings.ToLower(dependency[0]) {
				case "github", "inputs", "vars", "secrets":
				default:
					return "env"
				}
			}
		}
	}
	return ""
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
			replay, err := parseDetectionAuthoredCheckout(inputs)
			if err != nil {
				return nil, fmt.Errorf("authored checkout cannot be replayed for threat detection: %w", err)
			}
			replay.stepID, _ = step["id"].(string)
			replay.key = fmt.Sprintf("checkout_%d", nextIndex)
			replay.index = nextIndex
			entries = append(entries, *replay)
			nextIndex++
		}
	}
	return entries, nil
}
