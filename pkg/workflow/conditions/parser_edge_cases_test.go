//go:build !integration

package conditions

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExpressionParserRejectsTrailingTokens(t *testing.T) {
	_, err := ParseExpression("github.ref github.sha")
	require.Error(t, err)
}

// TestParseExpressionEmptyString tests ParseExpression with empty string
func TestParseExpressionEmptyString(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "empty string",
			input: "",
		},
		{
			name:  "whitespace only",
			input: "   \t\n  ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseExpression(tt.input)
			require.Error(t, err, "ParseExpression() with empty/whitespace string should return error")
			require.ErrorContains(t, err, "empty expression",
				"ParseExpression(%q) unexpected error message", tt.input)
		})
	}
}
