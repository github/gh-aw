//go:build !integration

package workflow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
	"github.com/github/gh-aw/pkg/workflow/shelltext"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSanitizeRunStepExpressionsAdjacentSuffixes(t *testing.T) {
	t.Parallel()
	const expression = "${{ github.event.issue.title }}"
	const name = "GH_AW_GITHUB_EVENT_ISSUE_TITLE"
	const value = "$(printf evaluated) title"
	for _, suffix := range []string{"_suffix", "lower", "UPPER", "123", "", "-suffix", ".suffix"} {
		for _, mode := range []string{"command", "heredoc"} {
			t.Run(suffix+"/"+mode, func(t *testing.T) {
				t.Parallel()
				run := "set -u\nprintf '%s\\n' \"" + expression + suffix + "|" + expression + "\"\n"
				if mode == "heredoc" {
					run = "set -u\ncat <<EOF\n# " + expression + suffix + "|" + expression + "\nEOF\n"
				}
				step, warnings, changed := sanitizeRunStepExpressions(map[string]any{"run": run})
				require.True(t, changed)
				require.Len(t, warnings, 1)
				assert.Equal(t, expression, step["env"].(map[string]any)[name])
				reference := "$" + name
				if suffix == "_suffix" || suffix == "lower" || suffix == "UPPER" || suffix == "123" {
					reference = "${" + name + "}"
				}
				assert.Equal(t, strings.ReplaceAll(strings.ReplaceAll(run, expression+suffix+"|", reference+suffix+"|"), expression, "$"+name), step["run"])
				command := exec.Command("bash", "-c", step["run"].(string))
				command.Env = []string{"PATH=" + os.Getenv("PATH"), name + "=" + value}
				output, err := command.CombinedOutput()
				require.NoError(t, err, "%s", output)
				expected := value + suffix + "|" + value + "\n"
				if mode == "heredoc" {
					expected = "# " + expected
				}
				assert.Equal(t, expected, string(output))
			})
		}
	}
}

func TestSanitizeRunStepExpressionsQuotesUnquotedWords(t *testing.T) {
	t.Parallel()
	const name = "GH_AW_INPUTS_VALUE"
	const value = "one  two *"
	tests := []struct {
		name     string
		run      string
		expected string
		output   string
	}{
		{"bare argument", `printf '[%s]' ${{ inputs.value }}`, `printf '[%s]' "$` + name + `"`, "[" + value + "]"},
		{"path component", `printf '[%s]' dir/${{ inputs.value }}/x`, `printf '[%s]' dir/"$` + name + `"/x`, "[dir/" + value + "/x]"},
		{"double quoted unchanged", `printf '[%s]' "${{ inputs.value }}"`, `printf '[%s]' "$` + name + `"`, "[" + value + "]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			step, _, changed := sanitizeRunStepExpressions(map[string]any{"run": tt.run})
			require.True(t, changed)
			assert.Equal(t, tt.expected, step["run"])
			command := exec.Command("bash", "-c", step["run"].(string))
			command.Env = []string{"PATH=" + os.Getenv("PATH"), name + "=" + value}
			command.Dir = t.TempDir()
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			assert.Equal(t, tt.output, string(output))
		})
	}
}

