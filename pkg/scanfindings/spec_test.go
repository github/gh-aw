//go:build !integration

package scanfindings_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/github/gh-aw/pkg/scanfindings"
)

// TestSpec_Types_SeverityLevel validates the documented severity vocabulary.
func TestSpec_Types_SeverityLevel(t *testing.T) {
	assert.Equal(t, "unknown", scanfindings.SeverityUnknown.String(), "unknown severity should use the documented canonical name")
	assert.Equal(t, "info", scanfindings.SeverityInfo.String(), "info severity should use the documented canonical name")
	assert.Equal(t, "low", scanfindings.SeverityLow.String(), "low severity should use the documented canonical name")
	assert.Equal(t, "medium", scanfindings.SeverityMedium.String(), "medium severity should use the documented canonical name")
	assert.Equal(t, "high", scanfindings.SeverityHigh.String(), "high severity should use the documented canonical name")
	assert.Equal(t, "critical", scanfindings.SeverityCritical.String(), "critical severity should use the documented canonical name")
}

// TestSpec_PublicAPI_ParseSeverity validates the documented behavior of ParseSeverity.
func TestSpec_PublicAPI_ParseSeverity(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected scanfindings.SeverityLevel
	}{
		{name: "high is case insensitive", input: "High", expected: scanfindings.SeverityHigh},
		{name: "critical is case insensitive", input: "CRITICAL", expected: scanfindings.SeverityCritical},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := scanfindings.ParseSeverity(tt.input)
			assert.Equal(t, tt.expected, result, "severity mismatch for: %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_SeverityOrdering validates the documented ordering helpers.
func TestSpec_PublicAPI_SeverityOrdering(t *testing.T) {
	assert.Greater(t, scanfindings.SeverityCritical.Rank(), scanfindings.SeverityHigh.Rank(), "critical should rank above high")
	assert.Greater(t, scanfindings.SeverityHigh.Rank(), scanfindings.SeverityMedium.Rank(), "high should rank above medium")
	assert.Greater(t, scanfindings.SeverityMedium.Rank(), scanfindings.SeverityLow.Rank(), "medium should rank above low")
	assert.Greater(t, scanfindings.SeverityLow.Rank(), scanfindings.SeverityInfo.Rank(), "low should rank above info")
	assert.Greater(t, scanfindings.SeverityInfo.Rank(), scanfindings.SeverityUnknown.Rank(), "info should rank above unknown")

	assert.True(t, scanfindings.SeverityHigh.AtLeast(scanfindings.SeverityMedium), "high should satisfy a medium threshold")
	assert.True(t, scanfindings.SeverityMedium.AtLeast(scanfindings.SeverityMedium), "equal severities should satisfy the threshold")
	assert.False(t, scanfindings.SeverityLow.AtLeast(scanfindings.SeverityHigh), "low should not satisfy a high threshold")
}

// TestSpec_PublicAPI_ErrorType validates the documented console error type mapping.
func TestSpec_PublicAPI_ErrorType(t *testing.T) {
	for _, severity := range []scanfindings.SeverityLevel{
		scanfindings.SeverityUnknown,
		scanfindings.SeverityInfo,
		scanfindings.SeverityLow,
		scanfindings.SeverityMedium,
		scanfindings.SeverityHigh,
		scanfindings.SeverityCritical,
	} {
		assert.Contains(t, []string{"error", "warning", "info"}, severity.ErrorType(),
			"ErrorType should return one of the documented console error types for %s", severity)
	}
}

// TestSpec_PublicAPI_NewFinding validates the documented conversion behavior.
func TestSpec_PublicAPI_NewFinding(t *testing.T) {
	params := scanfindings.NewFindingParams{
		RuleID:        "template-injection",
		SeverityLabel: "High",
		Message:       "supplied message",
		File:          ".github/workflows/demo.lock.yml",
		Line:          12,
		Column:        24,
	}

	finding := scanfindings.NewFinding(params)
	assert.Equal(t, params.RuleID, finding.RuleID, "NewFinding should preserve the supplied rule ID")
	assert.Equal(t, scanfindings.SeverityHigh, finding.Severity, "NewFinding should normalize severity case-insensitively")
	assert.Equal(t, params.Message, finding.Message, "NewFinding should preserve the supplied message")
	assert.Equal(t, params.File, finding.File, "NewFinding should preserve the supplied file")
	assert.Equal(t, params.Line, finding.Line, "NewFinding should preserve the supplied line")
	assert.Equal(t, params.Column, finding.Column, "NewFinding should preserve the supplied column")
}

// TestSpec_Types_Finding validates the documented Finding fields and conversion behavior.
func TestSpec_Types_Finding(t *testing.T) {
	finding := scanfindings.Finding{
		RuleID:   "template-injection",
		Severity: scanfindings.SeverityHigh,
		Message:  "[High] template-injection: template injection with untrusted input",
		File:     ".github/workflows/demo.lock.yml",
		Line:     12,
		Column:   24,
		Context:  []string{"line 11", "line 12", "line 13"},
	}

	err := finding.CompilerError()
	assert.Equal(t, finding.File, err.Position.File, "compiler error should preserve the finding file")
	assert.Equal(t, finding.Line, err.Position.Line, "compiler error should preserve the finding line")
	assert.Equal(t, finding.Column, err.Position.Column, "compiler error should preserve the finding column")
	assert.Equal(t, finding.Message, err.Message, "compiler error should preserve the finding message")
	assert.Equal(t, finding.Context, err.Context, "compiler error should preserve the finding context")
}

// TestSpec_PublicAPI_FormatMessage validates the documented message format.
func TestSpec_PublicAPI_FormatMessage(t *testing.T) {
	tests := []struct {
		name        string
		severity    string
		ruleID      string
		description string
		expected    string
	}{
		{name: "all parts included", severity: "High", ruleID: "template-injection", description: "template injection with untrusted input", expected: "[High] template-injection: template injection with untrusted input"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := scanfindings.FormatMessage(tt.severity, tt.ruleID, tt.description)
			assert.Equal(t, tt.expected, result, "formatted message mismatch for: %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_Render validates the documented shared console rendering behavior.
func TestSpec_PublicAPI_Render(t *testing.T) {
	findings := []scanfindings.Finding{{
		Severity: scanfindings.SeverityHigh,
		Message:  scanfindings.FormatMessage("High", "template-injection", "template injection with untrusted input"),
		File:     ".github/workflows/demo.lock.yml",
		Line:     12,
		Column:   24,
	}}

	var buf bytes.Buffer
	scanfindings.Render(&buf, findings)

	assert.Contains(t, buf.String(), findings[0].Message, "the supplied writer should receive the finding message")
}

// TestSpec_PublicAPI_Sort validates the documented severity ordering.
func TestSpec_PublicAPI_Sort(t *testing.T) {
	findings := []scanfindings.Finding{
		{File: "a.yml", Line: 1, Column: 1, Severity: scanfindings.SeverityLow, RuleID: "a"},
		{File: "a.yml", Line: 1, Column: 1, Severity: scanfindings.SeverityCritical, RuleID: "b"},
		{File: "a.yml", Line: 1, Column: 1, Severity: scanfindings.SeverityHigh, RuleID: "c"},
	}

	scanfindings.Sort(findings)

	assert.Equal(t, []scanfindings.SeverityLevel{
		scanfindings.SeverityCritical,
		scanfindings.SeverityHigh,
		scanfindings.SeverityLow,
	}, []scanfindings.SeverityLevel{
		findings[0].Severity,
		findings[1].Severity,
		findings[2].Severity,
	}, "findings at the same position should be sorted by descending severity")
}

// TestSpec_PublicAPI_SortKeys checks the documented grouping keys without
// assuming a direction that the README does not specify.
func TestSpec_PublicAPI_SortKeys(t *testing.T) {
	tests := []struct {
		name      string
		change    func([]scanfindings.Finding)
		sameGroup func(scanfindings.Finding, scanfindings.Finding) bool
	}{
		{
			name: "file",
			change: func(findings []scanfindings.Finding) {
				findings[1].File = "b.yml"
			},
			sameGroup: func(a, b scanfindings.Finding) bool { return a.File == b.File },
		},
		{
			name: "line",
			change: func(findings []scanfindings.Finding) {
				findings[1].Line = 2
			},
			sameGroup: func(a, b scanfindings.Finding) bool { return a.Line == b.Line },
		},
		{
			name: "column",
			change: func(findings []scanfindings.Finding) {
				findings[1].Column = 2
			},
			sameGroup: func(a, b scanfindings.Finding) bool { return a.Column == b.Column },
		},
		{
			name: "rule ID",
			change: func(findings []scanfindings.Finding) {
				findings[0].Severity = scanfindings.SeverityHigh
				findings[2].Severity = scanfindings.SeverityHigh
				findings[1].RuleID = "b"
			},
			sameGroup: func(a, b scanfindings.Finding) bool { return a.RuleID == b.RuleID },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := []scanfindings.Finding{
				{File: "a.yml", Line: 1, Column: 1, Severity: scanfindings.SeverityCritical, RuleID: "a"},
				{File: "a.yml", Line: 1, Column: 1, Severity: scanfindings.SeverityHigh, RuleID: "a"},
				{File: "a.yml", Line: 1, Column: 1, Severity: scanfindings.SeverityLow, RuleID: "a"},
			}
			tt.change(findings)
			scanfindings.Sort(findings)
			assert.True(t, tt.sameGroup(findings[0], findings[1]) || tt.sameGroup(findings[1], findings[2]),
				"findings with the same %s should be adjacent", tt.name)
		})
	}
}

// TestSpec_PublicAPI_CountAtLeast validates the documented severity threshold count.
func TestSpec_PublicAPI_CountAtLeast(t *testing.T) {
	findings := []scanfindings.Finding{
		{Severity: scanfindings.SeverityCritical},
		{Severity: scanfindings.SeverityHigh},
		{Severity: scanfindings.SeverityMedium},
		{Severity: scanfindings.SeverityUnknown},
	}

	assert.Equal(t, 2, scanfindings.CountAtLeast(findings, scanfindings.SeverityHigh),
		"the count should include the threshold and more severe findings")
}
