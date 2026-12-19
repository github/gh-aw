package workflow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var unifiedPromptLog = logger.New("workflow:unified_prompt_step")

// PromptSection represents a section of prompt text to be appended
type PromptSection struct {
	// Content is the actual prompt text or a reference to a file
	Content string
	// IsFile indicates if Content is a filename (true) or inline text (false)
	IsFile bool
	// ConditionEnvVar is an optional environment variable whose value must be "true"
	// for this section to be included by the JavaScript prompt renderer.
	ConditionEnvVar string
	// EnvVars contains environment variables needed for expressions in this section
	EnvVars map[string]string
}

// removeConsecutiveEmptyLines removes consecutive empty lines, keeping only one
func removeConsecutiveEmptyLines(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	var result []string
	lastWasEmpty := false

	for line := range strings.SplitSeq(content, "\n") {
		isEmpty := strings.TrimSpace(line) == ""

		if isEmpty {
			// Only add if the last line wasn't empty
			if !lastWasEmpty {
				result = append(result, line)
				lastWasEmpty = true
			}
			// Skip consecutive empty lines
		} else {
			result = append(result, line)
			lastWasEmpty = false
		}
	}

	return strings.Join(result, "\n")
}

// collectPromptSections keeps cross-feature policy and prompt order in one place.
func (c *compilerInputs) collectBoundPromptSections(catalog *EngineCatalog, data *WorkflowData) []PromptSection {
	var sections []PromptSection
	if !isFeatureEnabled(constants.DisableXPIAPromptFeatureFlag, data) {
		sections = append(sections, PromptSection{Content: xpiaPromptFile, IsFile: true})
	} else {
		unifiedPromptLog.Print("XPIA section disabled by feature flag")
	}
	sections = append(sections, PromptSection{Content: tempFolderPromptFile, IsFile: true})
	if len(data.Connectors.WebhookSubscriptions) > 0 {
		sections = append(sections, webhookPromptSection(webhookTriggerExpression(data)))
	}
	sections = append(sections, PromptSection{Content: markdownPromptFile, IsFile: true})
	if hasPlaywrightTool(data.Tools) {
		sections = append(sections, buildPlaywrightPromptSections(isFirewallEnabled(data))...)
	}
	if c.trialMode {
		unifiedPromptLog.Print("Adding trial mode section")
		sections = append(sections, buildTrialPromptSection(c.trialLogicalRepoSlug))
	}
	sections = append(sections, buildMemoryPromptSections(data.EffectiveTools().Memory)...)

	excluded := getMCPCLIExcludeFromAgentConfig(data)
	githubCLIOnly := slices.Contains(excluded, constants.GitHubMCPServerID.String())
	cliProxy := isGitHubCLIModeEnabled(data)
	safeOutputsEnabled := HasSafeOutputsEnabled(data.SafeOutputs)
	if safeOutputsEnabled || data.EffectiveTools().Memory.Comment != nil || data.EffectiveTools().Memory.Ledger.Enabled() {
		sections = append(sections, buildSafeOutputsPromptSections(c.diagnosticSink, data.SafeOutputs, safeOutputsPromptOptions{
			commentMemory: data.EffectiveTools().Memory.Comment,
			ledger:        data.EffectiveTools().Memory.Ledger,
			cliOnly: !engineSupportsMCPToolCalls(catalog, data) ||
				slices.Contains(excluded, constants.SafeOutputsMCPServerID.String()),
			githubCLI: githubCLIOnly || cliProxy,
		})...)
	}
	if section := buildMCPCLIPromptSection(data); section != nil {
		unifiedPromptLog.Print("Adding MCP CLI tools section")
		sections = append(sections, *section)
	}
	if section := buildConnectorPromptSection(data.Connectors.Resolved); section != nil {
		sections = append(sections, *section)
	}

	githubEnabled := hasGitHubTool(data.Tools)
	if githubEnabled {
		if section := buildGitHubContextSection(c.diagnosticSink, data.Checkout.Entries, c.effectiveTrial()); section != nil {
			unifiedPromptLog.Print("Adding GitHub context section")
			sections = append(sections, *section)
		}
	}
	if cliProxy || githubEnabled {
		sections = append(sections, buildGitHubToolSection(cliProxy, githubCLIOnly, safeOutputsEnabled))
	}
	if c.hasCommentRelatedTriggers(data) && c.shouldAddCheckoutStep(data) && data.Permissions.HasContentsReadAccess() {
		sections = append(sections, buildPRContextSections(data.SafeOutputs)...)
	}
	if unifiedPromptLog.Enabled() {
		for _, section := range sections {
			if section.IsFile {
				unifiedPromptLog.Printf("Adding prompt file section: %s", section.Content)
			}
		}
	}
	return sections
}