func TestSanitizeRunStepExpressionsShellContexts(t *testing.T) {
	t.Parallel()
	const ref = "$GH_AW_INPUTS_VALUE"
	tests := []struct {
		name, run, expected, value, output string
	}{
		{"arithmetic command substitution", `n=$(( $(set -- ${{ inputs.value }}; printf '%s' "$#") )); echo "$n"`, `n=$(( $(set -- "` + ref + `"; printf '%s' "$#") )); echo "$n"`, "one two", "1\n"},
		{"adjacent variable", `printf '[%s]' $SRC${{ inputs.value }}`, `printf '[%s]' $SRC"` + ref + `"`, "one two *", "[prefix-one two *]"},
		{"escaped", `printf '[%s]' \${{ inputs.value }}`, `printf '[%s]' \` + ref, "one two", "[" + ref + "]"},
		{"even backslashes", `printf '[%s]' \\${{ inputs.value }}`, `printf '[%s]' \\"` + ref + `"`, "one two", `[\one two]`},
		{"heredoc delimiter", "cat <<${{ inputs.value }}\n$HOME\n${{ inputs.value }}\n", "cat <<" + ref + "\n$HOME\n" + ref + "\n", "unused", "/test-home\n"},
		{"heredoc command substitution", "cat <<EOF\n$(printf '[%s]' ${{ inputs.value }})\nEOF\n", "cat <<EOF\n$(printf '[%s]' \"" + ref + "\")\nEOF\n", "one two", "[one two]\n"},
		{"regex", `[[ v12 =~ ${{ inputs.value }} ]] && echo matched`, `[[ v12 =~ ` + ref + ` ]] && echo matched`, `^v[0-9]+$`, "matched\n"},
		{"test glob", `[[ v12 == ${{ inputs.value }} ]] && echo matched`, `[[ v12 == ` + ref + ` ]] && echo matched`, `v*`, "matched\n"},
		{"test negative glob", `[[ v12 != ${{ inputs.value }} ]] || echo matched`, `[[ v12 != ` + ref + ` ]] || echo matched`, `v*`, "matched\n"},
		{"case glob", `case v12 in ${{ inputs.value }}) echo matched;; esac`, `case v12 in ` + ref + `) echo matched;; esac`, `v*`, "matched\n"},
		{"parameter prefix pattern", `v=abc; echo "${v#${{ inputs.value }}}"`, `v=abc; echo "${v#` + ref + `}"`, `a*`, "bc\n"},
		{"parameter replacement pattern", `v=abc; echo "${v/${{ inputs.value }}/X}"`, `v=abc; echo "${v/` + ref + `/X}"`, `a*`, "X\n"},
		{"case command substitution", `case "one two" in $(printf '%s' ${{ inputs.value }})) echo matched;; esac`, `case "one two" in $(printf '%s' "` + ref + `")) echo matched;; esac`, "one two", "matched\n"},
		{"case process substitution", `case 1 in $(cat <(set -- ${{ inputs.value }}; printf '%s' "$#"))) echo matched;; esac`, `case 1 in $(cat <(set -- "` + ref + `"; printf '%s' "$#"))) echo matched;; esac`, "one two", "matched\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			step, _, changed := sanitizeRunStepExpressions(map[string]any{"run": tt.run})
			require.True(t, changed)
			assert.Equal(t, tt.expected, step["run"])
			command := exec.Command("bash", "-c", step["run"].(string))
			command.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=/test-home", "SRC=prefix-", "GH_AW_INPUTS_VALUE=" + tt.value}
			command.Dir = t.TempDir()
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			assert.Equal(t, tt.output, string(output))
		})
	}
}

func TestSanitizeRunStepExpressionsMultipleBareWords(t *testing.T) {
	t.Parallel()
	step, _, changed := sanitizeRunStepExpressions(map[string]any{"run": `printf '[%s]' ${{ inputs.a }} ${{ inputs.b }}`})
	require.True(t, changed)
	assert.Equal(t, `printf '[%s]' "$GH_AW_INPUTS_A" "$GH_AW_INPUTS_B"`, step["run"])
}

func TestSanitizeRunStepExpressionsPowerShellSpellingUnchanged(t *testing.T) {
	t.Parallel()
	for _, shell := range []string{"pwsh", "powershell", "PwSh"} {
		t.Run(shell, func(t *testing.T) {
			step, _, changed := sanitizeRunStepExpressions(map[string]any{
				"shell": shell,
				"run":   `Write-Output "${{ github.event.issue.title }}_suffix"`,
			})
			require.True(t, changed)
			assert.Equal(t, `Write-Output "$GH_AW_GITHUB_EVENT_ISSUE_TITLE_suffix"`, step["run"])
		})
	}
}

func TestSanitizeRunStepExpressions(t *testing.T) {
	tests := []struct {
		name            string
		step            map[string]any
		expectChanged   bool
		expectRunHas    []string
		expectRunNotHas []string
		expectEnvKeys   []string
		expectEnvVals   map[string]string
		expectWarnings  int
	}{
		{
			name: "no expressions - not changed",
			step: map[string]any{
				"name": "Safe step",
				"run":  "echo hello",
			},
			expectChanged: false,
		},
		{
			name: "single expression extracted",
			step: map[string]any{
				"name": "Print title",
				"run":  `echo "${{ github.event.issue.title }}"`,
			},
			expectChanged:   true,
			expectRunHas:    []string{"$GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectEnvVals: map[string]string{
				"GH_AW_GITHUB_EVENT_ISSUE_TITLE": "${{ github.event.issue.title }}",
			},
			expectWarnings: 1,
		},
		{
			name: "multiple distinct expressions extracted",
			step: map[string]any{
				"name": "Multi expr",
				"run":  "echo \"${{ github.event.issue.title }}\" && echo \"${{ github.event.issue.number }}\"",
			},
			expectChanged:   true,
			expectRunHas:    []string{"$GH_AW_GITHUB_EVENT_ISSUE_TITLE", "$GH_AW_GITHUB_EVENT_ISSUE_NUMBER"},
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE", "GH_AW_GITHUB_EVENT_ISSUE_NUMBER"},
			expectWarnings:  2,
		},
		{
			name: "duplicate expression appears only once in env",
			step: map[string]any{
				"run": `echo "${{ github.event.issue.title }}" && echo "${{ github.event.issue.title }}"`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectWarnings:  1,
		},
		{
			name: "existing env keys preserved",
			step: map[string]any{
				"name": "With env",
				"run":  `echo "${{ github.event.issue.title }}"`,
				"env": map[string]any{
					"EXISTING": "value",
				},
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"EXISTING", "GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectEnvVals: map[string]string{
				"EXISTING":                       "value",
				"GH_AW_GITHUB_EVENT_ISSUE_TITLE": "${{ github.event.issue.title }}",
			},
			expectWarnings: 1,
		},
		{
			name: "expression in quoted heredoc left for validation",
			step: map[string]any{
				"name": "Heredoc step",
				"run": `cat > /tmp/out.txt << 'EOF'
