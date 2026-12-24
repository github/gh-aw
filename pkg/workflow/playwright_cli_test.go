//go:build !integration

package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/runtimes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratePlaywrightCLIInstallSteps_DefaultVersionUsesCooldown(t *testing.T) {
	steps := buildPlaywrightAgentSteps(&PlaywrightToolConfig{Mode: "cli"}, playwrightInstallOptions{cooldownEnabled: true})

	require.Len(t, steps, 3, "expected npm, browser, and skills install steps")

	installStep := renderedSharedStep(steps[0])
	assert.Contains(t, installStep, "npm install -g @playwright/cli@"+string(constants.DefaultPlaywrightCLIVersion))
	assert.Contains(t, installStep, "NPM_CONFIG_MIN_RELEASE_AGE: \"3\"")
	assert.Contains(t, installStep, "timeout-minutes: 10")

	browserStep := renderedSharedStep(steps[1])
	assert.Contains(t, browserStep, `bash "${RUNNER_TEMP}/gh-aw/actions/install_playwright_browsers.sh" chromium`)
	assert.Contains(t, browserStep, "PLAYWRIGHT_BROWSERS_PATH: ${{ runner.temp }}/gh-aw/playwright-browsers")
	assert.Contains(t, browserStep, "timeout-minutes: 10")

	skillsStep := renderedSharedStep(steps[2])
	assert.Contains(t, skillsStep, "playwright-cli install --skills")
	assert.Contains(t, skillsStep, "PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD: \"1\"")
	assert.Contains(t, skillsStep, "PLAYWRIGHT_BROWSERS_PATH: ${{ runner.temp }}/gh-aw/playwright-browsers")
}

func TestPlaywrightCLIInstallUsesBuilderOptions(t *testing.T) {
	for _, tt := range []struct {
		name     string
		cooldown *bool
		command  string
	}{
		{name: "default cooldown"},
		{name: "runtime disables cooldown", cooldown: new(false)},
		{name: "custom command needs Node", command: "copilot"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := &WorkflowData{
				Engine: &EngineConfig{ID: "copilot", Command: tt.command},
				Tools:  NewTools(map[string]any{"playwright": nil}),
			}
			if tt.cooldown != nil {
				data.Runtimes = runtimes.Resolved{Merged: map[string]runtimes.Entry{"node": {Cooldown: tt.cooldown}}}
			}

			var yaml strings.Builder
			builder := NewCompiler()
			result := new(agentResult)
			_, err := builder.standaloneSteps().generateEngineInstallAndPreAgentSteps(result, new(appTokenOrigins), builder.standaloneSteps().builderInputs(), &yaml, data, nil, nil, false, nil)
			require.NoError(t, err)
			before, install, found := strings.Cut(assembledAgentSteps(t, yaml.String(), result), "- name: Install Playwright CLI\n")
			require.True(t, found, "expected Playwright CLI install step")
			install, _, _ = strings.Cut(install, "\n      - name:")
			if tt.cooldown == nil {
				assert.Contains(t, install, "NPM_CONFIG_MIN_RELEASE_AGE: \"3\"")
			} else {
				assert.NotContains(t, install, "NPM_CONFIG_MIN_RELEASE_AGE")
			}
			if tt.command != "" {
				assert.Contains(t, before, "- name: Setup Node.js\n", "a custom engine command needs Node setup before Playwright")
			}
		})
	}
}

func TestGeneratePlaywrightCLIInstallSteps_ModeOmitted(t *testing.T) {
	tools := NewTools(map[string]any{"playwright": nil})
	steps := buildPlaywrightAgentSteps(tools.Playwright, playwrightInstallOptions{})

	require.Len(t, steps, 3)
	assert.Contains(t, renderedSharedStep(steps[0]), "@playwright/cli@"+string(constants.DefaultPlaywrightCLIVersion))
}

func TestGeneratePlaywrightCLIInstallSteps_SelectedBrowsers(t *testing.T) {
	tools := NewTools(map[string]any{"playwright": map[string]any{
		"browsers": []any{"chrome", "Firefox", "webkit", "chrome-for-testing", "chrome"},
	}})
	steps := buildPlaywrightAgentSteps(tools.Playwright, playwrightInstallOptions{})

	assert.Contains(t, renderedSharedStep(steps[1]), `install_playwright_browsers.sh" chromium firefox webkit`)
}
