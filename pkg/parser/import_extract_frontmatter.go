package parser

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
)

func (state *importBFSState) extractImportFields(content []byte, item importQueueItem, cache *ImportCache) error {
	acc := state.acc
	parserLog.Printf("Extracting all import fields: path=%s, section=%s, inputs=%d, content_size=%d bytes", item.fullPath, item.sectionName, len(item.inputs), len(content))

	// Phase 1: Parse, apply defaults, substitute inputs, validate frontmatter, and extract markdown.
	origFm, imported, err := acc.prepareFrontmatter(content, item, cache)
	if err != nil {
		return err
	}
	fm := imported.Frontmatter

	if err := validateImportedRouting(fm, item.fullPath); err != nil {
		return fmt.Errorf("import %q: %w", item.importPath, err)
	}

	// Phase 2: Validate 'with'/'inputs' values against the imported workflow's 'import-schema'.
	// Always use the ORIGINAL (unsubstituted) frontmatter for schema lookup so the import-schema
	// declaration itself is not affected by expression substitution.
	if _, hasSchema := origFm["import-schema"]; hasSchema {
		if err := validateWithImportSchema(item.inputs, origFm, item.importPath); err != nil {
			return err
		}
	}
	if registrations, ok := fm["connectors"].(map[string]any); ok {
		if err := validateSharedConnectorFields(fm); err != nil {
			return fmt.Errorf("import %q: %w", item.importPath, err)
		}
		acc.connectors = append(acc.connectors, ConnectorImport{Source: item.importPath, Registrations: registrations})
	}

	// Record each imported workflow's substituted frontmatter in shared BFS encounter order.
	imported.Sequence = acc.nextImportSequence()
	acc.frontmatters = append(acc.frontmatters, imported)

	// Phase 3: Validate legacy model-routing warnings and capture declarative engine prerequisites.
	if warning := LegacyModelRoutingWarning(fm); warning != "" {
		if disabled, ok := fm["model-routing"].(bool); ok && !disabled {
			return fmt.Errorf("import %q: use top-level model-routing: false or nested engine.model-routing, not both", item.importPath)
		}
		acc.warnings = append(acc.warnings, fmt.Sprintf("import %q: %s", item.importPath, warning))
	}
	if err := acc.extractDetectionPrerequisites(len(acc.frontmatters) - 1); err != nil {
		return fmt.Errorf("import %q: %w", item.importPath, err)
	}

	return validateImportedEnvConflicts(state.envConflictIndex, fm, item.importPath)
}

// validateImportedEnvConflicts rejects duplicate top-level env keys across two
// imported Markdown workflows; only the main workflow may override imported values.
func validateImportedEnvConflicts(seen map[string]string, fm map[string]any, importPath string) error {
	envMap, ok := fm["env"].(map[string]any)
	if !ok || len(envMap) == 0 {
		return nil
	}
	for _, key := range sliceutil.SortedKeys(envMap) {
		if prevPath, exists := seen[key]; exists {
			return fmt.Errorf("env variable %q is defined in multiple imports: %q and %q; remove the duplicate definition from one of the imports, or move it to the main workflow to override imported values", key, prevPath, importPath)
		}
		seen[key] = importPath
	}
	return nil
}

func validateImportedRouting(fm map[string]any, fullPath string) error {
	// Markdown outside the workflows directory permits unknown fields. Dropping a
	// removed learning opt-out could inadvertently enable a repository default, and
	// merging a retired cost-speed import into a goal: cost workflow would silently
	// lose the rejected goal.
	if _, removed := fm["adaptive-routing"]; removed {
		return errors.New("adaptive-routing is no longer supported; set adaptive under model-routing instead")
	}
	if err := validateRemovedModelRoutingFields(fm); err != nil {
		return err
	}
	if routing, ok := fm["model-routing"]; ok {
		return ValidateIncludedFileFrontmatterWithSchemaAndLocation(map[string]any{"model-routing": routing}, fullPath)
	}
	return nil
}

