// This file validates that agent-job step outputs are not referenced in the
// workflow prompt (markdown body). The prompt is built in the activation job;
// agent-job steps run after the activation job and their outputs are therefore
// unavailable when the prompt is assembled. Steps that need to pass data into
// the prompt should write results to files instead.

package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var stepsOutputInPromptLog = logger.New("workflow:steps_output_in_prompt_validation")

// validateStepsOutputsNotInPrompt checks that no agent-job step outputs are
// referenced in the prompt body (MarkdownContent). The prompt is rendered in
// the activation job, before any agent-job step or hook runs.
//
// Use files (e.g. /tmp/gh-aw/agent/result.txt) to pass data from agent-job
// steps into the prompt instead of step outputs.
func validateStepsOutputsNotInPrompt(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.Prompt.MarkdownContent == "" {
		return nil
	}
	if !strings.Contains(workflowData.Prompt.MarkdownContent, "${{") {
		return nil
	}

	agentStepIDs, err := extractAgentJobStepIDs(workflowData)
	if err != nil {
		return err
	}
	if len(agentStepIDs) == 0 {
		stepsOutputInPromptLog.Print("No agent-job step IDs found; skipping prompt step-output check")
		return nil
	}

	seen := make(map[string]struct{})
	var offending []string
	for _, path := range conditions.InterpolationReferences(workflowData.Prompt.MarkdownContent) {
		if len(path) < 2 || !strings.EqualFold(path[0], "steps") {
			continue
		}
		stepID := path[1]
		if location, isAgentStep := agentStepIDs[stepID]; isAgentStep {
			if _, already := seen[stepID]; !already {
				offending = append(offending, stepID+" ("+location+")")
				seen[stepID] = struct{}{}
			}
		}
	}

	if len(offending) == 0 {
		stepsOutputInPromptLog.Print("No agent-job step outputs found in prompt")
		return nil
	}

	stepsOutputInPromptLog.Printf("Found %d agent-job step output(s) in prompt: %v", len(offending), offending)

	return NewValidationError(
		"steps-output-in-prompt",
		"steps referenced in prompt: "+strings.Join(offending, ", "),
		fmt.Sprintf(
			"step(s) %s are defined in the agent job and run after the prompt is rendered in the activation job; "+
				"their outputs are not available at prompt-creation time",
			strings.Join(offending, ", "),
		),
		"Write step results to a file (e.g. /tmp/gh-aw/agent/result.txt) and reference that file path in the prompt instead of using ${{ steps.STEP_ID.outputs.* }}.",
	)
}

func extractAgentJobStepIDs(workflowData *WorkflowData) (map[string]string, error) {
	steps, err := workflowData.AgentJobSteps()
	if err != nil {
		return nil, err
	}
	ids := make(map[string]string)
	for _, step := range steps {
		if id, ok := step.Fields["id"].(string); ok && id != "" {
			ids[id] = step.Path
		}
	}
	return ids, nil
}
