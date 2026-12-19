//go:build !integration

package conditions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateBalancedBraces(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantErr    bool
		errorInMsg string
	}{
		{
			name:    "balanced single expression",
			input:   "test-${{ github.ref }}",
			wantErr: false,
		},
		{
			name:    "balanced multiple expressions",
			input:   "test-${{ github.ref }}-${{ github.workflow }}",
			wantErr: false,
		},
		{
			name:    "no expressions",
			input:   "simple-group-name",
			wantErr: false,
		},
		{
			name:       "missing closing braces",
			input:      "test-${{ github.ref",
			wantErr:    true,
			errorInMsg: "unclosed expression braces",
		},
		{
			name:       "extra closing braces",
			input:      "test-github.ref }}",
			wantErr:    true,
			errorInMsg: "unbalanced closing braces",
		},
		{
			name:       "nested incomplete expression",
			input:      "test-${{ github.ref }}-${{ incomplete",
			wantErr:    true,
			errorInMsg: "unclosed expression braces",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateBalancedBraces(tt.input)

			if tt.wantErr {
				require.Error(t, err, "Expected error for input: %s", tt.input)
				if tt.errorInMsg != "" {
					require.ErrorContains(t, err, tt.errorInMsg)
				}
			} else {
				assert.NoError(t, err, "Expected no error for input: %s", tt.input)
			}
		})
	}
}

func TestValidateExpressionContent(t *testing.T) {
	tests := []struct {
		name       string
		expr       string
		fullGroup  string
		wantErr    bool
		errorInMsg string
	}{
		{
			name:      "simple property access",
			expr:      "github.ref",
			fullGroup: "test-${{ github.ref }}",
			wantErr:   false,
		},
		{
			name:      "OR expression",
			expr:      "github.event.issue.number || github.ref",
			fullGroup: "test-${{ github.event.issue.number || github.ref }}",
			wantErr:   false,
		},
		{
			name:      "expression with parentheses",
			expr:      "(github.workflow || github.ref) && github.repository",
			fullGroup: "test-${{ (github.workflow || github.ref) && github.repository }}",
			wantErr:   false,
		},
		{
			name:       "unclosed parenthesis",
			expr:       "(github.workflow",
			fullGroup:  "test-${{ (github.workflow }}",
			wantErr:    true,
			errorInMsg: "unclosed parentheses",
		},
		{
			name:       "extra closing parenthesis",
			expr:       "github.workflow)",
			fullGroup:  "test-${{ github.workflow) }}",
			wantErr:    true,
			errorInMsg: "unbalanced parentheses",
		},
		{
			name:       "unclosed single quote",
			expr:       "github.workflow == 'test",
			fullGroup:  "test-${{ github.workflow == 'test }}",
			wantErr:    true,
			errorInMsg: "unclosed single quote",
		},
		{
			name:       "consecutive operators",
			expr:       "github.workflow && && github.ref",
			fullGroup:  "test-${{ github.workflow && && github.ref }}",
			wantErr:    true,
			errorInMsg: "invalid expression syntax",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateExpressionContent(tt.expr, tt.fullGroup)

			if tt.wantErr {
				require.Error(t, err, "Expected error for expression: %s", tt.expr)
				if tt.errorInMsg != "" {
					require.ErrorContains(t, err, tt.errorInMsg)
				}
			} else {
				assert.NoError(t, err, "Expected no error for expression: %s", tt.expr)
			}
		})
	}
}

func TestValidateBalancedQuotes(t *testing.T) {
	tests := []struct {
		name       string
		expr       string
		wantErr    bool
		errorInMsg string
	}{
		{
			name:    "no quotes",
			expr:    "github.workflow",
			wantErr: false,
		},
		{
			name:    "balanced single quotes",
			expr:    "github.workflow == 'test'",
			wantErr: false,
		},
		{
			name:    "balanced double quotes",
			expr:    "github.workflow == \"test\"",
			wantErr: false,
		},
		{
			name:    "balanced backticks",
			expr:    "github.workflow == `test`",
			wantErr: false,
		},
		{
			name:    "mixed balanced quotes",
			expr:    "github.workflow == 'test' || github.ref == \"value\"",
			wantErr: false,
		},
		{
			name:    "escaped quote inside string",
			expr:    "github.workflow == 'test\\'s'",
			wantErr: false,
		},
		{
			name:       "unclosed single quote",
			expr:       "github.workflow == 'test",
			wantErr:    true,
			errorInMsg: "unclosed single quote",
		},
		{
			name:       "unclosed double quote",
			expr:       "github.workflow == \"test",
			wantErr:    true,
			errorInMsg: "unclosed double quote",
		},
		{
			name:       "unclosed backtick",
			expr:       "github.workflow == `test",
			wantErr:    true,
			errorInMsg: "unclosed backtick",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateBalancedQuotes(tt.expr)

			if tt.wantErr {
				require.Error(t, err, "Expected error for expression: %s", tt.expr)
				if tt.errorInMsg != "" {
					require.ErrorContains(t, err, tt.errorInMsg)
				}
			} else {
				assert.NoError(t, err, "Expected no error for expression: %s", tt.expr)
			}
		})
	}
}

func BenchmarkValidateBalancedBraces(b *testing.B) {
	input := "gh-aw-${{ github.workflow }}-${{ github.event.pull_request.number || github.ref }}"

	for b.Loop() {
		_ = ValidateBalancedBraces(input)
	}
}

func BenchmarkValidateExpressionContent(b *testing.B) {
	expr := "(github.workflow || github.ref) && github.repository"
	fullGroup := "test-${{ (github.workflow || github.ref) && github.repository }}"

	for b.Loop() {
		_ = validateExpressionContent(expr, fullGroup)
	}
}
