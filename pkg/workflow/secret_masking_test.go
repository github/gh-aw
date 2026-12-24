//go:build !integration

package workflow

import (
	"strings"
	"testing"
)

func TestGenerateCustomSecretMaskingStep(t *testing.T) {
	tests := []struct {
		name                string
		step                map[string]any
		expectedContains    []string
		expectedNotContains []string
	}{
		{
			name: "simple step with run command",
			step: map[string]any{
				"name": "Test step",
				"run":  "echo test",
			},
			expectedContains: []string{
				"- name: Test step",
				"run: echo test",
			},
		},
		{
			name: "step with multi-line run command",
			step: map[string]any{
				"name": "Multi-line step",
				"run":  "echo line1\necho line2\necho line3",
			},
			expectedContains: []string{
				"- name: Multi-line step",
				"run: |",
				"echo line1",
				"echo line2",
				"echo line3",
			},
		},
		{
			name: "step with if condition",
			step: map[string]any{
				"name": "Conditional step",
				"if":   "always()",
				"run":  "echo conditional",
			},
			expectedContains: []string{
				"- name: Conditional step",
				"if: always()",
				"run: echo conditional",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newJobBuilderCompiler()
			c.stepOrderTracker = NewStepOrderTracker()
			var yaml strings.Builder

			data := &WorkflowData{}
			data.SecretMasking.Steps = []map[string]any{tt.step}
			c.generateSecretRedactionStep(c.stepOrderTracker, &yaml, "", data, nil)

			result := yaml.String()

			for _, expected := range tt.expectedContains {
				if !strings.Contains(result, expected) {
					t.Errorf("Expected YAML to contain %q but it didn't.\nGenerated YAML:\n%s", expected, result)
				}
			}

			for _, notExpected := range tt.expectedNotContains {
				if strings.Contains(result, notExpected) {
					t.Errorf("Expected YAML not to contain %q but it did.\nGenerated YAML:\n%s", notExpected, result)
				}
			}
		})
	}
}