type safeOutputsPromptOptions struct {
	commentMemory *CommentMemoryConfig
	ledger        *LedgerToolConfig
	cliOnly       bool
	githubCLI     bool
}

func buildSafeOutputsPromptSections(sink diagnosticSink, config *SafeOutputsConfig, opts safeOutputsPromptOptions) []PromptSection {
	transport := safeOutputsMCPTransportPromptFile
	if opts.cliOnly {
		transport = safeOutputsCLIOnlyTransportPromptFile
	}
	sections := []PromptSection{
		{Content: transport, IsFile: true},
		{Content: safeOutputsPromptFile, IsFile: true},
	}
	tools := buildSafeOutputsSections(sink, config, opts.commentMemory, opts.ledger)
	if opts.githubCLI {
		for i, section := range tools {
			if section.IsFile && section.Content == safeOutputsSteeringIssueFile {
				tools[i].Content = safeOutputsSteeringIssueCLIFile
			}
		}
	}
	return append(sections, tools...)
}

// generateUnifiedPromptCreationStep generates a single workflow step (or multiple if needed) that creates
// the complete prompt file with built-in context instructions prepended to the user prompt content.
//
// This consolidates the prompt creation process:
// 1. Built-in context instructions (temp folder, playwright, safe outputs, etc.) - PREPENDED
// 2. User prompt content from markdown - APPENDED
//
// The function handles chunking for large content and ensures proper environment variable handling.
// Returns the combined expression mappings for use in the placeholder substitution step.
func (c *compilation) generateUnifiedPromptCreationStep(yaml *strings.Builder, builtinSections []PromptSection, userPromptChunks []string, expressionMappings []*ExpressionMapping, data *WorkflowData) []*ExpressionMapping {
	mappings, _ := c.generateUnifiedPromptCreationStepWithContent(c.engineCatalog, yaml, builtinSections, assembledPrompt{chunks: userPromptChunks}, expressionMappings, data)
	return mappings
}

