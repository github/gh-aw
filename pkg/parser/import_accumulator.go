// import_accumulator.go defines importAccumulator, which centralizes result-building
// state for imported workflow files.
package parser

import (
	"strings"
)

// importAccumulator centralizes the builder/slice/set variables used during
// BFS import traversal. It accumulates results from all imported files and provides
// a method to convert the accumulated state into the final ImportsResult.
type importAccumulator struct {
	frontmatters             []ImportedFrontmatter
	yamlWorkflowImports      []ImportedYAMLWorkflow
	connectors               []ConnectorImport
	markdownBuilder          strings.Builder // imports with substituted inputs or schema defaults (compile-time substitution)
	importPaths              []string        // Import paths for runtime-import macro generation
	promptImports            []PromptImportEntry
	stepsBuilder             strings.Builder
	copilotSetupStepsBuilder strings.Builder // Steps from copilot-setup-steps.yml (inserted at start)
	actionPinSourceVersions  map[string]string
	preStepsBuilder          strings.Builder
	preAgentStepsBuilder     strings.Builder
	postStepsBuilder         strings.Builder
	enginePrerequisites      map[string]EnginePrerequisites
	agentFile                string
	agentImportSpec          string
	repositoryImports        []string
	importInputs             map[string]any
	// Best-effort sub-agent frontmatter warnings collected during BFS traversal.
	warnings       []string
	subAgentModels []SubAgentModel
	subAgents      []InlineSubAgent
}

// newImportAccumulator creates and initializes a new importAccumulator.
// Maps (labelsSet, etc.) are explicitly initialized to prevent nil map panics
// during deduplication. Slices are left as nil, which is valid for append operations.
func newImportAccumulator() *importAccumulator {
	return &importAccumulator{
		importInputs:            make(map[string]any),
		actionPinSourceVersions: make(map[string]string),
	}
}

// nextImportSequence returns the next 1-based BFS encounter sequence shared
// across Markdown frontmatters and YAML workflow imports.
func (acc *importAccumulator) nextImportSequence() int {
	return len(acc.frontmatters) + len(acc.yamlWorkflowImports) + 1
}

// toImportsResult converts the accumulated state to a final ImportsResult.
// topologicalOrder is the result from topologicalSortImports.
func (acc *importAccumulator) toImportsResult(topologicalOrder []string) *ImportsResult {
	parserLog.Printf("Building ImportsResult: importedFiles=%d, importPaths=%d",
		len(topologicalOrder), len(acc.importPaths))
	result := acc.buildImportsResult()
	result.ImportedFiles = topologicalOrder
	return result
}

// buildImportsResult constructs the ImportsResult from accumulated state, excluding
// ImportedFiles which is populated separately from the topological sort order.
func (acc *importAccumulator) buildImportsResult() *ImportsResult {
	return &ImportsResult{
		Frontmatters:            acc.frontmatters,
		YAMLWorkflowImports:     acc.yamlWorkflowImports,
		Connectors:              acc.connectors,
		EnginePrerequisites:     acc.enginePrerequisites,
		MergedMarkdown:          acc.markdownBuilder.String(),
		ImportPaths:             acc.importPaths,
		PromptImports:           acc.promptImports,
		MergedSteps:             acc.stepsBuilder.String(),
		CopilotSetupSteps:       acc.copilotSetupStepsBuilder.String(),
		ActionPinSourceVersions: acc.actionPinSourceVersions,
		MergedPreSteps:          acc.preStepsBuilder.String(),
		MergedPreAgentSteps:     acc.preAgentStepsBuilder.String(),
		MergedPostSteps:         acc.postStepsBuilder.String(),
		AgentFile:               acc.agentFile,
		SubAgentModels:          acc.subAgentModels,
		SubAgents:               acc.subAgents,
		AgentImportSpec:         acc.agentImportSpec,
		RepositoryImports:       acc.repositoryImports,
		ImportInputs:            acc.importInputs,
		Warnings:                acc.warnings,
	}
}