// prepareFrontmatter handles the parse → defaults → substitution → re-parse pipeline for
// a single imported file. It parses the original content, applies import-schema defaults,
// substitutes import-inputs expressions in the raw content, validates unsubstituted
// frontmatter, extracts markdown, and re-parses the possibly-modified frontmatter for
// use in subsequent field extractions.
//
// Side effects: acc.markdownBuilder, acc.importPaths, acc.warnings, acc.importInputs.
//
// Returns: origFm (parsed from unsubstituted content, used for schema validation),
// the prepared import (parsed from possibly-substituted content), and
// any error that should abort processing for this import.
func (acc *importAccumulator) prepareFrontmatter(content []byte, item importQueueItem, cache *ImportCache) (map[string]any, ImportedFrontmatter, error) {
	origContent := RemoveConnectorDocumentation(string(content))
	documentationRemoved := origContent != string(content)
	origParsed, origParseErr := parseOriginalFrontmatter([]byte(origContent), item.fullPath, origContent)
	if origParseErr == nil {
		acc.collectActionPinSourceVersions([]byte(strings.Join(origParsed.FrontmatterLines, "\n")))
	}
	origFm := frontmatterMapOrEmpty(origParsed, origParseErr)
	rawContent, wasSubstituted := acc.applyImportDefaultsToContent(origContent, origFm, item.inputs)
	activeParsed, activeParseErr := origParsed, origParseErr
	if wasSubstituted {
		activeParsed, activeParseErr = ExtractFrontmatterFromContent(rawContent)
		if activeParseErr == nil {
			acc.collectActionPinSourceVersions([]byte(strings.Join(activeParsed.FrontmatterLines, "\n")))
		}
	}
	if err := acc.collectInlineSubAgentWarnings(item.importPath, item.sectionName, rawContent, activeParsed, activeParseErr); err != nil {
		return nil, ImportedFrontmatter{}, err
	}
	imported := ImportedFrontmatter{Path: item.importPath}
	referencesResolved := len(item.content) > 0 && !bytes.Equal(content, item.content)
	if !wasSubstituted && !documentationRemoved && !referencesResolved {
		relaxed, err := validateImportedFrontmatter(item.fullPath, origFm, origParseErr, cache)
		if err != nil {
			return nil, ImportedFrontmatter{}, err
		}
		imported.RelaxedValidation = relaxed
		imported.RelaxedRuntimeValidation = relaxed
	} else {
		imported.RelaxedRuntimeValidation = !isUnderWorkflowsDirectory(item.fullPath)
	}

	importRelPath := computeImportRelPath(item.fullPath, item.importPath)
	if err := acc.trackRuntimeOrInlineImport(item.fullPath, importRelPath, rawContent, wasSubstituted); err != nil {
		return nil, ImportedFrontmatter{}, err
	}

	if wasSubstituted {
		imported.Frontmatter = frontmatterMapOrEmpty(activeParsed, activeParseErr)
	} else {
		imported.Frontmatter = origFm
	}
	return origFm, imported, nil
}

func computeImportRelPath(fullPath, importPath string) string {
	normalizedFullPath := filepath.ToSlash(fullPath)
	if idx := strings.LastIndex(normalizedFullPath, "/.github/"); idx >= 0 {
		return normalizedFullPath[idx+1:] // +1 to skip the leading slash
	}
	if strings.HasPrefix(normalizedFullPath, constants.GithubDir) {
		return normalizedFullPath
	}
	return importPath
}

