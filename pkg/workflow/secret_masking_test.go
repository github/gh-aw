//go:build !integration

package workflow

import (
	"strings"
	"testing"
)

func TestWindowsCustomSecretMaskingBindings(t *testing.T) {
	c := newJobBuilderCompiler()
	step := generateCustomSecretMaskingStep(NewStepOrderTracker(), map[string]any{
		"name": "Mask title",
		"run":  `echo "${{ github.event.issue.title }}"`,
	}, &c.settings.report)
	legacy := strings.Join(testRenderedList(step), "")
	rendered := renderStepForRunner("  agent:\n    steps:\n"+legacy, "windows-latest", "agent")
	script := decodeWindowsWSLRunScript(t, rendered)
	if !strings.Contains(rendered, "${{ github.event.issue.title }}") || strings.TrimSpace(script) != `echo "$GH_AW_GITHUB_EVENT_ISSUE_TITLE"` {
		t.Fatalf("expected the event title to reach WSL through the environment, got %q", script)
	}
}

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
				"name: Conditional step",
				"if: always()",
				"run: echo conditional",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newJobBuilderCompiler()
			c.stepOrderTracker = NewStepOrderTracker()
			result := strings.Join(testRenderedList(generateCustomSecretMaskingStep(c.stepOrderTracker, tt.step, &c.settings.report)), "")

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
