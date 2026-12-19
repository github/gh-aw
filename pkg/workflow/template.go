package workflow

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var templateLog = logger.New("workflow:template")
var inlineSubAgentPattern = regexp.MustCompile("(?m)^##[ \t]+(?:agent|skill):[ \t]+`[a-z][a-z0-9_-]*`[ \t]*$")

// wrapExpressionsInTemplateConditionals transforms template conditionals by wrapping
// expressions in ${{ }}. For example:
// {{#if github.event.issue.number}} becomes {{#if ${{ github.event.issue.number }} }}
// {{#elseif github.actor}} becomes {{#elseif ${{ github.actor }} }}
func wrapExpressionsInTemplateConditionals(markdown string) string {
	templateLog.Print("Wrapping expressions in template conditionals")

	wrapTagExpr := func(re conditionalPattern, match, prefix string, codeExample bool) string {
		submatches := re.FindStringSubmatch(match)
		if len(submatches) < 2 {
			return match
		}

		expr := strings.TrimSpace(submatches[1]) //nolint:uncheckedsliceindex // The capture count is checked immediately above.

		// Empty expressions are treated as false and wrapped as such
		if expr == "" {
			templateLog.Print("Empty expression detected, wrapping as false")
			return prefix + "${{ false }} }}"
		}

		// Already wrapped in ${{ ... }} — return as-is
		if strings.HasPrefix(expr, "${{") {
			templateLog.Print("Expression already wrapped, skipping")
			return match
		}

		// Environment variable reference (starts with ${) — already evaluated
		if strings.HasPrefix(expr, "${") {
			templateLog.Print("Environment variable reference detected, skipping wrap")
			return match
		}

		// Placeholder reference (starts with __) — substituted at runtime
		if strings.HasPrefix(expr, "__") {
			templateLog.Print("Placeholder reference detected, skipping wrap")
			return match
		}
		if codeExample {
			if _, err := actionslanguageservice.ParseSyntax(applyContentTransformers(expr, defaultContentTransformers)); err != nil {
				return match
			}
		}

		templateLog.Printf("Wrapping expression: %s", expr)
		return prefix + "${{ " + expr + " }} }}"
	}

	// Process {{#if ...}} tags
	ifPattern := conditionalPattern{conditions.TemplateIfPattern}
	elseIfPattern := conditionalPattern{conditions.TemplateElseIfPattern}
	result := replaceConditionalTags(markdown, ifPattern, func(match string, codeExample bool) string {
		return wrapTagExpr(ifPattern, match, "{{#if ", codeExample)
	})

	// Process all elseif variant tags — normalise to canonical {{#elseif ...}} form after wrapping
	result = replaceConditionalTags(result, elseIfPattern, func(match string, codeExample bool) string {
		wrapped := wrapTagExpr(elseIfPattern, match, "{{#elseif ", codeExample)
		// If the original tag used a non-canonical form (else-if / else_if / without #),
		// the prefix replacement above already normalises it to {{#elseif ...}}.
		return wrapped
	})

	return result
}