func (acc *importAccumulator) collectActionPinSourceVersions(content []byte) {
	acc.addActionPinSourceVersions(ActionPinSourceVersions(content))
}
func (acc *importAccumulator) addActionPinSourceVersions(sourceVersions map[string]string) {
	for reference, label := range sourceVersions {
		if _, exists := acc.actionPinSourceVersions[reference]; !exists {
			acc.actionPinSourceVersions[reference] = label
		}
	}
}
func parseOriginalFrontmatter(content []byte, fullPath, origContent string) (*FrontmatterResult, error) {
	if strings.HasPrefix(fullPath, BuiltinPathPrefix) {
		return ExtractFrontmatterFromBuiltinFile(fullPath, content)
	}
	return ExtractFrontmatterFromContent(origContent)
}
func frontmatterMapOrEmpty(result *FrontmatterResult, parseErr error) map[string]any {
	if parseErr != nil {
		return make(map[string]any)
	}
	return result.Frontmatter
}
func (acc *importAccumulator) applyImportDefaultsToContent(origContent string, origFm, inputs map[string]any) (string, bool) {
	inputsWithDefaults := applyImportSchemaDefaultsFromFrontmatter(origFm, inputs)
	maps.Copy(acc.importInputs, inputsWithDefaults)
	rawContent := substituteImportInputsInContent(origContent, inputsWithDefaults)
	return rawContent, rawContent != origContent
}
func (acc *importAccumulator) collectInlineSubAgentWarnings(importPath, sectionName, rawContent string, parsed *FrontmatterResult, parseErr error) error {
	if parseErr != nil {
		for _, w := range ValidateInlineSubAgentsFrontmatter(rawContent) {
			msg := fmt.Sprintf("import '%s': %s", importPath, w)
			acc.warnings = append(acc.warnings, msg)
			parserLog.Printf("%s", msg)
		}
		return nil
	}
	bodyForValidation := parsed.Markdown
	if sectionName != "" {
		var err error
		bodyForValidation, err = ExtractMarkdownSection(bodyForValidation, sectionName)
		if err != nil {
			return fmt.Errorf("failed to extract section '%s' from imported file '%s': %w", sectionName, importPath, err)
		}
	}
	var agentWarnings []string
	if bodyForValidation == "" && sectionName == "" {
		agentWarnings = ValidateInlineSubAgentsFrontmatter(rawContent)
	} else {
		agentWarnings = ValidateInlineSubAgentsInBody(bodyForValidation)
	}
	acc.subAgentModels = append(acc.subAgentModels, ExtractSubAgentModels(bodyForValidation)...)
	if _, agents, err := ExtractInlineSubAgents(bodyForValidation); err == nil {
		acc.subAgents = append(acc.subAgents, agents...)
	}
	for _, w := range agentWarnings {
		msg := fmt.Sprintf("import '%s': %s", importPath, w)
		acc.warnings = append(acc.warnings, msg)
		parserLog.Printf("%s", msg)
	}
	return nil
}
func validateImportedFrontmatter(fullPath string, origFm map[string]any, origParseErr error, cache *ImportCache) (bool, error) {
	if origParseErr != nil {
		return false, fmt.Errorf("imported file '%s' could not be processed, expected a readable markdown file with valid frontmatter: %w",
			fullPath, fmt.Errorf("failed to extract frontmatter from included file %s: %w", fullPath, origParseErr))
	}
	if err := validateRemovedModelRoutingFields(origFm); err != nil {
		return false, fmt.Errorf("imported file '%s' could not be processed, expected a readable markdown file with valid frontmatter: %w",
			fullPath, fmt.Errorf("invalid frontmatter in included file %s: %w", fullPath, err))
	}
	isWorkflowFile := isUnderWorkflowsDirectory(fullPath)
	isAgentFile := isCustomAgentFile(fullPath)
	validationErr := validateIncludedFrontmatterWithFallback(fullPath, origFm, isWorkflowFile, isAgentFile, cache)
	if validationErr != nil && isWorkflowFile {
		return false, fmt.Errorf("imported file '%s' could not be processed, expected a readable markdown file with valid frontmatter: %w",
			fullPath, fmt.Errorf("invalid frontmatter in included file %s: %w", fullPath, validationErr))
	}
	return validationErr != nil, nil
}
func (acc *importAccumulator) trackRuntimeOrInlineImport(fullPath, importRelPath, rawContent string, wasSubstituted bool) error {
	if !wasSubstituted && !strings.HasPrefix(importRelPath, BuiltinPathPrefix) {
		acc.importPaths = append(acc.importPaths, importRelPath)
		acc.promptImports = append(acc.promptImports, PromptImportEntry{ImportPath: importRelPath})
		parserLog.Printf("Added import path for runtime-import: %s", importRelPath)
		return nil
	}
	if !wasSubstituted {
		return nil
	}
	parserLog.Printf("Import %s has substituted inputs - will be inlined for compile-time substitution", importRelPath)
	markdownContent, err := ExtractMarkdownContent(rawContent)
	if err != nil {
		return fmt.Errorf("markdown content in imported file '%s' is not recognized, expected content after the frontmatter delimiters: %w", fullPath, err)
	}
	appendMarkdownWithSeparator(&acc.markdownBuilder, markdownContent)
	acc.promptImports = append(acc.promptImports, PromptImportEntry{Markdown: markdownContent})
	return nil
}
func appendMarkdownWithSeparator(builder *strings.Builder, markdownContent string) {
	if markdownContent == "" {
		return
	}
	builder.WriteString(markdownContent)
	if strings.HasSuffix(markdownContent, "\n\n") {
		return
	}
	if strings.HasSuffix(markdownContent, "\n") {
		builder.WriteString("\n")
		return
	}
	builder.WriteString("\n\n")
}
