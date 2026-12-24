package workflow

import (
	"path"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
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
func (c *compilation) generateInterpolationAndTemplateStep(engines engineBinding, expressionMappings []*ExpressionMapping, data *WorkflowData, hasRuntimeImports bool) *WorkflowStep {
	// Check if we need interpolation
	hasExpressions := len(expressionMappings) > 0

	// Check if we need template rendering
	hasTemplatePattern := strings.Contains(data.Prompt.MarkdownContent+"\n"+data.Prompt.PromptMarkdown, "{{#if ")
	hasGitHubContext := hasGitHubTool(data.Tools)
	hasInlineSubAgents := inlineSubAgentPattern.MatchString(data.Prompt.MarkdownContent + "\n" + data.Prompt.PromptMarkdown)
	// hasRuntimeImports is true when the compiled prompt contains {{#runtime-import}} macros that
	// must be resolved by interpolate_prompt.cjs. The compiler always emits a self-import macro in
	// non-inline mode, so this is true even when the markdown source contains no explicit macros.
	hasTemplates := hasTemplatePattern || hasGitHubContext || hasInlineSubAgents || hasRuntimeImports || systemPromptMode(data.WorkflowPolicy.Features) != ""

	// Skip if neither interpolation nor template rendering is needed
	if !hasExpressions && !hasTemplates {
		templateLog.Print("No interpolation or template rendering needed, skipping step generation")
		return nil
	}

	templateLog.Printf("Generating interpolation and template step: expressions=%d, hasPattern=%v, hasGitHubContext=%v, hasInlineSubAgents=%v, hasRuntimeImports=%v",
		len(expressionMappings), hasTemplatePattern, hasGitHubContext, hasInlineSubAgents, hasRuntimeImports)

	step := &WorkflowStep{Name: "Interpolate variables and render templates", Uses: c.getCachedActionPin("actions/github-script")}
	env := map[string]string{"GH_AW_PROMPT": constants.AwPromptsFileExpr}
	if systemPromptMode(data.WorkflowPolicy.Features) != "" {
		env["GH_AW_SYSTEM_PROMPT_MODE"] = "${{ steps.create-system-prompt.outputs.mode }}"
		env["GH_AW_SYSTEM_PROMPT_OPT_IN"] = "true"
	}
	if data.Engine != nil && data.Engine.ID != "" {
		env["GH_AW_ENGINE_ID"] = data.Engine.ID
	}
	engineID := resolveActivationEngineID(data)
	baseDir := engines.engineConfigBaseDir(engineID)
	env["GH_AW_SUB_AGENT_DIR"] = path.Join(baseDir, "agents")
	env["GH_AW_SUB_AGENT_EXT"] = parser.GetEngineSubAgentExt(engines.engineRuntimeID(engineID))
	env["GH_AW_SKILL_DIR"] = path.Join(baseDir, "skills")
	env["GH_AW_SKILL_EXT"] = engineInlineSkillExt(engines.engineRuntimeID(engineID))
	for _, mapping := range expressionMappings {
		if _, exists := env[mapping.EnvVar]; !exists {
			env[mapping.EnvVar] = mapping.environmentValue()
		}
	}
	step.Env = env
	script := "const { setupGlobals } = require('" + SetupActionDestination + "/setup_globals.cjs');\n" +
		"setupGlobals(core, github, context, exec, io, getOctokit);\n" +
		"const { main } = require('" + SetupActionDestination + "/interpolate_prompt.cjs');\n"
	options := promptInterpolationOptions(expressionMappings)
	if systemPromptMode(data.WorkflowPolicy.Features) != "" {
		if options != "" {
			options += ", "
		}
		options += "systemPromptOptIn: process.env.GH_AW_SYSTEM_PROMPT_OPT_IN === 'true'"
	}
	if options != "" {
		script += "await main({ " + options + " });\n"
	} else {
		script += "await main();\n"
	}
	step.With = map[string]any{"script": script}
	return step
}