${{ github.event.issue.title }}
EOF`,
			},
			// Rewriting a quoted heredoc would change its literal output. The expression
			// remains for the template-injection validator to reject.
			expectChanged: false,
		},
		{
			name: "expression in bash comment extracted",
			step: map[string]any{
				"run": strings.Join([]string{
					`set -euo pipefail`,
					`# docs: ${{ github.event.issue.title }}`,
					`echo "ok"`,
				}, "\n"),
			},
			expectChanged:   true,
			expectRunHas:    []string{"# docs: $GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectWarnings:  1,
		},
		{
			name: "same comment and command expression is extracted once",
			step: map[string]any{
				"run": strings.Join([]string{
					`# docs: ${{ github.event.issue.title }}`,
					`echo "${{ github.event.issue.title }}"`,
				}, "\n"),
			},
			expectChanged:   true,
			expectRunHas:    []string{"# docs: $GH_AW_GITHUB_EVENT_ISSUE_TITLE", `echo "$GH_AW_GITHUB_EVENT_ISSUE_TITLE"`},
			expectRunNotHas: []string{"${{ github.event.issue.title }}"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectWarnings:  1,
		},
		{
			name: "steps outputs expression extracted",
			step: map[string]any{
				"run": `bash script.sh "${{ steps.build.outputs.artifact }}"`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_STEPS_BUILD_OUTPUTS_ARTIFACT"},
			expectWarnings:  1,
		},
		{
			name: "inputs expression extracted",
			step: map[string]any{
				"run": `echo "${{ inputs.my_param }}"`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_INPUTS_MY_PARAM"},
			expectWarnings:  1,
		},
		{
			name: "safe context expressions (non-user-controlled) are still extracted",
			step: map[string]any{
				"run": `echo "${{ github.sha }}"`,
			},
			// github.sha is safe but we extract all expressions from run: for
			// consistency and defence-in-depth.
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_SHA"},
			expectWarnings:  1,
		},
		{
			name: "no run field - not changed",
			step: map[string]any{
				"uses": "actions/checkout@v4",
			},
			expectChanged: false,
		},
		{
			name: "non-string run field - not changed",
			step: map[string]any{
				"run": 42,
			},
			expectChanged: false,
		},
		{
			name: "warning includes step name",
			step: map[string]any{
				"name": "My Step",
				"run":  `echo "${{ github.event.issue.title }}"`,
			},
			expectChanged:  true,
			expectWarnings: 1,
		},
		{
			name: "expression in expanding heredoc is extracted",
			step: map[string]any{
				"run": strings.Join([]string{
					`cat <<EOF`,
					`${{ github.event.issue.body }}`,
					`EOF`,
				}, "\n"),
			},
			expectChanged: true,
			expectRunHas: []string{
				"$GH_AW_GITHUB_EVENT_ISSUE_BODY",
			},
			expectRunNotHas: []string{"${{"},
			expectEnvKeys: []string{
				"GH_AW_GITHUB_EVENT_ISSUE_BODY",
			},
			expectEnvVals: map[string]string{
				"GH_AW_GITHUB_EVENT_ISSUE_BODY": "${{ github.event.issue.body }}",
			},
			expectWarnings: 1,
		},
		{
			name: "warning omits name when step has no name",
			step: map[string]any{
				"run": `echo "${{ github.event.issue.title }}"`,
			},
			expectChanged:  true,
			expectWarnings: 1,
		},
		{
			name: "pull request body expression extracted",
			step: map[string]any{
				"name": "PR body",
				"run":  `echo "${{ github.event.pull_request.body }}"`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_PULL_REQUEST_BODY"},
			expectEnvVals: map[string]string{
				"GH_AW_GITHUB_EVENT_PULL_REQUEST_BODY": "${{ github.event.pull_request.body }}",
			},
			expectWarnings: 1,
		},
		{
			name: "comment body expression extracted",
			step: map[string]any{
				"run": `echo "${{ github.event.comment.body }}"`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_COMMENT_BODY"},
			expectWarnings:  1,
		},
		{
			name: "expression with extra whitespace in expression",
			step: map[string]any{
				"run": `echo "${{   github.event.issue.title   }}"`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectWarnings:  1,
		},
		{
			name: "complex expression uses hash-based env var name",
			step: map[string]any{
				"run": `echo "${{ github.event.issue.title || 'default' }}"`,
			},
			// Complex expressions (with operators) fall back to SHA256-hash-based names.
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectWarnings:  1,
		},
		{
			name: "mixed heredoc and non-heredoc expressions",
			step: map[string]any{
				"run": strings.Join([]string{
					// Non-heredoc: should be extracted
					`echo "${{ github.event.issue.title }}"`,
					// Heredoc: should NOT be extracted
					`cat > /tmp/cfg.json << 'EOF'`,
					`{"body": "${{ github.event.issue.body }}"}`,
					`EOF`,
					// Another non-heredoc after the heredoc: should be extracted
					`echo "${{ github.event.issue.number }}"`,
				}, "\n"),
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{ github.event.issue.title }}", "${{ github.event.issue.number }}"},
			// Body appears only inside heredoc so is NOT extracted.
			// Title and number appear outside heredoc so ARE extracted.
			expectEnvKeys:  []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE", "GH_AW_GITHUB_EVENT_ISSUE_NUMBER"},
			expectWarnings: 2,
		},
		{
			name: "injection attempt pattern is still extracted safely",
			step: map[string]any{
				// Attacker-controlled title that could break out of quotes
				"name": "Process",
				"run":  `echo "Processing: ${{ github.event.issue.title }}"`,
			},
			// The expression is extracted to env, so the attacker value never
			// reaches the shell interpreter directly.
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys:   []string{"GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
			expectWarnings:  1,
		},
		{
			name: "empty run string - not changed",
			step: map[string]any{
				"run": "",
			},
			expectChanged: false,
		},
		{
			name: "run string with no expression marker - not changed",
			step: map[string]any{
				"run": "echo ${MY_VAR}",
			},
			expectChanged: false,
		},
		{
			name: "three expressions in single command",
			step: map[string]any{
				"run": `curl -d '{"title":"${{ github.event.issue.title }}","body":"${{ github.event.issue.body }}","num":${{ github.event.issue.number }}}' https://example.com`,
			},
			expectChanged:   true,
			expectRunNotHas: []string{"${{"},
			expectEnvKeys: []string{
				"GH_AW_GITHUB_EVENT_ISSUE_TITLE",
				"GH_AW_GITHUB_EVENT_ISSUE_BODY",
				"GH_AW_GITHUB_EVENT_ISSUE_NUMBER",
			},
			expectWarnings: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, warnings, changed := sanitizeRunStepExpressions(tt.step)

			assert.Equal(t, tt.expectChanged, changed, "changed flag mismatch")

			if !tt.expectChanged {
				// When unchanged the original map should be returned as-is.
				assert.Equal(t, tt.step, result, "unchanged step should equal input")
				assert.Empty(t, warnings, "no warnings expected for unchanged step")
				return
			}

			// Verify run: field changes.
			runVal, ok := result["run"].(string)
			require.True(t, ok, "run field should be a string")

			for _, want := range tt.expectRunHas {
				assert.Contains(t, runVal, want, "run field should contain %q", want)
			}
			for _, notWant := range tt.expectRunNotHas {
				assert.NotContains(t, runVal, notWant, "run field should not contain %q", notWant)
			}

			// Verify env: block.
			if len(tt.expectEnvKeys) > 0 || len(tt.expectEnvVals) > 0 {
				envMap, ok := result["env"].(map[string]any)
				require.True(t, ok, "env field should be a map")

				for _, key := range tt.expectEnvKeys {
					assert.Contains(t, envMap, key, "env should contain key %q", key)
				}
				for key, val := range tt.expectEnvVals {
					assert.Equal(t, val, envMap[key], "env[%q] value mismatch", key)
				}
			}

			// Verify warning count.
			assert.Len(t, warnings, tt.expectWarnings, "warning count mismatch")

			// Verify that warnings contain the injection-related text.
			for _, w := range warnings {
				assert.Contains(t, w, "shell injection", "warning should mention shell injection")
			}

			// Verify that the step name appears in warnings when present.
			if name, hasName := tt.step["name"].(string); hasName && len(warnings) > 0 {
				assert.Contains(t, warnings[0], name, "warning should mention step name")
			}
		})
	}
}

// TestSanitizeRunStepExpressionsOriginalNotMutated verifies that sanitizeRunStepExpressions
// does not modify the input step map.
func TestSanitizeRunStepExpressionsOriginalNotMutated(t *testing.T) {
	original := map[string]any{
		"name": "My step",
		"run":  `echo "${{ github.event.issue.title }}"`,
	}
	originalRun := original["run"].(string)

	_, _, changed := sanitizeRunStepExpressions(original)
	require.True(t, changed, "expected change")

	assert.Equal(t, originalRun, original["run"], "input run field must not be mutated")
	_, hasEnv := original["env"]
	assert.False(t, hasEnv, "input map must not gain an env field")
}

// TestSanitizeRunStepExpressionsExistingEnvNotMutated verifies that the caller's existing
// env: map is not modified when expressions are extracted.
func TestSanitizeRunStepExpressionsExistingEnvNotMutated(t *testing.T) {
	existingEnv := map[string]any{"MY_KEY": "my_value"}
	original := map[string]any{
		"run": `echo "${{ github.event.issue.title }}"`,
		"env": existingEnv,
	}

	_, _, changed := sanitizeRunStepExpressions(original)
	require.True(t, changed, "expected change")

	// The original env map must not have been modified.
	assert.Len(t, existingEnv, 1, "original env map must not gain extra keys")
	assert.Equal(t, "my_value", existingEnv["MY_KEY"], "original env map must not be modified")
}

// TestSanitizeRunStepExpressionsEnvVarNameGeneration checks env var name generation for
// known expression patterns.
func TestSanitizeRunStepExpressionsEnvVarNameGeneration(t *testing.T) {
	cases := []struct {
		expression string
		wantVarRef string // expected $VAR in the run: script
		wantEnvKey string
	}{
		{"${{ github.event.issue.title }}", "$GH_AW_GITHUB_EVENT_ISSUE_TITLE", "GH_AW_GITHUB_EVENT_ISSUE_TITLE"},
		{"${{ github.event.pull_request.number }}", "$GH_AW_GITHUB_EVENT_PULL_REQUEST_NUMBER", "GH_AW_GITHUB_EVENT_PULL_REQUEST_NUMBER"},
		{"${{ inputs.my_value }}", "$GH_AW_INPUTS_MY_VALUE", "GH_AW_INPUTS_MY_VALUE"},
		{"${{ steps.setup.outputs.path }}", "$GH_AW_STEPS_SETUP_OUTPUTS_PATH", "GH_AW_STEPS_SETUP_OUTPUTS_PATH"},
	}

	for _, c := range cases {
		t.Run(c.expression, func(t *testing.T) {
			step := map[string]any{"run": `echo "` + c.expression + `"`}
			result, _, changed := sanitizeRunStepExpressions(step)

			require.True(t, changed, "should have changed")
			assert.Contains(t, result["run"].(string), c.wantVarRef, "run field should reference env var")

			envMap, ok := result["env"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, c.expression, envMap[c.wantEnvKey], "env var value should be original expression")
		})
	}
}

// TestSanitizeRunStepExpressions_ComplexExpressionHashName verifies that complex
// expressions (containing operators or function calls) fall back to a hash-based
// GH_AW_EXPR_... variable name instead of a pretty dot-separated name.
func TestSanitizeRunStepExpressions_ComplexExpressionHashName(t *testing.T) {
	step := map[string]any{
		"run": `echo "${{ github.event.issue.title || 'no title' }}"`,
	}
	result, warnings, changed := sanitizeRunStepExpressions(step)

	require.True(t, changed)
	runVal := result["run"].(string)
	assert.NotContains(t, runVal, "${{", "run field should have no inline expressions")
	assert.Len(t, warnings, 1)

	envMap, ok := result["env"].(map[string]any)
	require.True(t, ok)

	// Hash-based names start with GH_AW_EXPR_
	foundHashVar := false
	for key := range envMap {
		if strings.HasPrefix(key, "GH_AW_EXPR_") {
			foundHashVar = true
			// The env var's value should be the original expression.
			assert.Equal(t, "${{ github.event.issue.title || 'no title' }}", envMap[key])
		}
	}
	assert.True(t, foundHashVar, "expected hash-based env var name for complex expression")
}

// TestSanitizeRunStepExpressions_MultilineRun verifies multiline run scripts are handled.
func TestSanitizeRunStepExpressions_MultilineRun(t *testing.T) {
	step := map[string]any{
		"name": "Multi-line",
		"run": strings.Join([]string{
			"echo \"Title: ${{ github.event.issue.title }}\"",
			"echo \"Body: ${{ github.event.issue.body }}\"",
			"echo done",
		}, "\n"),
	}

	result, warnings, changed := sanitizeRunStepExpressions(step)

	require.True(t, changed)
	runVal := result["run"].(string)
	assert.NotContains(t, runVal, "${{", "run field should have no inline expressions")
	assert.Contains(t, runVal, "$GH_AW_GITHUB_EVENT_ISSUE_TITLE")
	assert.Contains(t, runVal, "$GH_AW_GITHUB_EVENT_ISSUE_BODY")
	assert.Len(t, warnings, 2, "one warning per unique expression")

	envMap := result["env"].(map[string]any)
	assert.Equal(t, "${{ github.event.issue.title }}", envMap["GH_AW_GITHUB_EVENT_ISSUE_TITLE"])
	assert.Equal(t, "${{ github.event.issue.body }}", envMap["GH_AW_GITHUB_EVENT_ISSUE_BODY"])
}

// TestSanitizeRunStepExpressions_SanitizedRunHasNoInlineExpressions is a broad
// property test: after sanitization the expandable portion of the run: field must
// contain no ${{ }} markers. Expressions in quoted heredocs are left for validation
// because replacing them would change their literal output.
func TestSanitizeRunStepExpressions_SanitizedRunHasNoInlineExpressions(t *testing.T) {
	scripts := []string{
		`echo "${{ github.event.issue.title }}"`,
		`curl -d "${{ github.event.issue.body }}" https://example.com`,
		`gh api repos/${{ github.repository }}/issues/${{ github.event.issue.number }} -f title="${{ github.event.issue.title }}"`,
	}

	for _, script := range scripts {
		t.Run(script[:min(40, len(script))], func(t *testing.T) {
			step := map[string]any{"run": script}
			result, _, changed := sanitizeRunStepExpressions(step)

			require.True(t, changed, "expected change for script containing expressions")
			// Only check the non-heredoc portion; heredoc content is intentionally left.
			sanitizedRun := result["run"].(string)
			scan, proven := shelltext.WithoutQuotedHeredocs(sanitizedRun)
			require.True(t, proven)
			assert.NotContains(t, scan, "${{",
				"non-heredoc portion of sanitized run field must not contain any ${{ }} markers")
		})
	}
}

func TestSanitizeRunStepExpressionsRejectsShellCodeEvaluation(t *testing.T) {
	tests := []struct {
		name string
		run  string
	}{
		{
			name: "eval",
			run:  `eval "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "bash -c",
			run:  `bash -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "sh -c",
			run:  `sh -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "shell via env",
			run:  `env bash -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "shell via env with options",
			run:  `env -u UNUSED bash -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "shell via xargs",
			run:  `xargs sh -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "dynamic shell command",
			run:  `$SHELL -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "assigned dynamic shell command",
			run:  `cmd=bash; "$cmd" -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "expression in command position",
			run:  `${{ inputs.shell }} -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "dynamic shell option",
			run:  `bash ${{ inputs.shell_option }} script.sh`,
		},
		{
			name: "dynamic env wrapper option",
			run:  `env ${{ vars.ENV_OPTIONS }} bash -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "shell reading a pipeline",
			run:  `printf '%s\n' "${{ github.event.issue.title }}" | bash`,
		},
		{
			name: "shell reading stdin",
			run:  `bash -s <<< "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "shell using stdin as script",
			run:  `printf '%s\n' "echo ${{ github.event.issue.title }}" | bash -`,
		},
		{
			name: "shell using stdin device as script",
			run:  `bash /dev/stdin <<< "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "shell reading heredoc",
			run:  "bash <<EOF\necho \"${{ github.event.issue.title }}\"\nEOF",
		},
		{
			name: "attached env split string",
			run:  `env --split-string="bash -c 'echo ${{ github.event.issue.title }}'"`,
		},
		{
			name: "short attached env split string",
			run:  `env -S"bash -c 'echo ${{ github.event.issue.title }}'"`,
		},
		{
			name: "escaped evaluator name",
			run:  `\eval "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "escaped shell code option",
			run:  `bash -\c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "dollar quoted evaluator name",
			run:  `$'eval' "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "python code string",
			run:  `python -c "print('${{ github.event.issue.title }}')"`,
		},
		{
			name: "python code from stdin",
			run:  `printf '%s\n' "print('${{ github.event.issue.title }}')" | python -`,
		},
		{
			name: "python stdin device as script",
			run:  `python /dev/stdin <<< "print('${{ github.event.issue.title }}')"`,
		},
		{
			name: "deno code string",
			run:  `deno eval "console.log('${{ github.event.issue.title }}')"`,
		},
		{
			name: "deno code from stdin",
			run:  `printf '%s\n' "console.log('${{ github.event.issue.title }}')" | deno run -`,
		},
		{
			name: "powershell command string",
			run:  `pwsh -Command "Write-Output '${{ github.event.issue.title }}'"`,
		},
		{
			name: "find exec shell",
			run:  `find . -exec bash -c "echo ${{ github.event.issue.title }}" \;`,
		},
		{
			name: "container shell",
			run:  `docker run --rm image bash -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "container entrypoint shell",
			run:  `docker run --entrypoint=bash image -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "timeout wrapper shell",
			run:  `timeout 5 bash -c "echo ${{ github.event.issue.title }}"`,
		},
		{
			name: "trap action",
			run:  `trap "${{ github.event.issue.title }}" EXIT`,
		},
		{
			name: "trap action after option separator",
			run:  `trap -- "${{ github.event.issue.title }}" EXIT`,
		},
		{
			name: "source process substitution",
			run:  `source <(printf '%s\n' "${{ github.event.issue.title }}")`,
		},
		{
			name: "dot stdin script",
			run:  `. /dev/stdin <<< "${{ github.event.issue.title }}"`,
		},
		{
			name: "source redirected file descriptor",
			run:  `source /dev/fd/3 3<<< "echo ${{ github.event.issue.title }}"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step := map[string]any{"run": tt.run}
			before := map[string]any{"run": tt.run}
			result, warnings, changed := sanitizeRunStepExpressions(step)

			require.False(t, changed)
			require.Empty(t, warnings)
			assert.Equal(t, before, step)
			assert.Equal(t, step, result)
			_, hasEnv := result["env"]
			assert.False(t, hasEnv)
			workflow := map[string]any{
				"steps": []any{result},
			}
			require.Error(t, validateRunScriptExpressions(workflow, true))
		})
	}
}

func TestRunStepShellEvaluationRejectsAllowlistedExpressions(t *testing.T) {
	tests := []struct {
		name string
		run  string
	}{
		{name: "env", run: `eval "${{ env.VALUE }}"`},
		{name: "vars", run: `bash -c "echo ${{ vars.VALUE }}"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step := map[string]any{"run": tt.run}
			before := map[string]any{"run": tt.run}
			result, warnings, changed := sanitizeRunStepExpressions(step)
			require.False(t, changed)
			require.Empty(t, warnings)
			assert.Equal(t, before, step)
			assert.Equal(t, before, result)
			workflow := map[string]any{"steps": []any{result}}
			require.Error(t, validateRunScriptExpressions(workflow, true))
			require.Error(t, validateRunScriptTemplateInjection(workflow, true))
		})
	}
}

func TestRunStepShellEvaluationCompilationBoundary(t *testing.T) {
	for _, skipValidation := range []bool{false, true} {
		for _, field := range []string{"steps", "pre-steps", "post-steps", "on.steps", "jobs.custom.steps", "jobs.custom.setup-steps"} {
			t.Run(field+map[bool]string{false: "/validated", true: "/skip-validation"}[skipValidation], func(t *testing.T) {
				steps := "  - run: eval \"${{ env.VALUE }}\"\n"
				authored := "on: workflow_dispatch\n" + field + ":\n" + steps
				switch field {
				case "on.steps":
					authored = "on:\n  workflow_dispatch:\n  steps:\n  " + steps
				case "jobs.custom.steps", "jobs.custom.setup-steps":
					key := strings.TrimPrefix(field, "jobs.custom.")
					authored = "on: workflow_dispatch\njobs:\n  custom:\n    runs-on: ubuntu-latest\n    " + key + ":\n    " + steps
				}
				source := "---\nengine: copilot\npermissions:\n  contents: read\nnetwork:\n  allowed: [defaults]\n" + authored + "---\nTest.\n"
				path := filepath.Join(t.TempDir(), "test.md")
				require.NoError(t, os.WriteFile(path, []byte(source), 0600))
				compiler := NewFileCompiler(CompilerOptions{Validate: !(skipValidation)})
				err := compiler.CompileWorkflow(path)
				require.Error(t, err)
				assert.Contains(t, err.Error(), "CTR-006")
				assert.Contains(t, err.Error(), "${{ env.VALUE }}")
			})
		}
	}
}

func TestRunStepShellEvaluationImportedSteps(t *testing.T) {
	for _, field := range []string{"custom", "pre", "pre-agent", "post", "safe-outputs", "detection", "detection-post", "secret-masking"} {
		t.Run(field, func(t *testing.T) {
			data := &WorkflowData{}
			steps := "steps:\n  - run: bash -c \"${{ vars.VALUE }}\"\n"
			step := map[string]any{"run": `bash -c "${{ vars.VALUE }}"`}
			switch field {
			case "custom":
				data.Steps = testSteps(t, steps)
			case "pre":
				data.PreSteps = testSteps(t, steps)
			case "pre-agent":
				data.PreAgentSteps = testSteps(t, steps)
			case "post":
				data.PostSteps = testSteps(t, steps)
			case "safe-outputs":
				data.SafeOutputs = &SafeOutputsConfig{Steps: []any{step}}
			case "detection":
				data.SafeOutputs = &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{Steps: []any{step}}}
			case "detection-post":
				data.SafeOutputs = &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{PostSteps: []any{step}}}
			case "secret-masking":
				data.SecretMasking = secretmasking.Config{Steps: []map[string]any{step}}
			}
			require.ErrorContains(t, validateAuthoredShellCodeEvaluation(data), "shell code evaluation")
		})
	}
}

func TestSanitizeRunStepExpressionsAllowsDataAndScriptArguments(t *testing.T) {
	tests := []struct {
		name string
		run  string
	}{
		{name: "wrapper data argument named eval", run: `env printf '%s\n' eval "${{ inputs.label }}"`},
		{name: "find exec data argument named eval", run: `find . -exec printf '%s\n' eval "${{ inputs.label }}" \;`},
		{name: "find dynamic path operand", run: `find "${{ inputs.directory }}" -type f -print`},
		{name: "script argument resembling shell option", run: `bash script.sh -c "${{ inputs.value }}"`},
		{name: "ordinary shell script", run: `bash script.sh "${{ inputs.value }}"`},
		{name: "piped script file", run: `printf '%s\n' "${{ inputs.value }}" | bash script.sh`},
		{name: "container option data argument", run: `docker run --env="VALUE=${{ inputs.value }}" image printf '%s' "$VALUE"`},
		{name: "dynamic env assignment", run: `env VALUE="${{ inputs.value }}" printf '%s\n' "$VALUE"`},
		{name: "source static script", run: `source script.sh; echo "${{ inputs.value }}"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, _, changed := sanitizeRunStepExpressions(map[string]any{"run": tt.run})
			require.True(t, changed)
			run, ok := result["run"].(string)
			require.True(t, ok)
			assert.NotContains(t, run, "${{")
			_, hasEnv := result["env"]
			assert.True(t, hasEnv)
			assert.NoError(t, validateRunScriptExpressions(map[string]any{
				"steps": []any{result},
			}, true))
		})
	}
}

// ---------------------------------------------------------------------------
// Keep the YAML corpus at the test boundary, including malformed fuzz inputs.
func sanitizeCustomStepsYAML(input string) (string, []string, error) {
	var doc struct {
		Steps stepList `yaml:"steps"`
	}
	if err := yaml.Unmarshal([]byte(input), &doc); err != nil {
		return input, nil, nil
	}
	steps, warnings := sanitizeCustomSteps(doc.Steps)
	if len(warnings) == 0 {
		return input, nil, nil
	}
	text, err := renderStepSection("steps", steps)
	if err != nil {
		return input, nil, err
	}
	return text, warnings, nil
}

// ---------------------------------------------------------------------------

func TestSanitizeCustomStepsYAML(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		expectChanged  bool
		expectWarnings int
		checkOutput    func(t *testing.T, out string)
		expectErrNil   bool
	}{
		{
			name: "no expressions - returned unchanged",
			input: `steps:
  - name: Safe
    run: echo hello`,
			expectChanged:  false,
			expectWarnings: 0,
			expectErrNil:   true,
		},
		{
			name: "single step with expression sanitized",
			input: `steps:
  - name: Print title
    run: echo "${{ github.event.issue.title }}"`,
			expectChanged:  true,
			expectWarnings: 1,
			expectErrNil:   true,
			checkOutput: func(t *testing.T, out string) {
				t.Helper()
				// The env var key should appear in the output YAML (in the env: block).
				assert.Contains(t, out, "GH_AW_GITHUB_EVENT_ISSUE_TITLE", "env var key should appear in output")
				// The run: line should reference the env var, not the raw expression.
				assert.Contains(t, out, "$GH_AW_GITHUB_EVENT_ISSUE_TITLE", "run field should reference env var")
			},
		},
		{
			name: "multiple steps - only unsafe ones are modified",
			input: `steps:
  - name: Safe
    run: echo hello
  - name: Unsafe
    run: echo "${{ github.event.issue.title }}"
  - name: Also safe
    uses: actions/checkout@v4`,
			expectChanged:  true,
			expectWarnings: 1,
			expectErrNil:   true,
			checkOutput: func(t *testing.T, out string) {
				t.Helper()
				assert.Contains(t, out, "GH_AW_GITHUB_EVENT_ISSUE_TITLE", "env var key should appear for unsafe step")
				assert.Contains(t, out, "$GH_AW_GITHUB_EVENT_ISSUE_TITLE", "run field should reference env var")
				assert.Contains(t, out, "echo hello", "safe step should be unchanged")
				assert.Contains(t, out, "actions/checkout", "uses step should be unchanged")
			},
		},
		{
			name: "multiple expressions across multiple steps",
			input: `steps:
  - name: Step A
    run: echo "${{ github.event.issue.title }}"
  - name: Step B
    run: bash script.sh "${{ github.event.pull_request.body }}"`,
			expectChanged:  true,
			expectWarnings: 2,
			expectErrNil:   true,
			checkOutput: func(t *testing.T, out string) {
				t.Helper()
				assert.Contains(t, out, "GH_AW_GITHUB_EVENT_ISSUE_TITLE", "issue title env var should appear")
				assert.Contains(t, out, "GH_AW_GITHUB_EVENT_PULL_REQUEST_BODY", "PR body env var should appear")
				assert.Contains(t, out, "$GH_AW_GITHUB_EVENT_ISSUE_TITLE", "run should reference issue title env var")
				assert.Contains(t, out, "$GH_AW_GITHUB_EVENT_PULL_REQUEST_BODY", "run should reference PR body env var")
			},
		},
		{
			name:           "empty string - returned unchanged",
			input:          "",
			expectChanged:  false,
			expectWarnings: 0,
			expectErrNil:   true,
		},
		{
			name:           "malformed YAML - returned unchanged without error",
			input:          "steps:\n  - run: ${{ unclosed",
			expectChanged:  false,
			expectWarnings: 0,
			expectErrNil:   true,
		},
		{
			name: "steps with no run field - not changed",
			input: `steps:
  - name: Checkout
    uses: actions/checkout@v4
  - name: Setup Node
    uses: actions/setup-node@v4
    with:
      node-version: '24'`,
			expectChanged:  false,
			expectWarnings: 0,
			expectErrNil:   true,
		},
		{
			name: "expression already in env not double-extracted",
			input: `steps:
  - name: Safe already
    env:
      TITLE: ${{ github.event.issue.title }}
    run: echo "$TITLE"`,
			// No ${{ }} in the run: field, so nothing to extract.
			expectChanged:  false,
			expectWarnings: 0,
			expectErrNil:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, warnings, err := sanitizeCustomStepsYAML(tt.input)

			if tt.expectErrNil {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}

			assert.Len(t, warnings, tt.expectWarnings, "warning count mismatch")

			if !tt.expectChanged {
				assert.Equal(t, tt.input, out, "output should equal input when no change expected")
			} else {
				assert.NotEqual(t, tt.input, out, "output should differ from input when changed")
			}

			if tt.checkOutput != nil && out != tt.input {
				tt.checkOutput(t, out)
			}
		})
	}
}