func (c *compilation) generateUnifiedPromptCreationStepWithContent(catalog *EngineCatalog, yaml *strings.Builder, builtinSections []PromptSection, prompt assembledPrompt, expressionMappings []*ExpressionMapping, data *WorkflowData, activationNeeds ...string) ([]*ExpressionMapping, map[string]string) { //nolint:largefunc // Existing prompt generation preserves emitted YAML ordering.
	unifiedPromptLog.Print("Generating unified prompt creation step")
	unifiedPromptLog.Printf("Built-in sections: %d, User prompt chunks: %d", len(builtinSections), len(prompt.chunks))

	// Collect all environment variables from built-in sections and user prompt expressions
	allEnvVars := make(map[string]string)

	// Also collect all expression mappings for the substitution step (using a map to avoid duplicates)
	expressionMappingsMap := make(map[string]*ExpressionMapping)

	// Add environment variables and expression mappings from built-in sections
	for _, section := range builtinSections {
		for key, value := range section.EnvVars {
			// Extract the GitHub expression from the value (e.g., "${{ github.repository }}" -> "github.repository")
			// This is needed for the substitution step
			if conditions.IsExpression(value) {
				content := conditions.StripExpressionWrapper(value)
				// Add to both allEnvVars (for prompt creation step) and expressionMappingsMap (for substitution step)
				allEnvVars[key] = value
				// Only add if not already present (user prompt expressions take precedence)
				if _, exists := expressionMappingsMap[key]; !exists {
					expressionMappingsMap[key] = &ExpressionMapping{
						EnvVar:  key,
						Content: content,
					}
				}
			} else {
				// For static values (not GitHub Actions expressions), only add to expressionMappingsMap
				// This ensures they're only available in the substitution step, not the prompt creation step
				if _, exists := expressionMappingsMap[key]; !exists {
					expressionMappingsMap[key] = &ExpressionMapping{
						EnvVar:    key,
						Content:   value,
						IsLiteral: true,
					}
				}
			}
		}
	}

	// Add environment variables from user prompt expressions (these override built-in ones)
	for _, mapping := range expressionMappings {
		allEnvVars[mapping.EnvVar] = mapping.environmentValue()
		expressionMappingsMap[mapping.EnvVar] = mapping
	}

	// Convert map back to slice for the substitution step
	allExpressionMappings := make([]*ExpressionMapping, 0, len(expressionMappingsMap))

	// Sort the keys to ensure stable output
	sortedKeys := sliceutil.SortedKeys(expressionMappingsMap)

	// Add mappings in sorted order
	for _, key := range sortedKeys {
		allExpressionMappings = append(allExpressionMappings, expressionMappingsMap[key])
	}

	type promptRenderItem struct {
		ContentEnvVar   string `json:"content_env,omitempty"`
		File            string `json:"file,omitempty"`
		AuthorFile      string `json:"author_file,omitempty"`
		LedgerReplay    bool   `json:"ledger_replay,omitempty"`
		ConditionEnvVar string `json:"condition_env,omitempty"`
	}
	type promptRenderConfig struct {
		Items              []promptRenderItem `json:"items"`
		SystemItemCount    int                `json:"system_item_count"`
		AuthorExpressions  map[string]string  `json:"author_expressions,omitempty"`
		BodyImportsInPlace bool               `json:"body_imports_in_place,omitempty"`
	}

	renderConfig := promptRenderConfig{Items: []promptRenderItem{}}
	if prompt.authorFile != "" {
		renderConfig.AuthorExpressions = promptAuthorExpressions(expressionMappings)
		renderConfig.BodyImportsInPlace = true
	}
	renderContent := make(map[string]string)
	contentIndex := 0
	appendContent := func(content, conditionEnvVar string) {
		envVar := fmt.Sprintf("GH_AW_PROMPT_CONTENT_%04d", contentIndex)
		contentIndex++
		renderContent[envVar] = content
		renderConfig.Items = append(renderConfig.Items, promptRenderItem{
			ContentEnvVar:   envVar,
			ConditionEnvVar: conditionEnvVar,
		})
	}
	appendFile := func(file, conditionEnvVar string) {
		renderConfig.Items = append(renderConfig.Items, promptRenderItem{
			File:            file,
			ConditionEnvVar: conditionEnvVar,
		})
	}

	if len(builtinSections) > 0 {
		appendContent("<system>\n", "")
	}
	for _, section := range builtinSections {
		if section.IsFile {
			if section.Content == ledgerReplayPromptFile {
				renderConfig.Items = append(renderConfig.Items, promptRenderItem{LedgerReplay: true})
				continue
			}
			appendFile(section.Content, section.ConditionEnvVar)
			continue
		}
		normalizedContent := stringutil.NormalizeLeadingWhitespace(section.Content)
		cleanedContent := removeConsecutiveEmptyLines(normalizedContent)
		var content strings.Builder
		for line := range strings.SplitSeq(cleanedContent, "\n") {
			content.WriteString(line)
			content.WriteByte('\n')
		}
		appendContent(content.String(), section.ConditionEnvVar)
	}
	if len(builtinSections) > 0 {
		appendContent("</system>\n", "")
	}
	renderConfig.SystemItemCount = len(renderConfig.Items)

	userBlankRun := 0
	for chunkIdx, chunk := range prompt.chunks {
		unifiedPromptLog.Printf("Preparing user prompt chunk %d/%d", chunkIdx+1, len(prompt.chunks))
		if prompt.authorFile != "" && chunk == "{{#runtime-import "+prompt.authorFile+"}}" {
			renderConfig.Items = append(renderConfig.Items, promptRenderItem{AuthorFile: prompt.authorFile})
			userBlankRun = 0
			continue
		}
		if strings.HasPrefix(chunk, "{{#runtime-import ") && strings.HasSuffix(chunk, "}}") {
			appendContent(chunk+"\n", "")
			userBlankRun = 0
			continue
		}

		var content strings.Builder
		for line := range strings.SplitSeq(chunk, "\n") {
			trimmed := strings.TrimRight(line, " \t")
			if trimmed == "" {
				if userBlankRun >= maxConsecutiveBlankLines {
					continue
				}
				userBlankRun++
				content.WriteByte('\n')
				continue
			}
			userBlankRun = 0
			content.WriteString(trimmed)
			content.WriteByte('\n')
		}
		appendContent(content.String(), "")
	}

	configJSON, _ := json.Marshal(renderConfig) //nolint:jsonmarshalignoredeerror // marshaling a string-only render config cannot fail

	// Generate the step with all environment variables. Prompt text and expression
	// values are passed as environment data and never interpolated into JavaScript.
	yaml.WriteString("      - name: Create prompt with built-in context\n")
	if systemPromptMode(data) != "" {
		yaml.WriteString("        id: create-system-prompt\n")
	}
	yaml.WriteString("        uses: " + c.getCachedActionPin("actions/github-script", data) + "\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_ACTIONS_DIR: ${{ runner.temp }}/gh-aw/actions\n")
	yaml.WriteString("          GH_AW_PROMPT: " + constants.AwPromptsFileExpr + "\n")
	if data.SafeOutputs != nil {
		yaml.WriteString("          GH_AW_SAFE_OUTPUTS: ${{ runner.temp }}/gh-aw/safeoutputs/outputs.jsonl\n")
	}
	writeYAMLEnv(yaml, "          ", "GH_AW_PROMPT_CONFIG", string(configJSON))
	if mode := systemPromptMode(data); mode != "" {
		checkouts, bindings := systemPromptCheckouts(data.Checkout.Entries, activationNeeds, c.workflowEnvForJobs(data).values)
		features, err := json.Marshal(c.systemPromptFeatures(catalog, data, checkouts))
		if err != nil {
			panic(fmt.Sprintf("BUG: cannot encode system prompt features: %v", err))
		}
		// Keep Actions expressions in feature values inert until JSON decoding.
		c.emitSystemPromptFeatures(yaml, data, mode, inertJSON(features), bindings)
	}

	// Add all environment variables in sorted order for consistency
	envKeys := sliceutil.SortedKeys(allEnvVars)
	for _, key := range envKeys {
		writeYAMLEnv(yaml, "          ", key, allEnvVars[key])
	}
	for _, key := range sliceutil.SortedKeys(renderContent) {
		writeYAMLEnv(yaml, "          ", key, renderContent[key])
	}

	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { setupGlobals } = require(process.env.GH_AW_ACTIONS_DIR + '/setup_globals.cjs');\n")
	yaml.WriteString("            setupGlobals(core, github, context, exec, io, getOctokit);\n")
	yaml.WriteString("            const { main } = require(process.env.GH_AW_ACTIONS_DIR + '/create_prompt.cjs');\n")
	yaml.WriteString("            await main(core);\n")

	unifiedPromptLog.Print("Unified prompt creation step generated successfully")

	// Return all expression mappings for use in the placeholder substitution step
	// This allows the substitution to happen AFTER runtime-import processing
	return allExpressionMappings, renderContent
}

