//go:build !integration

package workflow

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidateCommandWorkflowDispatchInputsReportsFirstSortedInput verifies the
// error names the alphabetically first required input, not a random map entry.
func TestValidateCommandWorkflowDispatchInputsReportsFirstSortedInput(t *testing.T) {
	triggers := model.TriggerSummary{
		Commands: commands.Config{Slash: commands.SlashConfig{Names: []string{"run"}}},
		DispatchInputs: map[string]model.TriggerInput{
			"zeta":  {Required: true},
			"alpha": {Required: true},
			"mid":   {Required: true},
			"opt":   {Required: false},
		},
	}

	for range 50 {
		err := validateCommandWorkflowDispatchInputs(triggers)
		require.Error(t, err, "required inputs should be rejected")
		assert.Contains(t, err.Error(), "on.workflow_dispatch.inputs.alpha.required",
			"error should deterministically name the first sorted required input")
	}
}

// TestExtractPreActivationJobOutputsReportsFirstSortedInvalidKey verifies the error
// names the alphabetically first invalid output.
func TestExtractPreActivationJobOutputsReportsFirstSortedInvalidKey(t *testing.T) {
	configMap := map[string]any{
		"outputs": map[string]any{
			"zeta":  1,
			"alpha": 2,
			"mid":   3,
			"ok":    "${{ steps.x.outputs.y }}",
		},
	}

	for range 50 {
		_, err := extractPreActivationJobOutputs("pre_activation", configMap)
		require.Error(t, err, "non-string outputs should be rejected")
		assert.Contains(t, err.Error(), "jobs.pre_activation.outputs.alpha must be a string",
			"error should deterministically name the first sorted invalid output")
	}
}

// TestValidatePreActivationJobConfigReportsFirstSortedUnsupportedField verifies the
// error names the alphabetically first unsupported field.
func TestValidatePreActivationJobConfigReportsFirstSortedUnsupportedField(t *testing.T) {
	jobs := map[string]any{
		"pre_activation": map[string]any{
			"steps": []any{},
			"zeta":  1,
			"alpha": 2,
			"mid":   3,
		},
	}

	for range 50 {
		_, err := validatePreActivationJobConfig(jobs, "pre_activation")
		require.Error(t, err, "unsupported fields should be rejected")
		assert.Contains(t, err.Error(), "unsupported field 'alpha'",
			"error should deterministically name the first sorted unsupported field")
	}
}
