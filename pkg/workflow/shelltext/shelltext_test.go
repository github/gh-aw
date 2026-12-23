//go:build !integration

package shelltext

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpressionOffsets(t *testing.T) {
	const expression = "${{ format('é', github.actor) }}"
	const script = "echo " + expression + "\r\n# ${{ incomplete"
	masked := maskShellActionsExpressions(script)
	assert.Equal(t, "echo "+strings.Repeat("a", len(expression))+"\r\n# ${{ incomplete", string(masked))
	assert.Equal(t, []string{expression, "${{ incomplete"}, Expressions(script))
}

func TestUnquotedExpressionStartsParseFailure(t *testing.T) {
	assert.Empty(t, UnquotedExpressionStarts("echo ${{ inputs.value }}\nif"))
}

func TestNestedBoundaries(t *testing.T) {
	const script = "# old\ncat <<OUT\n$(cat <<'IN'\nold\nIN\n)\nold\nOUT\n"
	replace := func(s string) string { return strings.ReplaceAll(s, "old", "new") }
	edited, err := TransformExecutable(script, replace)
	require.NoError(t, err)
	assert.Equal(t, "# old\ncat <<OUT\n$(cat <<'IN'\nold\nIN\n)\nnew\nOUT\n", edited)
	assert.Equal(t, "# new\n"+edited[len("# old\n"):], TransformOutsideQuoted(script, replace))
}

func TestUncertainBoundariesPreventPartialEdit(t *testing.T) {
	const script = "echo private\ncat <<'END'\nunfinished"
	edited, err := TransformExecutable(script, func(s string) string {
		t.Fatal("transform called before boundaries were proven")
		return s
	})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "private")
	assert.NotContains(t, err.Error(), "unfinished")
	assert.Equal(t, script, edited)
}

func TestHeredocParserFailureDoesNotLogScript(t *testing.T) {
	const secret = "sensitive_delimiter_7498"
	const child = "GH_AW_TEST_HEREDOC_LOG_CHILD"
	if os.Getenv(child) == "1" {
		_, parsed := regions("cat <<'"+secret+"'\nunterminated", false)
		require.False(t, parsed)
		return
	}
	command := exec.Command(os.Args[0], "-test.run=^TestHeredocParserFailureDoesNotLogScript$")
	command.Env = append(command.Environ(), child+"=1", "DEBUG=workflow:template_injection_validation", "DEBUG_COLORS=0")
	output, err := command.CombinedOutput()
	require.NoError(t, err)
	assert.Contains(t, string(output), "Cannot identify safe heredoc regions; scanning entire script")
	assert.NotContains(t, string(output), secret)
	assert.NotContains(t, string(output), "unterminated")
}

func TestHeredocDelimiterSemanticsMatchBash(t *testing.T) {
	tests := []struct {
		name, script, output string
	}{
		{"prefix quote", "cat <<'E'OF\nliteral\\\nEOF\nprintf later", "literal\\\nlater"},
		{"continued unquoted delimiter", "cat <<EO\\\nF\n$(printf expanded)\nEOF", "expanded\n"},
		{"ANSI quoted escaped delimiter", "cat <<$'E\\x4fF'\nliteral\nEOF\nprintf later", "literal\nlater"},
		{"double quoted escaped delimiter", "cat <<\"E\\$OF\"\nliteral\nE$OF\nprintf later", "literal\nlater"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, err := exec.Command("bash", "-c", tt.script).CombinedOutput()
			require.NoError(t, err)
			assert.Equal(t, tt.output, string(output))
		})
	}
}

func TestTransformExecutableComments(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name: "full line comment preserved",
			input: strings.Join([]string{
				`# docs: ${{ secrets.* }}`,
				`echo "ok"`,
			}, "\n"),
			expected: strings.Join([]string{
				`# docs: ${{ secrets.* }}`,
				`ECHO "OK"`,
			}, "\n"),
		},
		{
			name:     "trailing comment preserved",
			input:    `echo "ok" # docs: ${{ github.token }}`,
			expected: `ECHO "OK" # docs: ${{ github.token }}`,
		},
		{
			name:     "hash in double quotes is preserved",
			input:    `echo "# docs: ${{ github.token }}"`,
			expected: `ECHO "# DOCS: ${{ GITHUB.TOKEN }}"`,
		},
		{
			name:     "escaped hash is preserved",
			input:    `echo \# ${{ github.token }}`,
			expected: `ECHO \# ${{ GITHUB.TOKEN }}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := TransformExecutable(tt.input, strings.ToUpper)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}
