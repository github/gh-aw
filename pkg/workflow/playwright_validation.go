// This file provides playwright tool validation for agentic workflows.
//
// # Playwright Mode Validation
//
// validatePlaywrightMode rejects the removed MCP mode. Playwright uses CLI mode
// when mode is omitted or set to cli.
//
// # Migration
//
// To migrate from MCP mode to the built-in CLI integration:
//
//  1. Remove `mode: mcp` from your playwright tool configuration:
//
//     tools:
//       playwright:
//
//  2. Update prompts to use `playwright-cli <command>` via bash instead of
//     MCP browser tool calls. For example:
//     - Old: use browser_navigate MCP tool
//     - New: run `playwright-cli goto <url>` in bash
//
//  3. Use `localhost` directly when accessing local servers — playwright-cli
//     runs on the runner host, not in a separate Docker container.

package workflow

import (
	"errors"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
)

var playwrightBrowserInstallPattern = regexp.MustCompile(`(?im)(?:^|&&|\|\||;)[ \t]*(?:(?:npx|npm[ \t]+(?:exec|x)|pnpm[ \t]+(?:exec|dlx)|yarn(?:[ \t]+(?:exec|dlx))?|bunx)[ \t]+(?:(?:--yes|--no-install|--)[ \t]+)*)?playwright(?:@[^\s;&|]+)?[ \t]+install(?:[ \t]|$)`)

// validatePlaywrightMode validates that Playwright mode is static and rejects
// the removed built-in MCP integration.
func (c *resolver) validatePlaywrightMode(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}

	config := workflowData.EffectiveTools().Playwright
	if config == nil {
		return nil
	}
	mode := config.Mode
	if conditions.HasExpressionMarker(mode) {
		return NewValidationError(
			"tools.playwright.mode",
			mode,
			"mode must be a literal value; expressions are not allowed",
			"Remove mode because the built-in Playwright integration is CLI-only",
		)
	}
	if strings.EqualFold(mode, "mcp") {
		return NewValidationError(
			"tools.playwright.mode",
			mode,
			"built-in Playwright MCP support has been removed",
			"Remove `mode: mcp`, then update prompts to run `playwright-cli <command>` from bash. If MCP is still required, configure Playwright explicitly under `mcp-servers`. See https://github.com/github/gh-aw/blob/main/docs/src/content/docs/reference/playwright.md",
		)
	}
	if config.BrowserListError != nil {
		return playwrightValidationError(config.BrowserListError)
	}
	if config.Browsers != nil && len(config.Browsers) == 0 {
		return NewValidationError(
			"tools.playwright.browsers",
			"[]",
			"at least one browser is required",
			"Omit browsers to use the default Chromium browser",
		)
	}
	for _, browser := range config.Browsers {
		if toolconfig.NormalizePlaywrightBrowser(browser) == "" {
			return playwrightValidationError(toolconfig.InvalidPlaywrightBrowser(browser))
		}
	}
	return nil
}

func playwrightValidationError(err error) error {
	var ve validationerror.ValidationError
	if errors.As(err, &ve) {
		return NewValidationError(ve.ValidationField(), ve.ValidationValue(), ve.ValidationReason(), ve.ValidationSuggestion())
	}
	return err
}

func (c *compilation) emitPlaywrightBrowserInstallWarning(workflowData *WorkflowData, markdownPath string) error {
	if workflowData == nil || !hasPlaywrightTool(workflowData.Tools) {
		return nil
	}
	steps, err := workflowData.AgentJobSteps()
	if err != nil {
		return err
	}
	for _, step := range steps {
		run, _ := step.Fields["run"].(string)
		if playwrightBrowserInstallPattern.MatchString(run) {
			c.settings.emitCountedWarning(formatCompilerMessage(markdownPath, "warning",
				"custom steps install Playwright browser engines. Remove those installation commands and use `tools.playwright.browsers` instead; the compiler provisions the selected browsers before the agent starts."))
			break
		}
	}
	return nil
}