var safeOutputsPromptLog = logger.New("workflow:safe_outputs_prompt")

// toolWithMaxBudget formats a tool name with a per-call budget annotation when the
// configured maximum is greater than 1. This helps agents understand that multiple
// calls to the same tool are allowed for the current workflow.
//
// Returns "toolname" when max is nil or "1" (default single-call behavior).
// Returns "toolname(max:N)" when max > 1 so agents know the real action budget.
func toolWithMaxBudget(name string, max *string) string {
	if max == nil || *max == "1" {
		return name
	}
	return fmt.Sprintf("%s(max:%s)", name, *max)
}

func sharedToolBudget(family string, names []string, max *string) string {
	maxValue := "1"
	if max != nil {
		maxValue = *max
	}
	return fmt.Sprintf("%s [%s](max:%s total)", family, strings.Join(names, ", "), maxValue)
}

func appendStaticSafeOutputTools(tools []string, cfg *SafeOutputsConfig, diagnostics bool) []string {
	for _, h := range safeOutputsPromptOrder {
		if h.promptOrder == 0 || h.Builtin != diagnostics {
			continue
		}
		if base := h.typed.base(cfg); base != nil {
			tools = append(tools, toolWithMaxBudget(h.ToolName, base.Max))
		}
	}
	return tools
}

