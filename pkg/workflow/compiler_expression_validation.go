package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/console"
)

// validateExpressions checks expression safety and runtime-import file references
// embedded in the workflow's markdown content. It is the first validator called in
// validateWorkflowData and guards against unsafe GitHub Actions expressions.
func (c *Compiler) validateExpressions(workflowData *WorkflowData, markdownPath string) error {
	if envMap := parseEnvYAMLSection(workflowData.Env); len(envMap) > 0 {
		if err := validateTopLevelEnvExpressions(envMap); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}

	// Check for secrets serialization expressions FIRST — before the general allowlist —
	// to provide a specific, actionable error/warning message.
	// In strict mode this returns an error that stops further validation.
	// In non-strict mode it emits a warning and continues.
	expressionData := *workflowData
	expressionData.MarkdownContent += "\n" + workflowData.PromptMarkdown
	if err := c.validateSecretsSerializationExpressions(&expressionData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Validate expression safety - check that all GitHub Actions expressions are in the allowed list.
	// In non-strict mode, ${{ toJSON(secrets) }} occurrences were already warned about above;
	// neutralize them so the allowlist does not re-surface them as errors.
	markdownForAllowlist := removeXMLComments(expressionData.MarkdownContent)
	if !c.effectiveStrictMode(workflowData.RawFrontmatter) {
		markdownForAllowlist = neutralizeSecretsSerializationExpressions(markdownForAllowlist)
	}
	if err := validateExpressionSafety(markdownForAllowlist); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Validate expressions in runtime-import files at compile time
	runtimeImportValidationSeed := runtimeImportValidationMarkdown(workflowData)
	if strings.Contains(runtimeImportValidationSeed, "{{#runtime-import") || strings.Contains(runtimeImportValidationSeed, "{{#import") {
		workflowLog.Printf("Validating runtime-import files")
		workspaceDir := resolveWorkspaceRoot(markdownPath)
		subAgentWarnings, err := validateRuntimeImportFiles(runtimeImportValidationSeed, workspaceDir)
		// Emit best-effort sub-agent frontmatter warnings through the normal warning path
		// so they are counted and consistently formatted with all other warnings.
		for _, w := range subAgentWarnings {
			expressionValidationLog.Printf("%s", w)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(w))
			c.IncrementWarningCount()
		}
		if err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}

	if err := validatePromptSecretBindings(workflowData, c.collectRuntimeImportMarkdownForPromptExpressions(workflowData)); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	// Warn when the prompt explicitly references /tmp/ or /tmp/gh-aw/ directly instead
	// of the recommended /tmp/gh-aw/agent/ subtree.
	c.validatePromptTmpPaths(workflowData, markdownPath)

	// Detect agent-job step outputs referenced in the prompt. The prompt is rendered
	// in the activation job; agent-job steps run later and their outputs are not
	// available at prompt-creation time.
	if err := validateStepsOutputsNotInPrompt(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	return nil
}

func runtimeImportValidationMarkdown(workflowData *WorkflowData) string {
	if workflowData == nil {
		return ""
	}

	var seed strings.Builder
	seed.WriteString(workflowData.MarkdownContent)
	if workflowData.PromptMarkdown != "" {
		seed.WriteByte('\n')
		seed.WriteString(workflowData.PromptMarkdown)
	}
	if workflowData.MainWorkflowMarkdown != "" {
		seed.WriteByte('\n')
		seed.WriteString(workflowData.MainWorkflowMarkdown)
	}
	for _, importPath := range workflowData.ImportPaths {
		seed.WriteString("\n{{#runtime-import ")
		seed.WriteString(filepath.ToSlash(importPath))
		seed.WriteString("}}")
	}
	for _, entry := range workflowData.PromptImports {
		if entry.ImportPath == "" {
			continue
		}
		seed.WriteString("\n{{#runtime-import ")
		seed.WriteString(filepath.ToSlash(entry.ImportPath))
		seed.WriteString("}}")
	}
	return seed.String()
}

// tmpNeedle is the literal prefix to scan for in prompt content.
const tmpNeedle = "/tmp/"

// tmpSafePrefix is the /tmp subtree managed by the gh-aw framework.
// All paths under /tmp/gh-aw/ are considered safe (agent output, cache-memory,
// repo-memory, comment-memory, aw-mcp, mcp-scripts, etc.).
const tmpSafePrefix = "/tmp/gh-aw/"

// warnPromptTmpPaths returns a non-empty advisory message when content contains
// /tmp/ references that are not under /tmp/gh-aw/.
// Returns an empty string when no problematic patterns are found.
func warnPromptTmpPaths(content string) string {
	if !strings.Contains(content, tmpNeedle) {
		return ""
	}
	// Walk every /tmp/ occurrence; warn as soon as one is not under /tmp/gh-aw/.
	rest := content
	for {
		pos := strings.Index(rest, tmpNeedle)
		if pos < 0 {
			break
		}
		segment := rest[pos:]
		if !strings.HasPrefix(segment, tmpSafePrefix) {
			return "Prompt references /tmp/ directly. " +
				"Use /tmp/gh-aw/agent/ as the root for all temporary files " +
				"generated by the agent — its contents are uploaded as a run artifact."
		}
		rest = rest[pos+len(tmpNeedle):]
	}
	return ""
}

// validatePromptTmpPaths emits an advisory warning when the workflow markdown body
// references /tmp/ or /tmp/gh-aw/ instead of the recommended /tmp/gh-aw/agent/ root.
func (c *Compiler) validatePromptTmpPaths(workflowData *WorkflowData, markdownPath string) {
	if msg := warnPromptTmpPaths(workflowData.MarkdownContent); msg != "" {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", msg))
		c.IncrementWarningCount()
	}
}
