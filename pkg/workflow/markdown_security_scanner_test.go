//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFormatSecurityFindings_Empty(t *testing.T) {
	result := FormatSecurityFindings(nil, "test.md")
	assert.Empty(t, result, "should return empty string for no findings")
}

func TestFormatSecurityFindings_Multiple(t *testing.T) {
	findings := []SecurityFinding{
		{
			Category:    CategoryUnicodeAbuse,
			Description: "contains invisible character: zero-width space (U+200B)",
			Line:        5,
		},
		{
			Category:    CategoryHTMLAbuse,
			Description: "<script> tag can execute arbitrary JavaScript",
			Line:        10,
		},
	}

	result := FormatSecurityFindings(findings, "workflow.md")
	assert.Contains(t, result, "2 issue(s)", "should mention issue count")
	assert.Contains(t, result, "unicode-abuse", "should mention first category")
	assert.Contains(t, result, "html-abuse", "should mention second category")
	assert.Contains(t, result, "workflow.md", "should mention file path")
	assert.Contains(t, result, "5:1", "should mention first line number with column")
	assert.Contains(t, result, "10:1", "should mention second line number with column")
	assert.Contains(t, result, "cannot be added", "should mention rejection")
}