// TestSanitizeCustomStepsYAML_WarningsDescribeExtraction checks that warning messages
// identify the expression and env var.
func TestSanitizeCustomStepsYAML_WarningsDescribeExtraction(t *testing.T) {
	input := `steps:
  - name: My Step
    run: echo "${{ github.event.issue.title }}"`

	_, warnings, err := sanitizeCustomStepsYAML(input)
	require.NoError(t, err)
	require.Len(t, warnings, 1)

	w := warnings[0]
	assert.Contains(t, w, "github.event.issue.title", "warning should name the expression")
	assert.Contains(t, w, "GH_AW_GITHUB_EVENT_ISSUE_TITLE", "warning should name the env var")
	assert.Contains(t, w, "shell injection", "warning should mention shell injection")
	assert.Contains(t, w, "My Step", "warning should include step name")
}

// ---------------------------------------------------------------------------
// Collision handling tests
// ---------------------------------------------------------------------------

// TestSanitizeRunStepExpressions_CollisionReusesSameValue verifies that when the
// existing env: block already binds the generated key to the same expression,
// the sanitizer reuses it without emitting a new env var entry.
func TestSanitizeRunStepExpressions_CollisionReusesSameValue(t *testing.T) {
	step := map[string]any{
		"run": `echo "${{ github.event.issue.title }}"`,
		"env": map[string]any{
			// Pre-populated with the same expression the sanitizer would generate.
			"GH_AW_GITHUB_EVENT_ISSUE_TITLE": "${{ github.event.issue.title }}",
		},
	}
	result, warnings, changed := sanitizeRunStepExpressions(step)

	require.True(t, changed, "expected change (run: still had the expression)")
	envMap, ok := result["env"].(map[string]any)
	require.True(t, ok)

	// Exactly one key — the pre-existing one — should be in the env block.
	assert.Len(t, envMap, 1, "no extra env key should be added when same value already present")
	assert.Equal(t, "${{ github.event.issue.title }}", envMap["GH_AW_GITHUB_EVENT_ISSUE_TITLE"])
	// One warning is still emitted because the run: script was modified.
	assert.Len(t, warnings, 1)
}

