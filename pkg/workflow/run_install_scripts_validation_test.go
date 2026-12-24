//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
)

func TestGenerateNpmInstallSteps_IgnoreScriptsByDefault(t *testing.T) {
	steps := GenerateNpmInstallSteps(
		"@anthropic-ai/claude-code",
		"latest",
		"Install Claude Code CLI",
		"claude",
		NPMInstallOptions{
			IncludeNodeSetup:  false,
			RunInstallScripts: false,
			CooldownEnabled:   true,
		},
	)

	require.Len(t, steps, 1, "Expected 1 install step")
	installStep := strings.Join(steps[0], "\n")

	assert.Contains(t, installStep, "NPM_CONFIG_IGNORE_SCRIPTS: \"true\"", "Expected install scripts disabled by default")
	assert.Contains(t, installStep, "npm install -g @anthropic-ai/claude-code@latest")
	assert.Contains(t, installStep, "NPM_CONFIG_MIN_RELEASE_AGE: \"3\"")
}

func TestGenerateNpmInstallSteps_RunInstallScriptsEnabled(t *testing.T) {
	steps := GenerateNpmInstallSteps(
		"@anthropic-ai/claude-code",
		"latest",
		"Install Claude Code CLI",
		"claude",
		NPMInstallOptions{
			IncludeNodeSetup:  false,
			RunInstallScripts: true,
			CooldownEnabled:   true,
		},
	)

	require.Len(t, steps, 1, "Expected 1 install step")
	installStep := strings.Join(steps[0], "\n")

	assert.NotContains(t, installStep, "--ignore-scripts", "Expected no --ignore-scripts flag when runInstallScripts=true")
	assert.NotContains(t, installStep, "NPM_CONFIG_IGNORE_SCRIPTS")
	assert.Contains(t, installStep, "npm install -g @anthropic-ai/claude-code@latest")
	assert.Contains(t, installStep, "NPM_CONFIG_MIN_RELEASE_AGE: \"3\"")
}

func TestGenerateNpmInstallStepsWithScope_LocalInstall(t *testing.T) {
	steps := GenerateNpmInstallStepsWithScope(
		"@tobilu/qmd",
		"2.0.1",
		"Install qmd",
		"qmd",
		NPMInstallOptions{
			IncludeNodeSetup:  false,
			IsGlobal:          false,
			RunInstallScripts: false,
			CooldownEnabled:   false,
		},
	)

	require.Len(t, steps, 1, "Expected 1 install step")
	installStep := strings.Join(steps[0], "\n")

	assert.Contains(t, installStep, "--ignore-scripts", "Expected --ignore-scripts flag")
	assert.NotContains(t, installStep, " -g ", "Expected local install (no -g flag)")
	assert.NotContains(t, installStep, "NPM_CONFIG_MIN_RELEASE_AGE", "Cooldown env should be omitted when disabled")
}

func TestGenerateNpmInstallSteps_GlobalScriptProtection(t *testing.T) {
	for _, version := range []string{"1.2.3", "latest", "${{ inputs.version }}"} {
		for _, cooldown := range []bool{false, true} {
			t.Run(version+map[bool]string{false: "/no-cooldown", true: "/cooldown"}[cooldown], func(t *testing.T) {
				steps := GenerateNpmInstallSteps("example-cli", version, "Install", "example", NPMInstallOptions{
					CooldownEnabled: cooldown,
				})
				require.Len(t, steps, 1)
				step := strings.Join(steps[0], "\n")
				assert.Contains(t, step, "NPM_CONFIG_IGNORE_SCRIPTS: \"true\"")
				assert.NotContains(t, step, "--ignore-scripts")
				if conditions.ExpressionPattern.MatchString(version) {
					assert.Contains(t, step, `npm install -g example-cli@"${ENGINE_VERSION}"`)
					assert.Contains(t, step, "ENGINE_VERSION: "+version)
				} else {
					assert.Contains(t, step, "run: npm install -g example-cli@"+version)
				}
				if cooldown {
					assert.Contains(t, step, "NPM_CONFIG_MIN_RELEASE_AGE: \"3\"")
				} else {
					assert.NotContains(t, step, "NPM_CONFIG_MIN_RELEASE_AGE")
				}
			})
		}
	}
}

func TestValidateRunInstallScripts_Warning(t *testing.T) {
	c := &Compiler{resolver: resolver{operation: operation{buildSettings: buildSettings{strictMode: false}}}}
	c.ResetWarningCount()

	workflowData := &WorkflowData{Runtimes: runtimes.Resolved{RunInstallScripts: true}}
	err := validateRunInstallScripts(&c.report, c.effectiveStrictMode(), workflowData.Runtimes.RunInstallScripts)

	require.NoError(t, err, "Should not return error in non-strict mode")
	assert.Equal(t, 1, c.BatchReport().WarningCount, "Should increment warning count")
}

func TestValidateRunInstallScripts_StrictModeError(t *testing.T) {
	c := &Compiler{resolver: resolver{operation: operation{buildSettings: buildSettings{strictMode: true}}}}

	workflowData := &WorkflowData{Runtimes: runtimes.Resolved{RunInstallScripts: true}}
	err := validateRunInstallScripts(&c.report, c.effectiveStrictMode(), workflowData.Runtimes.RunInstallScripts)

	require.Error(t, err, "Should return error in strict mode")
	require.ErrorContains(t, err, "strict mode", "Error should mention strict mode")
	require.ErrorContains(t, err, "supply chain", "Error should mention supply chain risk")
}

func TestValidateRunInstallScripts_NotSet(t *testing.T) {
	c := &Compiler{resolver: resolver{operation: operation{buildSettings: buildSettings{strictMode: false}}}}
	c.ResetWarningCount()

	workflowData := &WorkflowData{}
	err := validateRunInstallScripts(&c.report, c.effectiveStrictMode(), workflowData.Runtimes.RunInstallScripts)

	require.NoError(t, err, "Should not return error when run-install-scripts is not set")
	assert.Equal(t, 0, c.BatchReport().WarningCount, "Should not increment warning count")
}

func TestFrontmatterConfig_RunInstallScripts_TopLevel_Ignored(t *testing.T) {
	// Top-level run-install-scripts is no longer a supported field; it must be set
	// under runtimes.node instead. Unknown top-level keys are silently ignored by
	// the JSON unmarshaler, so parsing should succeed without populating any
	// run-install-scripts flag on the config itself.
	frontmatter := map[string]any{
		"run-install-scripts": true,
		"engine":              "claude",
	}

	config, err := ParseFrontmatterConfig(frontmatter)
	require.NoError(t, err, "Should parse frontmatter without error")
	require.NotNil(t, config, "Config should not be nil")
}
