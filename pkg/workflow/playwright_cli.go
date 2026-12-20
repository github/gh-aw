package workflow

// Package workflow provides support for Playwright CLI mode.
//
// # Playwright CLI Mode
//
// When tools.playwright is enabled, the compiler installs the @playwright/cli
// npm package. CLI is the only built-in Playwright integration.
// This is a token-efficient alternative for coding agents that prefer CLI-based
// workflows over MCP: CLI invocations avoid loading large tool schemas and verbose
// accessibility trees into the model context.
//
// See https://github.com/microsoft/playwright-cli for details.
//
// In CLI mode:
//   - @playwright/cli is installed via npm (global) before the agent runs.
//   - playwright-cli install --skills installs agent skill files so the coding
//     agent can discover and use the available playwright-cli commands.
//   - The agent uses `playwright-cli <command>` directly via bash.
//
// Example workflow frontmatter:
//
//	tools:
//	  playwright:

import (
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
)

var playwrightCLILog = logger.New("workflow:playwright_cli")

// playwrightBrowsersPath is the shared browser download location used by both the
// browser install step and the agent execution step. It must use the GitHub Actions
// ${{ runner.temp }} expression rather than the shell form ${RUNNER_TEMP}: values in
// an `env:` map are never shell-expanded, so the shell form would reach the install
// step as a literal relative path (a directory literally named "${RUNNER_TEMP}")
// while being expanded elsewhere, making install and launch disagree on the path.
const playwrightBrowsersPath = "${{ runner.temp }}/gh-aw/playwright-browsers"

// isPlaywrightCLIMode returns true when the built-in Playwright tool is enabled.
// The built-in integration is CLI-only, so all valid built-in configurations use
// this mode regardless of whether mode is omitted.
func isPlaywrightCLIMode(tools map[string]any) bool {
	playwrightTool, ok := tools["playwright"]
	if !ok || playwrightTool == false {
		return false
	}
	config := toolconfig.Playwright(playwrightTool)
	return config != nil
}

// The firewall uses key presence in the engine-visible projection, including a null value.
func extractPlaywrightDomains(tools map[string]any) firewallDomains {
	if _, present := tools["playwright"]; !present {
		return firewallDomains{}
	}
	domains := getEcosystemDomains("playwright")
	domainsLog.Printf("Detected Playwright tool, adding %d domains for browser downloads", len(domains))
	return domains
}

type playwrightInstallOptions struct {
	needsNodeSetup  bool
	cooldownEnabled bool
}

func buildPlaywrightAgentSteps(config *PlaywrightToolConfig, opts playwrightInstallOptions) agentStepSlots { //nolint:largefunc // Keeps Playwright setup steps in generated execution order.
	if config == nil {
		return agentStepSlots{}
	}

	playwrightCLILog.Print("Generating @playwright/cli install steps (CLI mode)")

	version := string(constants.DefaultPlaywrightCLIVersion)
	// Use version override from playwright config if provided
	if config.Version != "" {
		version = config.Version
		playwrightCLILog.Printf("Using playwright CLI version from config: %s", version)
	}

	steps := GenerateNpmInstallStepsWithScope(
		"@playwright/cli",
		version,
		"Install Playwright CLI",
		"playwright-cli",
		NPMInstallOptions{
			IncludeNodeSetup:  opts.needsNodeSetup,
			IsGlobal:          true,
			RunInstallScripts: true,
			CooldownEnabled:   opts.cooldownEnabled,
		},
	)
	for i := range steps {
		if len(steps[i]) > 0 && steps[i][0] == "      - name: Install Playwright CLI" {
			steps[i] = append(steps[i], "        timeout-minutes: 10")
			break
		}
	}

	browsers := []string{"chromium"}
	if len(config.Browsers) > 0 {
		browsers = make([]string, 0, len(config.Browsers))
		seen := make(map[string]struct{})
		for _, browser := range config.Browsers {
			normalized := toolconfig.NormalizePlaywrightBrowser(browser)
			if normalized != "" {
				if _, ok := seen[normalized]; ok {
					continue
				}
				browsers = append(browsers, normalized)
				seen[normalized] = struct{}{}
			}
		}
	}

	// Install the requested browser binaries before the agent starts. Browser downloads
	// are prohibited during agent execution.
	steps = append(steps,
		GitHubActionStep{
			"      - name: Install Playwright browsers",
			"        run: bash \"${RUNNER_TEMP}/gh-aw/actions/install_playwright_browsers.sh\" " + strings.Join(browsers, " "),
			"        env:",
			"          PLAYWRIGHT_BROWSERS_PATH: " + playwrightBrowsersPath,
			"        timeout-minutes: 10",
		},
	)

	// Install playwright-cli skills so the coding agent can discover available commands.
	// This step only installs skills; browser binaries are provisioned above.
	installSkillsStep := GitHubActionStep{
		"      - name: Install Playwright CLI skills",
		"        run: playwright-cli install --skills",
		"        env:",
		"          PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD: '1'",
		"          PLAYWRIGHT_BROWSERS_PATH: " + playwrightBrowsersPath,
		"        timeout-minutes: 10",
	}
	steps = append(steps, installSkillsStep)

	playwrightCLILog.Printf("Generated %d Playwright CLI install steps", len(steps))
	return agentStepSlots{afterPlugins: steps}
}
