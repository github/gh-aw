package parser

import "strings"

// importAccumulator collects import artifacts in breadth-first order.
// Feature owners merge their own settings from the ordered imports.
type importAccumulator struct {
	cache                   *ImportCache
	frontmatters            []ImportedFrontmatter
	yamlWorkflowImports     []ImportedYAMLWorkflow
	connectors              []ConnectorImport
	markdownBuilder         strings.Builder // imports with substituted inputs or schema defaults (compile-time substitution)
	importPaths             []string        // Import paths for runtime-import macro generation
	promptImports           []PromptImportEntry
	actionPinSourceVersions map[string]string
	enginePrerequisites     map[string]EnginePrerequisites
	agentFile               string
	agentImportSpec         string
	repositoryImports       []string
	importInputs            map[string]any
	// Best-effort sub-agent frontmatter warnings collected during BFS traversal.
	warnings       []string
	subAgentModels []SubAgentModel
	subAgents      []InlineSubAgent
}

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

func (acc *importAccumulator) toImportsResult(topologicalOrder []string) *ImportsResult {
	parserLog.Printf("Building ImportsResult: importedFiles=%d, importPaths=%d",
		len(topologicalOrder), len(acc.importPaths))
	return &ImportsResult{
		ImportedFiles:           topologicalOrder,
		Frontmatters:            acc.frontmatters,
		YAMLWorkflowImports:     acc.yamlWorkflowImports,
		Connectors:              acc.connectors,
		EnginePrerequisites:     acc.enginePrerequisites,
		MergedMarkdown:          acc.markdownBuilder.String(),
		ImportPaths:             acc.importPaths,
		PromptImports:           acc.promptImports,
		ActionPinSourceVersions: acc.actionPinSourceVersions,
		AgentFile:               acc.agentFile,
		SubAgentModels:          acc.subAgentModels,
		SubAgents:               acc.subAgents,
		AgentImportSpec:         acc.agentImportSpec,
		RepositoryImports:       acc.repositoryImports,
		ImportInputs:            acc.importInputs,
		Warnings:                acc.warnings,
	}
}