// TestSanitizeRunStepExpressions_CollisionDifferentValueGetsAlternateName verifies that
// when the existing env: block already binds the generated key name to a *different* value,
// the sanitizer picks an alternate name (GH_AW_..._2) rather than silently overwriting.
func TestSanitizeRunStepExpressions_CollisionDifferentValueGetsAlternateName(t *testing.T) {
	step := map[string]any{
		"run": `echo "${{ github.event.issue.title }}"`,
		"env": map[string]any{
			// Pre-populated with the SAME key but a completely different value.
			"GH_AW_GITHUB_EVENT_ISSUE_TITLE": "something-else",
		},
	}
	result, warnings, changed := sanitizeRunStepExpressions(step)

	require.True(t, changed, "expected change")
	envMap, ok := result["env"].(map[string]any)
	require.True(t, ok)

	// The original value must not be overwritten.
	assert.Equal(t, "something-else", envMap["GH_AW_GITHUB_EVENT_ISSUE_TITLE"],
		"existing env var value must not be overwritten")

	// An alternate name must have been allocated.
	assert.Equal(t, "${{ github.event.issue.title }}", envMap["GH_AW_GITHUB_EVENT_ISSUE_TITLE_2"],
		"collision must be resolved with _2 suffix")

	// The run: script must reference the alternate name.
	runVal := result["run"].(string)
	assert.Contains(t, runVal, "$GH_AW_GITHUB_EVENT_ISSUE_TITLE_2",
		"run field must reference the alternate env var name")
	assert.NotContains(t, runVal, "${{",
		"run field must not contain inline expressions after sanitization")

	assert.Len(t, warnings, 1)
}

