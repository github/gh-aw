package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var promptsLog = logger.New("workflow:prompts")

// prompts.go consolidates all prompt-related functions for agentic workflows.
// This file contains functions that generate workflow steps to append various
// contextual instructions to the agent's prompt file during execution.
//
// Prompts are organized by feature area:
// - Safe outputs: Instructions for using the safeoutputs CLI tool
// - Cache memory: Instructions for persistent cache folder access
// - Tool prompts: Instructions for specific tools (edit, playwright)
// - PR context: Instructions for pull request branch context

// ============================================================================
// Tool Prompts - Playwright
// ============================================================================

// hasPlaywrightTool checks if the playwright tool is enabled in the tools configuration
func hasPlaywrightTool(parsedTools *Tools) bool {
	if parsedTools == nil {
		promptsLog.Print("Checking for Playwright tool: no parsed tools provided")
		return false
	}
	hasPlaywright := parsedTools.Playwright != nil
	promptsLog.Printf("Playwright tool enabled: %v", hasPlaywright)
	return hasPlaywright
}

// ============================================================================
// PR Context Prompts
// ============================================================================

// hasCommentRelatedTriggers checks if the workflow has any comment-related event triggers
func (c *Compiler) hasCommentRelatedTriggers(data *WorkflowData) bool {
	promptsLog.Printf("Checking for comment-related triggers: command_count=%d, on=%s", len(data.Slices.Commands.Slash.Names), data.Triggers.YAML)

	// Check for command trigger (which expands to comment events)
	if data.Slices.Commands.Slash.Enabled() {
		promptsLog.Print("Found command trigger, enabling comment-related features")
		return true
	}

	if data.Triggers.YAML == "" {
		promptsLog.Print("No 'on' trigger defined")
		return false
	}

	// Check for comment-related event types in the "on" configuration
	commentEvents := []string{"issue_comment", "pull_request_review_comment", "pull_request_review"}
	for _, event := range commentEvents {
		if strings.Contains(data.Triggers.YAML, event) {
			promptsLog.Printf("Found comment-related event trigger: %s", event)
			return true
		}
	}

	promptsLog.Print("No comment-related triggers found")
	return false
}
