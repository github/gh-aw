package workflow

import (
	"strings"
	"testing"
)

func containsEnvValue(stepContent, key, value string) bool {
	return strings.Contains(stepContent, key+": "+value) ||
		strings.Contains(stepContent, key+`: "`+value+`"`)
}

func extractWorkflowStepByName(t *testing.T, workflowYAML, stepName string) string {
	t.Helper()

	marker := "- name: " + stepName
	nameIdx := strings.Index(workflowYAML, marker)
	if nameIdx == -1 {
		t.Fatalf("Expected %q step in generated workflow", stepName)
	}

	lineStart := nameIdx
	for lineStart > 0 && workflowYAML[lineStart-1] != '\n' {
		lineStart--
	}
	indent := workflowYAML[lineStart:nameIdx]
	stepSection := workflowYAML[lineStart:]
	nextStepMarker := "\n" + indent + "- name:"
	if next := strings.Index(stepSection[1:], nextStepMarker); next != -1 {
		stepSection = stepSection[:next+1]
	}
	return stepSection
}

// flattenSteps returns all lines from a sequence of generated action steps.
func flattenSteps(steps []GitHubActionStep) []string {
	var lines []string
	for _, step := range steps {
		lines = append(lines, step...)
	}
	return lines
}

// boolPtr returns a pointer to a bool value.
// This is a shared helper used by both unit and integration tests.
func boolPtr(b bool) *bool {
	return new(b)
}

// ptrBool returns a pointer to a bool value.
func ptrBool(b bool) *bool {
	return new(b)
}

// strPtr returns a pointer to a string value.
// This is a shared helper used by tests to create *string values for templatable fields.
func strPtr(s string) *string {
	return new(s)
}

// templatableBoolPtr returns a pointer to a TemplatableBool value.
func templatableBoolPtr(s string) *TemplatableBool {
	value := TemplatableBool(s)
	return &value
}

// mockValidationError helps create validation errors for testing.
// This is a shared helper used by both unit and integration tests.
type mockValidationError struct {
	msg string
}

func (m *mockValidationError) Error() string {
	return m.msg
}
