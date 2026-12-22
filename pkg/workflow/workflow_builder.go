package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
	"github.com/github/gh-aw/pkg/workflow/triggers"
)

var workflowBuilderLog = logger.New("workflow:workflow_builder")

// buildInitialWorkflowData creates the initial WorkflowData struct with basic fields populated.
//
//nolint:largefunc // Keep the existing workflow-data assembly together when adding metadata inputs.
func (c *resolver) buildInitialWorkflowData(
	result *parser.FrontmatterResult,
	toolsResult *toolsProcessingResult,
	engineSetup *engineSetupResult,
	importsResult *parser.ImportsResult,
	prompt PromptConfig,
) (*WorkflowData, error) {
	workflowBuilderLog.Print("Building initial workflow data")

	runnerCfg, err := decodeSection(result.Frontmatter, runner.FieldName, runner.Decode)
	if err != nil {
		return nil, err
	}
	enclavesCfg, err := resolveEnclaves(result.Frontmatter)
	if err != nil {
		return nil, err
	}
	summary := triggers.Summarize(result.Frontmatter)

	// When inlined-imports is true, agent file content is already inlined via ImportPaths → step 1b.
	// Clear AgentFile/AgentImportSpec so engines don't read it from disk separately at runtime.
	agentFile := importsResult.AgentFile
	agentImportSpec := importsResult.AgentImportSpec
	if prompt.InlinedImports {
		agentFile = ""
		agentImportSpec = ""
	}

	parsedFrontmatter := toolsResult.parsedFrontmatter
	var sandboxEngineID string
	if engineSetup.engineConfig != nil {
		sandboxEngineID = engineSetup.engineConfig.ID
	}
	resolvedSandbox := engineSetup.sandboxSlice.WithDefaults(sandboxEngineID)
	tools := buildEffectiveTools(toolsResult)
	tools.WorkQueue = captureWorkQueue(result.Frontmatter, toolsResult.tools, summary)
	prompt.ImportedMarkdown = toolsResult.importedMarkdown
	prompt.ImportPaths = toolsResult.importPaths
	prompt.PromptImports = toolsResult.promptImports
	prompt.MainWorkflowMarkdown = toolsResult.mainWorkflowMarkdown
	prompt.PromptMarkdown = toolsResult.promptMarkdown
	prompt.MarkdownContent = toolsResult.markdownContent

	workflowData := &WorkflowData{
		Triggers:    summary,
		DisplayName: toolsResult.workflowName,
		Name:        parsedFrontmatter.Name,
		Emoji:       parsedFrontmatter.Emoji,
		Document: WorkflowDocument{
			FrontmatterYAML:           strings.Join(result.FrontmatterLines, "\n"),
			ResolvedFrontmatterYAML:   result.ResolvedYAML,
			ActionPinSourceVersions:   sourceActionPinVersions(result, importsResult.ActionPinSourceVersions),
			FrontmatterFieldLines:     result.FieldLines,
			RawMarkdown:               result.Markdown,
			ImportedFiles:             importsResult.ImportedFiles,
			ImportedMetadataDocuments: importsResult.MetadataDocuments,
			RoutingHashImports:        importsResult.RoutingHashImports,
			IncludedFiles:             toolsResult.allIncludedFiles,
			ImportInputs:              importsResult.ImportInputs,
			AgentImportSpec:           agentImportSpec,
			RepositoryImports:         importsResult.RepositoryImports,
		},
		Description:                 parsedFrontmatter.Description,
		Intent:                      parsedFrontmatter.Intent,
		Source:                      parsedFrontmatter.Source,
		Redirect:                    parsedFrontmatter.Redirect,
		TrackerID:                   parsedFrontmatter.TrackerID,
		Labels:                      parsedFrontmatter.Labels,
		Split:                       parsedFrontmatter.Split != nil && *parsedFrontmatter.Split,
		SplitSet:                    parsedFrontmatter.Split != nil,
		Resources:                   parsedFrontmatter.Resources,
		Prompt:                      prompt,
		Tools:                       tools,
		EnginePrerequisites:         toolsResult.enginePrerequisites,
		SubAgentModels:              append(parser.InlineSubAgentModels(toolsResult.subAgents), importsResult.SubAgentModels...),
		SubAgents:                   append(toolsResult.subAgents, importsResult.SubAgents...),
		Model:                       engineSetup.model,
		Engine:                      engineSetup.engineConfig,
		AgentFile:                   agentFile,
		NeedsTextOutput:             toolsResult.needsTextOutput,
		ThreatDetectionSuppressions: parsedFrontmatter.ThreatDetectionSuppressions,
		Network:                     engineSetup.networkSlice,
		Sandbox:                     resolvedSandbox,
		Runner:                      runnerCfg,
		Enclaves:                    enclavesCfg,
		ModelPolicy:                 engineSetup.modelPolicy,
		Budgets:                     engineSetup.budgetsSlice,
		Runtimes:                    toolsResult.runtimes,
	}

	if timeout := parsedFrontmatter.TimeoutMinutes; timeout != nil && *timeout != "" {
		workflowData.TimeoutMinutes = "timeout-minutes: " + timeout.String()
	}

	if !hasExplicitConcurrencyGroup(result.Frontmatter) {
		if importedConcurrency := resolveImportedConcurrencyGroup(importsResult.Frontmatters); importedConcurrency != nil {
			workflowData.Concurrency = c.extractTopLevelYAMLSection(map[string]any{"concurrency": importedConcurrency}, "concurrency")
		}
	}

	if err := wrapModelPolicyError(engineSetup.modelDiagnostics.Policy); err != nil {
		return nil, err
	}
	c.emitModelPolicyWarnings(engineSetup.modelDiagnostics.Warnings)

	return workflowData, nil
}

func buildEffectiveTools(result *toolsProcessingResult) *ToolsConfig {
	tools := maps.Clone(result.tools)
	sliceTools := [...]string{
		memory.CacheFieldName, memory.DriveFieldName, memory.CommentFieldName, memory.RepoFieldName, memory.LedgerFieldName,
		"work-queue",
	}
	for _, name := range sliceTools {
		delete(tools, name)
	}
	config := toolconfig.Decode(tools)
	config.LSP = result.lsp
	config.ResolvedTimeout = result.toolsTimeout
	config.ResolvedStartupTimeout = result.toolsStartupTimeout
	// A custom MCP server can shadow a feature name without being owned by that feature.
	for _, name := range sliceTools {
		if server, ok := result.tools[name].(map[string]any); ok {
			if isMCP, _ := hasMCPConfig(server); isMCP {
				toolconfig.AddShadowedMCPServer(config, name, server)
			}
		}
	}
	config.ExplicitlyDisabledTools = maps.Clone(result.explicitlyDisabledTools)
	config.Disabled = toolconfig.Disabled(result.tools)
	config.HasExplicitGitHubTool = result.hasExplicitGitHubTool
	config.ResolvedMCPServers = mcpconfig.DecodeInventory(result.resolvedMCPServers)
	return config
}

// sourceActionPinVersions collects inline labels from frontmatter and imported action steps.
func sourceActionPinVersions(result *parser.FrontmatterResult, imported map[string]string) map[string]string {
	versions := parser.ActionPinSourceVersions([]byte(strings.Join(result.FrontmatterLines, "\n")))
	if versions == nil {
		versions = make(map[string]string)
	}
	for reference, label := range imported {
		if _, exists := versions[reference]; !exists {
			versions[reference] = label
		}
	}
	return versions
}