func appendHandlerPrompt(sections []PromptSection, cfg *SafeOutputsConfig, h safeOutputHandlerDescriptor) []PromptSection {
	if h.typed.base(cfg) != nil {
		sections = append(sections, PromptSection{Content: h.typed.promptFile, IsFile: true})
	}
	return sections
}

// buildSafeOutputsSections returns the PromptSections that form the <safe-output-tools> block.
// The block contains:
//  1. An inline opening tag with a compact Tools list (dynamic, depends on which tools are enabled).
//     Any ${{ }} expressions in max: values are extracted to GH_AW_* env vars and replaced
//     with __GH_AW_*__ placeholders so they do not appear in the run: heredoc, avoiding the
//     GitHub Actions 21KB expression-size limit.
//  2. File references for tools that require multi-step instructions (create_pull_request,
//     push_to_pull_request_branch, auto-injected create_issue notice).
//  3. An inline closing tag.
//
// The static intro (gh CLI warning, temporary ID rules, noop note) lives in
// actions/setup/md/safe_outputs_prompt.md and is included by the caller before these sections.
func buildSafeOutputsSections(sink diagnosticSink, safeOutputs *SafeOutputsConfig, commentMemory *CommentMemoryConfig, ledgerConfig *LedgerToolConfig) []PromptSection { //nolint:largefunc // Explicit tool checks keep the agent-facing list aligned with safe-output configuration.
	if safeOutputs == nil {
		safeOutputs = &SafeOutputsConfig{}
	}

	safeOutputsPromptLog.Print("Building safe outputs sections")

	// Build compact list of enabled tool names, annotated with max budget when > 1.
	var tools []string
	var sharedBudgets []string
	tools = appendStaticSafeOutputTools(tools, safeOutputs, false)
	if safeOutputs.DispatchWorkflow != nil {
		if len(safeOutputs.DispatchWorkflow.Workflows) == 0 {
			tools = append(tools, toolWithMaxBudget("dispatch_workflow", safeOutputs.DispatchWorkflow.Max))
		} else {
			workflowTools := make([]string, 0, len(safeOutputs.DispatchWorkflow.Workflows))
			for _, workflowName := range safeOutputs.DispatchWorkflow.Workflows {
				workflowTools = append(workflowTools, stringutil.NormalizeSafeOutputIdentifier(workflowName))
			}
			tools = append(tools, workflowTools...)
			sharedBudgets = append(sharedBudgets, sharedToolBudget("dispatch-workflow", workflowTools, safeOutputs.DispatchWorkflow.Max))
		}
	}
	if safeOutputs.DispatchRepository != nil {
		if len(safeOutputs.DispatchRepository.Tools) == 0 {
			tools = append(tools, "dispatch_repository")
		} else {
			for _, toolName := range sliceutil.SortedKeys(safeOutputs.DispatchRepository.Tools) {
				tools = append(tools, toolWithMaxBudget(stringutil.NormalizeSafeOutputIdentifier(toolName), safeOutputs.DispatchRepository.Tools[toolName].Max))
			}
		}
	}
	if safeOutputs.CallWorkflow != nil {
		if len(safeOutputs.CallWorkflow.Workflows) == 0 {
			tools = append(tools, toolWithMaxBudget("call_workflow", safeOutputs.CallWorkflow.Max))
		} else {
			workflowTools := make([]string, 0, len(safeOutputs.CallWorkflow.Workflows))
			for _, workflowName := range safeOutputs.CallWorkflow.Workflows {
				workflowTools = append(workflowTools, stringutil.NormalizeSafeOutputIdentifier(workflowName))
			}
			tools = append(tools, workflowTools...)
			sharedBudgets = append(sharedBudgets, sharedToolBudget("call-workflow", workflowTools, safeOutputs.CallWorkflow.Max))
		}
	}
	tools = appendStaticSafeOutputTools(tools, safeOutputs, true)

	tools = append(tools, collectLedgerSafeOutputToolNames(ledgerConfig)...)

	// Add custom job tools from SafeOutputs.Jobs (sorted for deterministic output).
	if len(safeOutputs.Jobs) > 0 {
		jobNames := sliceutil.SortedKeys(safeOutputs.Jobs)
		for _, jobName := range jobNames {
			tools = append(tools, stringutil.NormalizeSafeOutputIdentifier(jobName))
		}
	}

	// Add custom script tools from SafeOutputs.Scripts (sorted for deterministic output).
	if len(safeOutputs.Scripts) > 0 {
		scriptNames := sliceutil.SortedKeys(safeOutputs.Scripts)
		for _, scriptName := range scriptNames {
			tools = append(tools, stringutil.NormalizeSafeOutputIdentifier(scriptName))
		}
	}

	// Add custom action tools from SafeOutputs.Actions (sorted for deterministic output).
	if len(safeOutputs.Actions) > 0 {
		actionNames := sliceutil.SortedKeys(safeOutputs.Actions)
		for _, actionName := range actionNames {
			tools = append(tools, stringutil.NormalizeSafeOutputIdentifier(actionName))
		}
	}

	if len(tools) == 0 && commentMemory == nil && !safeOutputs.Steer {
		return nil
	}

	var sections []PromptSection

	// Build the inline opening: XML tag + compact tools list.
	// Extract any ${{ }} expressions from max: values so they do not appear in the
	// run: heredoc (which is subject to GitHub Actions' 21KB expression-size limit).
	// Expressions are replaced with __GH_AW_...__  placeholders and added to EnvVars
	// so the placeholder substitution step can resolve them at runtime.
	toolsContent := "<safe-output-tools>\n"
	if len(tools) > 0 {
		toolsContent += "Tools: " + strings.Join(tools, ", ")
	}
	if len(sharedBudgets) > 0 {
		if len(tools) > 0 {
			toolsContent += "\n"
		}
		toolsContent += "Shared budgets: " + strings.Join(sharedBudgets, "; ")
	}
	envVars := make(map[string]string)
	extractor := newExpressionExtractor(sink)
	exprMappings, err := extractor.ExtractExpressions(toolsContent)
	if err == nil && len(exprMappings) > 0 {
		safeOutputsPromptLog.Printf("Extracted %d expression(s) from safe-output-tools block", len(exprMappings))
		toolsContent = extractor.ReplaceExpressionsWithEnvVars(toolsContent)
		for _, mapping := range exprMappings {
			envVars[mapping.EnvVar] = fmt.Sprintf("${{ %s }}", mapping.Content)
		}
	}

	// Inline opening: XML tag + compact tools list (with placeholders for any expressions)
	sections = append(sections, PromptSection{
		Content: toolsContent,
		IsFile:  false,
		EnvVars: envVars,
	})

	// File sections for tools with multi-step instructions
	sections = appendHandlerPrompt(sections, safeOutputs, createPullRequestHandler)
	if isSteeringIssueEnabled(&WorkflowData{SafeOutputs: safeOutputs}) {
		steeringContent := "<issue-steering>\nThe steering issue for this run is #${{ needs.activation.outputs.steering_issue_number }}.\n"
		extractor := newExpressionExtractor(sink)
		envVars := map[string]string{}
		if mappings, err := extractor.ExtractExpressions(steeringContent); err == nil {
			steeringContent = extractor.ReplaceExpressionsWithEnvVars(steeringContent)
			for _, mapping := range mappings {
				envVars[mapping.EnvVar] = fmt.Sprintf("${{ %s }}", mapping.Content)
			}
		}
		sections = append(sections, PromptSection{Content: steeringContent, IsFile: false, EnvVars: envVars})
		sections = append(sections, PromptSection{Content: safeOutputsSteeringIssueFile, IsFile: true})
	}
	sections = appendHandlerPrompt(sections, safeOutputs, pushToPullRequestBranchHandler)
	if commentMemory != nil {
		sections = append(sections, PromptSection{Content: safeOutputsCommentMemoryFile, IsFile: true})
	}
	switch requestContinuationRoute(safeOutputs) {
	case RequestContinuationRouteWorkqueue, RequestContinuationRouteIssue:
		sections = append(sections, PromptSection{Content: safeOutputsContinuationQueueFile, IsFile: true})
	case RequestContinuationRouteDispatch:
		sections = append(sections, PromptSection{Content: safeOutputsContinuationDispatchFile, IsFile: true})
	}
	if safeOutputs.UploadAssets != nil {
		sections = append(sections, PromptSection{
			Content: "\nupload_asset: provide a file path; returns a URL; assets are published after the workflow completes (" + constants.SafeOutputsMCPServerID.String() + ").",
			IsFile:  false,
		})
	}
	// Auto-injected create_issue special notice
	if safeOutputs.AutoInjectedCreateIssue {
		sections = appendHandlerPrompt(sections, safeOutputs, createIssueHandler)
	}

	// Inline closing tag
	sections = append(sections, PromptSection{
		Content: "</safe-output-tools>",
		IsFile:  false,
	})

	return sections
}

// applyTrialLogicalRepoToGitHubContext rewrites the github-context prompt so that
// the reported repository is the trial mode logical target rather than the host
// repository (github.repository). It replaces the unconditional repository line and
// appends a directive instructing the agent to target the logical repository for
// GitHub MCP calls that omit an explicit owner/repo.
func applyTrialLogicalRepoToGitHubContext(promptText, logicalRepo string) string {
	const repoLine = "- **repository**: ${{ github.repository }}"
	replacement := "- **repository**: " + logicalRepo
	promptText = strings.Replace(promptText, repoLine, replacement, 1)

	directive := fmt.Sprintf(
		"\nThis workflow is running in trial mode. The repository above (%s) is the logical target repository. When calling GitHub tools without an explicit owner/repo, use this repository.\n",
		logicalRepo,
	)
	const closeTag = "</github-context>"
	if idx := strings.LastIndex(promptText, closeTag); idx >= 0 {
		promptText = promptText[:idx] + directive + promptText[idx:]
	} else {
		promptText += directive
	}
	return promptText
}
