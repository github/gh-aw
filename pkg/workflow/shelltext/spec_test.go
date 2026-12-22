//go:build !integration

package shelltext_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/shelltext"
)

// TestSpec_PublicAPI_TransformExecutable derives from the README contract that
// the CLI transforms executable text while preserving comments and literal bodies.
func TestSpec_PublicAPI_TransformExecutable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, source, expected string
	}{
		{
			name:     "executable command",
			source:   "echo spec_old\n",
			expected: "echo spec_new\n",
		},
		{
			name:     "whole line comment",
			source:   "# spec_old\necho spec_old\n",
			expected: "# spec_old\necho spec_new\n",
		},
		{
			name:     "trailing comment",
			source:   "echo spec_old # spec_old\n",
			expected: "echo spec_new # spec_old\n",
		},
		{
			name:     "single quoted heredoc",
			source:   "cat <<'SPEC'\nspec_old\nSPEC\necho spec_old\n",
			expected: "cat <<'SPEC'\nspec_old\nSPEC\necho spec_new\n",
		},
		{
			name:     "double quoted heredoc",
			source:   "cat <<\"SPEC\"\nspec_old\nSPEC\necho spec_old\n",
			expected: "cat <<\"SPEC\"\nspec_old\nSPEC\necho spec_new\n",
		},
		{
			name:     "quoted heredoc inside expanding heredoc",
			source:   "cat <<OUTER\n$(cat <<'INNER'\nspec_old\nINNER\n)\nOUTER\necho spec_old\n",
			expected: "cat <<OUTER\n$(cat <<'INNER'\nspec_old\nINNER\n)\nOUTER\necho spec_new\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := shelltext.TransformExecutable(tt.source, func(text string) string {
				return strings.ReplaceAll(text, "spec_old", "spec_new")
			})
			require.NoError(t, err, "the documented boundary contract should accept %s", tt.name)
			assert.Equal(t, tt.expected, got, "comments and quoted bodies must remain literal for %s", tt.name)
		})
	}
}

// TestSpec_DesignDecision_ExpressionOffsets derives from the README guarantee
// that masking Actions expressions preserves line breaks and source offsets.
// The observable transformation must still preserve subsequent literal text.
func TestSpec_DesignDecision_ExpressionOffsets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, source, expected string
	}{
		{
			name:     "expression before comment and quoted body",
			source:   "echo '${{ github.event.issue.title }}' spec_old\n# spec_old\ncat <<'SPEC'\n${{ github.event.issue.body }} spec_old\nSPEC\necho spec_old\n",
			expected: "echo '${{ github.event.issue.title }}' spec_new\n# spec_old\ncat <<'SPEC'\n${{ github.event.issue.body }} spec_old\nSPEC\necho spec_new\n",
		},
		{
			name:     "multiline expression",
			source:   "echo '${{\n github.event.issue.title\n}}' spec_old\n# spec_old\ncat <<'SPEC'\nspec_old\nSPEC\necho spec_old\n",
			expected: "echo '${{\n github.event.issue.title\n}}' spec_new\n# spec_old\ncat <<'SPEC'\nspec_old\nSPEC\necho spec_new\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := shelltext.TransformExecutable(tt.source, func(text string) string {
				return strings.ReplaceAll(text, "spec_old", "spec_new")
			})
			require.NoError(t, err, "Actions expressions must permit boundary parsing for %s", tt.name)
			assert.Equal(t, tt.expected, got, "source offsets and line breaks must remain correct for %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_TransformExecutable_UncertainBoundaries derives from the
// README contract that uncertain boundaries prevent edits and yield a value-free error.
func TestSpec_PublicAPI_TransformExecutable_UncertainBoundaries(t *testing.T) {
	t.Parallel()
	// SPEC_AMBIGUITY: The README does not enumerate uncertain constructs,
	// establish whether unclosed ordinary quotes qualify, or specify returned
	// text on error. An unterminated quoted heredoc leaves its literal body
	// boundary unresolved; assert only no emitted edits and a value-free error.
	tests := []struct {
		name, source string
	}{
		{name: "unclosed quoted heredoc", source: "cat <<'SPEC'\nspec_old_private_value\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := shelltext.TransformExecutable(tt.source, func(text string) string {
				return strings.ReplaceAll(text, "spec_old", "spec_new")
			})
			require.Error(t, err, "unclosed boundaries should prevent rewriting for %s", tt.name)
			assert.NotContains(t, got, "spec_new", "uncertain boundaries must not emit edits for %s", tt.name)
			assert.NotContains(t, err.Error(), "spec_old_private_value", "the error must omit source values for %s", tt.name)
		})
	}
}