// ---------------------------------------------------------------------------
// Quoted-heredoc replacement tests
// ---------------------------------------------------------------------------

// TestSanitizeRunStepExpressions_ExpressionInQuotedHeredocNotReplaced verifies that
// when the same expression appears both outside a quoted heredoc (trigger extraction)
// and inside a quoted heredoc, the replacement inside the heredoc is skipped.
// The expression outside is replaced; the heredoc body is preserved verbatim.
func TestSanitizeRunStepExpressions_ExpressionInQuotedHeredocNotReplaced(t *testing.T) {
	// Title appears BOTH outside (echo line) AND inside the quoted heredoc.
	script := strings.Join([]string{
		`echo "${{ github.event.issue.title }}"`,
		`cat > /tmp/cfg.json << 'EOF'`,
		`{"title": "${{ github.event.issue.title }}"}`,
		`EOF`,
	}, "\n")

	step := map[string]any{"run": script}
	result, warnings, changed := sanitizeRunStepExpressions(step)

	require.True(t, changed, "expression outside heredoc should trigger extraction")
	runVal := result["run"].(string)

	// The non-heredoc echo line should use the env var reference.
	assert.Contains(t, runVal, "$GH_AW_GITHUB_EVENT_ISSUE_TITLE",
		"echo line should reference env var")

	// The quoted heredoc body remains unchanged so its literal output semantics
	// are preserved; the compiler's expression guardrail rejects the remaining
	// unsafe expression.
	assert.Contains(t, runVal, `${{ github.event.issue.title }}`,
		"expression inside quoted heredoc must be preserved verbatim")

	assert.Len(t, warnings, 1)
	assert.Error(t, validateRunScriptExpressions(map[string]any{"steps": []any{result}}, true))
}

func TestShellSafeReferenceDropsQuoteBreakingCharacters(t *testing.T) {
	assert.Equal(t, "$GH_AW_VALUE_1", shellSafeReference("$GH_AW_VALUE_1"))
	assert.Equal(t, "$GH_AW_X", shellSafeReference(`$GH_AW_X"'`))
}
