package workflow

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var compilerYamlPromptLog = logger.New("workflow:compiler_yaml:prompt")

var inlineBodyImportRe = regexp.MustCompile(`(?m)^([ \t]*\{\{#runtime-import\??[ \t]+)([^{}\r\n]+?)(\}\}[ \t]*\r?)$`)
var importSchemeRe = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`)
var inlineImportRangeRe = regexp.MustCompile(`:\d+-\d+$`)

func normalizeInlineBodyImportPaths(content, markdownPath string) string {
	if markdownPath == "" {
		return content
	}
	root := resolveWorkspaceRoot(markdownPath)
	return inlineBodyImportRe.ReplaceAllStringFunc(content, func(macro string) string {
		parts := inlineBodyImportRe.FindStringSubmatch(macro)
		if len(parts) != 4 {
			return macro
		}
		target := strings.TrimSpace(parts[2])
		if strings.HasPrefix(target, ".github/") || strings.HasPrefix(target, ".agents/") || filepath.IsAbs(target) || strings.Contains(target, "://") || (importSchemeRe.MatchString(target) && !inlineImportRangeRe.MatchString(target)) {
			return macro
		}
		resolved, err := filepath.Rel(root, filepath.Join(filepath.Dir(markdownPath), target))
		if err != nil {
			return macro
		}
		resolved = filepath.ToSlash(resolved)
		if !strings.HasPrefix(resolved, ".github/") {
			return macro
		}
		return parts[1] + resolved + parts[3]
	})
}

func splitContentIntoChunks(content string) []string {
	const maxChunkSize = 20900        // 21000 - 100 character buffer
	const indentSpaces = "          " // 10 spaces added to each line

	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") //nolint:splitlinesonnewline // Normalize CRLF and preserve the trailing line for prompt chunking.
	var chunks []string
	var currentChunk []string
	currentSize := 0

	for _, line := range lines {
		lineSize := len(indentSpaces) + len(line) + 1 // +1 for newline

		// If adding this line would exceed the limit, start a new chunk
		if currentSize+lineSize > maxChunkSize && len(currentChunk) > 0 {
			chunks = append(chunks, strings.Join(currentChunk, "\n"))
			currentChunk = []string{line}
			currentSize = lineSize
		} else {
			currentChunk = append(currentChunk, line)
			currentSize += lineSize
		}
	}

	// Add the last chunk if there's content
	if len(currentChunk) > 0 {
		chunks = append(chunks, strings.Join(currentChunk, "\n"))
	}

	return chunks
}

type promptSteps struct {
	before, after strings.Builder
	actions       []WorkflowStep
	envNames      []string
}

func (c *compilation) generatePrompt(in jobInputs, output *promptSteps, data *WorkflowData, preActivationJobCreated bool, beforeActivationJobs []string) ([]*ExpressionMapping, error) {
	yaml := &strings.Builder{}
	compilerYamlPromptLog.Printf("Generating prompt for workflow: %s (markdown size: %d bytes)", data.DisplayName, len(data.Prompt.MarkdownContent))

	if err := validateSystemPromptMode(data); err != nil {
		return nil, err
	}
	if err := validatePiLazySystemPrompt(data, c.settings.effectiveUseSamples(data)); err != nil {
		return nil, err
	}
	var builtinSections []PromptSection
	if systemPromptMode(data) == "" {
		builtinSections = c.collectBoundPromptSections(in.engineCatalog, data)
	}
	compilerYamlPromptLog.Printf("Collected %d built-in prompt sections", len(builtinSections))

	userPromptChunks, expressionMappings, err := c.processPromptImportEntries(in.markdownPath, data)
	if err != nil {
		return nil, err
	}
	expressionMappings, err = c.enrichExpressionMappings(in.markdownPath, data, expressionMappings, beforeActivationJobs)
	if err != nil {
		return nil, err
	}

	prompt, expressionMappings, err := c.buildMainWorkflowPromptChunks(in.markdownPath, data, userPromptChunks, expressionMappings)
	if err != nil {
		return nil, err
	}
	c.compileState.compiledPromptMarkdown = append(c.compileState.compiledPromptMarkdown, strings.Join(prompt.chunks, "\n"))
	promptMarkdown := data.Prompt.MarkdownContent + "\n" + data.Prompt.PromptMarkdown + "\n" + data.Prompt.ImportedMarkdown + "\n" + c.collectRuntimeImportMarkdownForPromptExpressions(in.markdownPath, data)
	expressionMappings, bindings := rewriteDeferredPromptExpressions(expressionMappings, data.Jobs, beforeActivationJobs, promptMarkdown)
	expressionMappings = filterPromptExpressionsForActivation(expressionMappings, data.Jobs, beforeActivationJobs, promptMarkdown)

	// Enhance entity number expressions with || inputs.item_number fallback when the
	// workflow has a workflow_dispatch trigger with item_number.
	applyWorkflowDispatchFallbacks(expressionMappings, data.Triggers.HasDispatchItemNumber)

	activationNeeds := beforeActivationJobs
	if preActivationJobCreated {
		activationNeeds = slices.Concat(activationNeeds, []string{string(constants.PreActivationJobName)})
	}
	allExpressionMappings, promptContent := c.generateUnifiedPromptCreationStepWithContent(in.engineCatalog, yaml, builtinSections, prompt, expressionMappings, data, activationNeeds...)

	// Merge all known needs.* expressions for the substitution step.
	knownNeedsExpressions := generateKnownNeedsExpressions(data, preActivationJobCreated)
	if len(knownNeedsExpressions) > 0 {
		compilerYamlPromptLog.Printf("Adding %d known needs.* expressions for substitution step only", len(knownNeedsExpressions))
		allExpressionMappings = mergeKnownNeedsExpressions(allExpressionMappings, knownNeedsExpressions)
	}

	hasRuntimeImports := sliceutil.Any(prompt.chunks, func(chunk string) bool {
		return strings.Contains(chunk, "{{#runtime-import ") || strings.Contains(chunk, "{{#runtime-import? ")
	})
	output.envNames = c.workflowEnvForJobs(data).names
	if step := c.generateInterpolationAndTemplateStep(in.engineBinding, allExpressionMappings, data, hasRuntimeImports); step != nil {
		output.actions = append(output.actions, *step)
	}
	if len(allExpressionMappings) > 0 {
		ref := getCachedActionPinWithPins("actions/github-script", data, c.pinServicesFor(in.engineBinding))
		output.actions = append(output.actions, placeholderStep(ref, allExpressionMappings))
	}
	// The original encoder preserves separators after leading-blank literal
	// blocks based on the surrounding prompt. Keep those actions together.
	if sliceutil.Any(output.actions, func(step WorkflowStep) bool {
		for _, value := range step.Env {
			if strings.HasPrefix(value, "\n") {
				return true
			}
		}
		return false
	}) {
		encoded, err := marshalYAMLWithOptions(output.actions, DefaultMarshalOptions...)
		if err != nil {
			return nil, fmt.Errorf("encode multiline prompt actions: %w", err)
		}
		for line := range strings.Lines(string(encoded)) {
			yaml.WriteString("      " + line)
		}
		output.actions = nil
	}
	if err := writeCredentialFreePromptSteps(&output.before, yaml.String(), output.envNames, promptContent); err != nil {
		return nil, err
	}
	yaml.Reset()

	if len(bindings) > 0 {
		yaml.WriteString("      - name: Validate prompt placeholders\n        env:\n")
		fmt.Fprintf(yaml, "          GH_AW_PROMPT: %s\n", constants.AwPromptsFileExpr) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		var placeholders []string
		for _, mapping := range bindings {
			placeholders = append(placeholders, "__"+mapping.EnvVar+"__")
		}
		fmt.Fprintf(yaml, "          GH_AW_DEFERRED_PLACEHOLDERS: '%s'\n", strings.Join(placeholders, " ")) //nolint:fprintferrorunchecked // strings.Builder writes cannot fail.
		yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/validate_prompt_placeholders.sh\"\n")
	} else {
		writePromptBashStep(yaml, "Validate prompt placeholders", "validate_prompt_placeholders.sh")
	}
	writePromptBashStep(yaml, "Print prompt", "print_prompt_summary.sh")
	if err := writeCredentialFreePromptSteps(&output.after, yaml.String(), output.envNames, nil); err != nil {
		return nil, err
	}
	return bindings, nil
}

func (c *operation) usesInlinePrompt() bool {
	return c.inlinePrompt || c.stringInput
}

// enrichExpressionMappings extracts expressions from the main workflow markdown
// and appends experiment expression mappings.
func (c *compilation) enrichExpressionMappings(markdownPath string, data *WorkflowData, expressionMappings []*ExpressionMapping, beforeActivationJobs []string) ([]*ExpressionMapping, error) {
	if !c.settings.usesInlinePrompt() && !data.Prompt.InlinedImports && data.Prompt.MainWorkflowMarkdown != "" {
		compilerYamlPromptLog.Printf("Extracting expressions from main workflow markdown (%d bytes)", len(data.Prompt.MainWorkflowMarkdown))
		mainExtractor := newExpressionExtractor(c.settings.sink())
		mainExprMappings, err := mainExtractor.ExtractExpressions(wrapExpressionsInTemplateConditionals(removeXMLComments(data.Prompt.MainWorkflowMarkdown)))
		if err != nil {
			return nil, fmt.Errorf("failed to extract main workflow prompt expressions: %w", err)
		}
		if len(mainExprMappings) > 0 {
			compilerYamlPromptLog.Printf("Extracted %d expressions from main workflow markdown", len(mainExprMappings))
			expressionMappings = append(expressionMappings, mainExprMappings...)
		}
	}
	if runtimeImportMarkdown := c.collectRuntimeImportMarkdownForPromptExpressions(markdownPath, data); runtimeImportMarkdown != "" {
		runtimeImportExtractor := newExpressionExtractor(c.settings.sink())
		runtimeImportExprMappings, err := runtimeImportExtractor.ExtractExpressions(wrapExpressionsInTemplateConditionals(runtimeImportMarkdown))
		if err != nil {
			return nil, fmt.Errorf("failed to extract runtime-import prompt expressions: %w", err)
		}
		if len(runtimeImportExprMappings) > 0 {
			compilerYamlPromptLog.Printf("Extracted %d expressions from runtime-import markdown", len(runtimeImportExprMappings))
			expressionMappings = append(expressionMappings, runtimeImportExprMappings...)
		}
	}
	if len(data.Experiments.Experiments) > 0 {
		experimentMappings := ExperimentExpressionMappings(data.Experiments.Variants())
		compilerYamlPromptLog.Printf("Adding %d experiment expression mapping(s)", len(experimentMappings))
		expressionMappings = append(expressionMappings, experimentMappings...)
	}
	return expressionMappings, nil
}

type assembledPrompt struct {
	chunks []string
	// Only exact runtime-import macros for this file render as author items.
	// Inline and virtual prompts have no author file, even when they contain imports.
	authorFile string
}

// buildMainWorkflowPromptChunks appends the main workflow content to userPromptChunks.
// In inline mode it embeds the markdown directly; otherwise it emits a runtime-import macro.
// Any expression mappings extracted from inline markdown are appended to expressionMappings.
func (c *compilation) buildMainWorkflowPromptChunks(markdownPath string, data *WorkflowData, userPromptChunks []string, expressionMappings []*ExpressionMapping) (assembledPrompt, []*ExpressionMapping, error) {
	if c.settings.usesInlinePrompt() || data.Prompt.InlinedImports {
		promptMarkdown := data.Prompt.PromptMarkdown
		if promptMarkdown == "" {
			promptMarkdown = data.Prompt.MainWorkflowMarkdown
		}
		if promptMarkdown != "" {
			compilerYamlPromptLog.Printf("Inlining main workflow markdown (%d bytes)", len(promptMarkdown))
			inlinedMarkdown := normalizeInlineBodyImportPaths(removeXMLComments(promptMarkdown), markdownPath)
			inlinedMarkdown = wrapExpressionsInTemplateConditionals(inlinedMarkdown)
			inlineExtractor := newExpressionExtractor(c.settings.sink())
			inlineExprMappings, err := inlineExtractor.ExtractExpressions(inlinedMarkdown)
			if err != nil {
				return assembledPrompt{}, nil, fmt.Errorf("failed to extract inline workflow prompt expressions: %w", err)
			}
			if len(inlineExprMappings) > 0 {
				inlinedMarkdown = inlineExtractor.ReplaceExpressionsWithEnvVars(inlinedMarkdown)
				expressionMappings = append(expressionMappings, inlineExprMappings...)
			}
			inlinedChunks := splitContentIntoChunks(inlinedMarkdown)
			userPromptChunks = append(userPromptChunks, inlinedChunks...)
			compilerYamlPromptLog.Printf("Inlined main workflow markdown in %d chunks", len(inlinedChunks))
		}
		return assembledPrompt{chunks: userPromptChunks}, expressionMappings, nil
	}
	// Normal mode: use runtime-import macro so users can edit without recompilation.
	normalizedPath := filepath.ToSlash(markdownPath)
	var workflowFilePath string
	githubDirPattern := "/.github/"
	githubIndex := strings.LastIndex(normalizedPath, githubDirPattern)
	if githubIndex != -1 {
		workflowFilePath = normalizedPath[githubIndex+1:]
	} else if strings.HasPrefix(normalizedPath, constants.GithubDir) {
		workflowFilePath = normalizedPath
	} else {
		workflowFilePath = filepath.Base(markdownPath)
	}
	runtimeImportMacro := fmt.Sprintf("{{#runtime-import %s}}", workflowFilePath)
	compilerYamlPromptLog.Printf("Using runtime-import for main workflow markdown: %s", workflowFilePath)
	return assembledPrompt{chunks: append(userPromptChunks, runtimeImportMacro), authorFile: workflowFilePath}, expressionMappings, nil
}

// mergeKnownNeedsExpressions merges knownNeedsExpressions into all, with all-entries taking
// precedence, and returns a deduplicated slice in sorted env-var order.
func mergeKnownNeedsExpressions(all, knownNeeds []*ExpressionMapping) []*ExpressionMapping {
	expressionMap := make(map[string]*ExpressionMapping)
	for _, mapping := range knownNeeds {
		expressionMap[mapping.EnvVar] = mapping
	}
	for _, mapping := range all {
		expressionMap[mapping.EnvVar] = mapping
	}
	result := make([]*ExpressionMapping, 0, len(expressionMap))
	for _, envVar := range sliceutil.SortedKeys(expressionMap) {
		result = append(result, expressionMap[envVar])
	}
	return result
}

// processPromptImportEntries handles the ordered PromptImports list when present, or falls back
// to the legacy grouped ImportedMarkdown / ImportPaths approach. It returns the collected prompt
// chunks and expression mappings extracted from all imported content.
//
// NEW APPROACH: Use runtime-import macros for imports without inputs
// - Imported markdown without inputs uses runtime-import macros (loaded at runtime)
// - Imported markdown with inputs is still inlined (compile-time substitution required)
// - Main workflow markdown body uses runtime-import to allow editing without recompilation
// This ensures consistency for most imports while maintaining import inputs functionality.
//
// NOTE: When an engine does not support native agent-file handling
// (GetCapabilities().NativeAgentFile == false), the agent file content is already present in the
// prompt via the standard mechanisms below — no special Step 0 is needed:
//   - Agent files WITHOUT inputs: path is in data.ImportPaths → included by Step 1b.
//   - Agent files WITH inputs: content is in data.ImportedMarkdown → included by Step 1a.
//   - inlined-imports mode: data.AgentFile is cleared; content is in data.ImportPaths.
//
// All current engines (Claude, Codex, Gemini, Copilot) use this mechanism: NativeAgentFile is false,
// and they read the fully-assembled prompt.txt in GetExecutionSteps.
func (c *compilation) processPromptImportEntries(markdownPath string, data *WorkflowData) (userPromptChunks []string, expressionMappings []*ExpressionMapping, err error) {
	if len(data.Prompt.PromptImports) > 0 {
		return c.processOrderedPromptImports(markdownPath, data)
	}
	return c.processLegacyPromptImports(markdownPath, data)
}

// processOrderedPromptImports handles the ordered data.PromptImports list, interleaving
// compile-time inlined markdown (imports with inputs) and runtime-import macros (imports without inputs).
func (c *compilation) processOrderedPromptImports(markdownPath string, data *WorkflowData) (userPromptChunks []string, expressionMappings []*ExpressionMapping, err error) {
	compilerYamlPromptLog.Printf("Processing %d ordered prompt import entries", len(data.Prompt.PromptImports))
	workspaceRoot := ""
	hasImportInputs := len(data.Document.ImportInputs) > 0
	if data.Prompt.InlinedImports && markdownPath != "" {
		workspaceRoot = resolveWorkspaceRoot(markdownPath)
	}
	for _, entry := range data.Prompt.PromptImports {
		if entry.BodyImport {
			continue
		}
		if entry.Markdown != "" {
			cleaned := removeXMLComments(entry.Markdown)
			if hasImportInputs {
				cleaned = SubstituteImportInputs(cleaned, data.Document.ImportInputs)
			}
			chunks, exprMaps, err := extractPromptChunksFromMarkdown(c.settings.sink(), cleaned)
			if err != nil {
				return nil, nil, err
			}
			userPromptChunks = append(userPromptChunks, chunks...)
			expressionMappings = append(expressionMappings, exprMaps...)
			continue
		}
		if entry.ImportPath == "" {
			continue
		}
		importPath := filepath.ToSlash(entry.ImportPath)
		if workspaceRoot != "" {
			rawContent, err := parser.ReadFile(filepath.Join(workspaceRoot, importPath))
			if err != nil {
				compilerYamlPromptLog.Printf("Warning: failed to read import file %s (%v), falling back to runtime-import", importPath, err)
				userPromptChunks = append(userPromptChunks, fmt.Sprintf("{{#runtime-import %s}}", importPath))
				continue
			}
			source := parser.RemoveConnectorDocumentation(string(rawContent))
			importedBody, extractErr := parser.ExtractMarkdownBody(source)
			if extractErr != nil {
				importedBody = source
			}
			chunks, exprMaps, err := extractPromptChunksFromMarkdown(c.settings.sink(), importedBody)
			if err != nil {
				return nil, nil, fmt.Errorf("import %q: %w", importPath, err)
			}
			userPromptChunks = append(userPromptChunks, chunks...)
			expressionMappings = append(expressionMappings, exprMaps...)
			continue
		}
		userPromptChunks = append(userPromptChunks, fmt.Sprintf("{{#runtime-import %s}}", importPath))
	}
	return userPromptChunks, expressionMappings, nil
}

// processLegacyPromptImports handles the legacy grouped ImportedMarkdown / ImportPaths fields
// when data.PromptImports is empty.
func (c *compilation) processLegacyPromptImports(markdownPath string, data *WorkflowData) (userPromptChunks []string, expressionMappings []*ExpressionMapping, err error) {
	if data.Prompt.ImportedMarkdown != "" {
		compilerYamlPromptLog.Printf("Processing imported markdown (%d bytes)", len(data.Prompt.ImportedMarkdown))
		cleaned := removeXMLComments(data.Prompt.ImportedMarkdown)
		if len(data.Document.ImportInputs) > 0 {
			compilerYamlPromptLog.Printf("Substituting %d import input values", len(data.Document.ImportInputs))
			cleaned = SubstituteImportInputs(cleaned, data.Document.ImportInputs)
		}
		chunks, exprMaps, err := extractPromptChunksFromMarkdown(c.settings.sink(), cleaned)
		if err != nil {
			return nil, nil, err
		}
		userPromptChunks = append(userPromptChunks, chunks...)
		expressionMappings = append(expressionMappings, exprMaps...)
		compilerYamlPromptLog.Printf("Inlined imported markdown with inputs in %d chunks", len(chunks))
	}

	if len(data.Prompt.ImportPaths) == 0 {
		return userPromptChunks, expressionMappings, nil
	}
	if data.Prompt.InlinedImports && markdownPath != "" {
		compilerYamlPromptLog.Printf("Inlining %d imports without inputs at compile time", len(data.Prompt.ImportPaths))
		workspaceRoot := resolveWorkspaceRoot(markdownPath)
		for _, importPath := range data.Prompt.ImportPaths {
			importPath = filepath.ToSlash(importPath)
			rawContent, err := parser.ReadFile(filepath.Join(workspaceRoot, importPath))
			if err != nil {
				// Fall back to runtime-import macro if file cannot be read
				compilerYamlPromptLog.Printf("Warning: failed to read import file %s (%v), falling back to runtime-import", importPath, err)
				userPromptChunks = append(userPromptChunks, fmt.Sprintf("{{#runtime-import %s}}", importPath))
				continue
			}
			source := parser.RemoveConnectorDocumentation(string(rawContent))
			importedBody, extractErr := parser.ExtractMarkdownContent(source)
			if extractErr != nil {
				importedBody = source
			}
			chunks, exprMaps, err := extractPromptChunksFromMarkdown(c.settings.sink(), importedBody)
			if err != nil {
				return nil, nil, fmt.Errorf("import %q: %w", importPath, err)
			}
			userPromptChunks = append(userPromptChunks, chunks...)
			expressionMappings = append(expressionMappings, exprMaps...)
			compilerYamlPromptLog.Printf("Inlined import without inputs: %s", importPath)
		}
	} else {
		// Normal mode: generate runtime-import macros (loaded at workflow runtime)
		compilerYamlPromptLog.Printf("Generating runtime-import macros for %d imports without inputs", len(data.Prompt.ImportPaths))
		for _, importPath := range data.Prompt.ImportPaths {
			importPath = filepath.ToSlash(importPath)
			userPromptChunks = append(userPromptChunks, fmt.Sprintf("{{#runtime-import %s}}", importPath))
			compilerYamlPromptLog.Printf("Added runtime-import macro for: %s", importPath)
		}
	}
	return userPromptChunks, expressionMappings, nil
}

// writePromptBashStep writes a YAML step that runs a bash script from the gh-aw actions directory
// with the GH_AW_PROMPT env var set.
func writePromptBashStep(yaml *strings.Builder, name, script string) {
	yaml.WriteString("      - name: " + name + "\n")
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_PROMPT: " + constants.AwPromptsFileExpr + "\n")
	yaml.WriteString("        run: |\n")
	yaml.WriteString("          bash \"${RUNNER_TEMP}/gh-aw/actions/" + script + "\"\n")
}

// extractPromptChunksFromMarkdown applies the standard post-processing pipeline to a markdown body:
// XML comment removal, expression wrapping, expression extraction/substitution, and chunking.
// It returns the prompt chunks and expression mappings extracted from the content.
func extractPromptChunksFromMarkdown(sink diagnosticSink, body string) ([]string, []*ExpressionMapping, error) {
	body = removeXMLComments(body)
	body = wrapExpressionsInTemplateConditionals(body)
	extractor := newExpressionExtractor(sink)
	exprMappings, err := extractor.ExtractExpressions(body)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to extract imported prompt expressions: %w", err)
	}
	if len(exprMappings) > 0 {
		body = extractor.ReplaceExpressionsWithEnvVars(body)
	}
	return splitContentIntoChunks(body), exprMappings, nil
}

// resolveWorkspaceRoot returns the workspace root directory given the path to a workflow markdown
// file. ImportPaths are relative to the workspace root (e.g. ".github/workflows/shared/foo.md"),
// so the workspace root is the directory that contains ".github/".
func resolveWorkspaceRoot(markdownPath string) string {
	normalized := filepath.ToSlash(markdownPath)
	if before, _, ok := strings.Cut(normalized, "/.github/"); ok {
		// Absolute or non-root-relative path: strip everything from "/.github/" onward.
		return filepath.FromSlash(before)
	}
	if strings.HasPrefix(normalized, constants.GithubDir) {
		// Path already starts at the workspace root.
		return "."
	}
	// Fallback: use the directory containing the workflow file.
	return filepath.Dir(markdownPath)
}

func (c *compilation) collectRuntimeImportMarkdownForPromptExpressions(markdownPath string, data *WorkflowData) string {
	if data == nil {
		return ""
	}
	promptData := *data
	promptData.Prompt.MainWorkflowMarkdown += "\n" + data.Prompt.PromptMarkdown
	return c.collectRuntimeImportMarkdownForCompilerAnalysis(markdownPath, &promptData)
}

func (c *compilation) collectRuntimeImportMarkdownForCompilerAnalysis(markdownPath string, data *WorkflowData) string {
	if data == nil || markdownPath == "" {
		return ""
	}
	workspaceRoot := resolveWorkspaceRoot(markdownPath)
	var seed strings.Builder
	seed.WriteString(data.Prompt.MarkdownContent)
	if data.Prompt.ImportedMarkdown != "" {
		seed.WriteByte('\n')
		seed.WriteString(data.Prompt.ImportedMarkdown)
	}
	if data.Prompt.MainWorkflowMarkdown != "" {
		seed.WriteByte('\n')
		seed.WriteString(data.Prompt.MainWorkflowMarkdown)
	}
	for _, importPath := range data.Prompt.ImportPaths {
		seed.WriteString("\n{{#runtime-import ")
		seed.WriteString(filepath.ToSlash(importPath))
		seed.WriteString("}}")
	}
	for _, entry := range data.Prompt.PromptImports {
		if entry.Markdown != "" {
			seed.WriteByte('\n')
			seed.WriteString(entry.Markdown)
		}
		if entry.ImportPath != "" {
			seed.WriteString("\n{{#runtime-import ")
			seed.WriteString(filepath.ToSlash(entry.ImportPath))
			seed.WriteString("}}")
		}
	}
	seedContent := removeXMLComments(seed.String())
	if !strings.Contains(seedContent, "{{#runtime-import") && !strings.Contains(seedContent, "{{#import") {
		return ""
	}
	return collectRuntimeImportMarkdownContent(&c.settings.workflowReads, seedContent, workspaceRoot, map[string]struct{}{})
}

func collectRuntimeImportMarkdownContent(reads *workflowReadRecorder, markdownContent, workspaceRoot string, seen map[string]struct{}) string {
	refs := extractRuntimeImportReferences(removeXMLComments(markdownContent))
	if len(refs) == 0 {
		return ""
	}

	var builder strings.Builder
	for _, ref := range refs {
		content, ok, stop := readRuntimeImportMarkdownForAnalysis(reads, ref, workspaceRoot, seen)
		if stop {
			return builder.String()
		}
		if !ok {
			continue
		}
		builder.WriteByte('\n')
		builder.WriteString(content)
		if nested := collectRuntimeImportMarkdownContent(reads, content, workspaceRoot, seen); nested != "" {
			builder.WriteByte('\n')
			builder.WriteString(nested)
		}
	}
	return builder.String()
}

func readRuntimeImportMarkdownForAnalysis(reads *workflowReadRecorder, ref runtimeImportReference, workspaceRoot string, seen map[string]struct{}) (string, bool, bool) {
	if strings.HasPrefix(strings.ToLower(ref.importPath), "https:") {
		return "", false, false
	}
	for _, candidate := range runtimeImportAnalysisCandidatePaths(ref.importPath, workspaceRoot) {
		seenKey := fmt.Sprintf("%s:%d-%d", candidate, ref.startLine, ref.endLine)
		if _, alreadySeen := seen[seenKey]; alreadySeen {
			return "", false, false
		}
		if !runtimeImportAnalysisRealPathAllowed(reads, candidate, workspaceRoot) {
			continue
		}
		rawContent, err := parser.ReadFile(candidate)
		if err != nil {
			continue
		}
		seen[seenKey] = struct{}{}
		content := parser.RemoveConnectorDocumentation(string(rawContent))
		if ref.startLine > 0 || ref.endLine > 0 {
			content = applyRuntimeImportLineRangeForAnalysis(content, ref.startLine, ref.endLine)
		}
		importedBody, extractErr := parser.ExtractMarkdownContent(content)
		if extractErr != nil {
			importedBody = content
		}
		importedBody = removeXMLComments(importedBody)
		if err := validateRuntimeImportExpressionSafety(importedBody); err != nil {
			return "", false, true
		}
		return importedBody, true, false
	}
	return "", false, false
}

func applyRuntimeImportLineRangeForAnalysis(content string, startLine, endLine int) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") //nolint:splitlinesonnewline // Normalize CRLF while retaining line-range coordinates.
	start := startLine
	if start <= 0 {
		start = 1
	}
	end := endLine
	if end <= 0 || end > len(lines) {
		end = len(lines)
	}
	if start > end || start > len(lines) {
		return ""
	}
	return strings.Join(lines[start-1:end], "\n")
}

func runtimeImportAnalysisRealPathAllowed(reads *workflowReadRecorder, candidate, workspaceRoot string) bool {
	reads.recordRuntimeImport(candidate)
	for _, base := range []string{
		filepath.Join(workspaceRoot, strings.TrimSuffix(constants.GithubDir, "/")),
		filepath.Join(workspaceRoot, ".agents"),
	} {
		if realPathWithinBase(candidate, base) {
			return true
		}
	}
	return false
}

func realPathWithinBase(pathToCheck, baseDir string) bool {
	realBase, err := filepath.EvalSymlinks(baseDir)
	if err != nil {
		return false
	}
	realPath, err := filepath.EvalSymlinks(pathToCheck)
	if err != nil {
		return false
	}
	relativePath, err := filepath.Rel(realBase, realPath)
	return err == nil && relativePath != ".." && !strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) && !filepath.IsAbs(relativePath)
}

func runtimeImportAnalysisCandidatePaths(importPath, workspaceRoot string) []string {
	normalized := filepath.ToSlash(strings.TrimSpace(importPath))
	if before, _, ok := strings.Cut(normalized, ":"); ok {
		normalized = before
	}
	if strings.HasPrefix(normalized, "/") {
		normalized = strings.TrimLeft(normalized, "/")
		if !strings.HasPrefix(normalized, constants.GithubDir) && !strings.HasPrefix(normalized, ".agents/") {
			return nil
		}
	}
	normalized = strings.TrimPrefix(normalized, "./")
	if normalized == "" || strings.HasPrefix(normalized, "../") || strings.Contains(normalized, "/../") {
		return nil
	}

	githubDir := strings.TrimSuffix(constants.GithubDir, "/")
	if strings.HasPrefix(normalized, githubDir+"/") {
		return []string{filepath.Join(workspaceRoot, filepath.FromSlash(normalized))}
	}

	first := filepath.Join(workspaceRoot, githubDir, filepath.FromSlash(normalized))
	second := filepath.Join(workspaceRoot, githubDir, "workflows", filepath.FromSlash(normalized))
	if first == second {
		return []string{first}
	}
	return []string{first, second}
}