// generateInterpolationAndTemplateStep generates a step that interpolates GitHub expression variables
// and renders template conditionals in the prompt file.
// This combines both variable interpolation and template filtering into a single step.
//
// Parameters:
//   - yaml: The string builder to write the YAML to
//   - expressionMappings: Array of ExpressionMapping containing the mappings between placeholders and GitHub expressions
//   - data: WorkflowData containing markdown content and parsed tools
//   - hasRuntimeImports: True when any prompt chunk contains a {{#runtime-import}} macro that must
//     be resolved by interpolate_prompt.cjs at runtime. Pass true whenever the compiled prompt
//     includes such macros (always the case in non-inline compilation mode).
//
// The generated step:
//   - Uses actions/github-script action
//   - Sets GH_AW_PROMPT environment variable to the prompt file path
//   - Sets GH_AW_EXPR_* environment variables with the actual GitHub expressions (${{ ... }})
//   - Runs interpolate_prompt.cjs script to replace placeholders and render template conditionals
func (c *compilation) generateInterpolationAndTemplateStep(engines engineBinding, yaml *strings.Builder, expressionMappings []*ExpressionMapping, data *WorkflowData, hasRuntimeImports bool) {
	// Check if we need interpolation
	hasExpressions := len(expressionMappings) > 0

	// Check if we need template rendering
	hasTemplatePattern := strings.Contains(data.Prompt.MarkdownContent+"\n"+data.Prompt.PromptMarkdown, "{{#if ")
	hasGitHubContext := hasGitHubTool(data.Tools)
	hasInlineSubAgents := inlineSubAgentPattern.MatchString(data.Prompt.MarkdownContent + "\n" + data.Prompt.PromptMarkdown)
	// hasRuntimeImports is true when the compiled prompt contains {{#runtime-import}} macros that
	// must be resolved by interpolate_prompt.cjs. The compiler always emits a self-import macro in
	// non-inline mode, so this is true even when the markdown source contains no explicit macros.
	hasTemplates := hasTemplatePattern || hasGitHubContext || hasInlineSubAgents || hasRuntimeImports || systemPromptMode(data) != ""

	// Skip if neither interpolation nor template rendering is needed
	if !hasExpressions && !hasTemplates {
		templateLog.Print("No interpolation or template rendering needed, skipping step generation")
		return
	}

	templateLog.Printf("Generating interpolation and template step: expressions=%d, hasPattern=%v, hasGitHubContext=%v, hasInlineSubAgents=%v, hasRuntimeImports=%v",
		len(expressionMappings), hasTemplatePattern, hasGitHubContext, hasInlineSubAgents, hasRuntimeImports)

	yaml.WriteString("      - name: Interpolate variables and render templates\n")
	fmt.Fprintf(yaml, "        uses: %s\n", c.getCachedActionPin("actions/github-script", data)) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	yaml.WriteString("        env:\n")
	fmt.Fprintf(yaml, "          GH_AW_PROMPT: %s\n", constants.AwPromptsFileExpr) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	if systemPromptMode(data) != "" {
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_MODE", "${{ steps.create-system-prompt.outputs.mode }}")
		writeYAMLEnv(yaml, "          ", "GH_AW_SYSTEM_PROMPT_OPT_IN", "true")
	}
	if data.Engine != nil && data.Engine.ID != "" {
		fmt.Fprintf(yaml, "          GH_AW_ENGINE_ID: \"%s\"\n", data.Engine.ID) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
	}
	engineID := resolveActivationEngineID(data)
	baseDir := engines.engineConfigBaseDir(engineID)
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_SUB_AGENT_DIR", path.Join(baseDir, "agents")))
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_SUB_AGENT_EXT", parser.GetEngineSubAgentExt(engines.engineRuntimeID(engineID))))
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_SKILL_DIR", path.Join(baseDir, "skills")))
	yaml.WriteString(formatYAMLEnv("          ", "GH_AW_SKILL_EXT", engineInlineSkillExt(engines.engineRuntimeID(engineID))))

	// Add environment variables for extracted expressions (deduplicated by EnvVar)
	seen := make(map[string]struct{})
	for _, mapping := range expressionMappings {
		if setutil.Contains(seen, mapping.EnvVar) {
			continue
		}
		seen[mapping.EnvVar] = struct{}{}

		writeYAMLEnv(yaml, "          ", mapping.EnvVar, mapping.environmentValue())
	}

	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")

	// Load interpolate_prompt script from external file
	// Use setup_globals helper to store GitHub Actions objects in global scope
	yaml.WriteString("            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/interpolate_prompt.cjs');\n")
	options := promptInterpolationOptions(expressionMappings)
	if systemPromptMode(data) != "" {
		if options != "" {
			options += ", "
		}
		options += "systemPromptOptIn: process.env.GH_AW_SYSTEM_PROMPT_OPT_IN === 'true'"
	}
	if options != "" {
		yaml.WriteString("            await main({ " + options + " });\n")
	} else {
		yaml.WriteString("            await main();\n")
	}
}
