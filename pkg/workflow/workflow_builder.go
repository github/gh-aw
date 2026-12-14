package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
)

var workflowBuilderLog = logger.New("workflow:workflow_builder")

// buildInitialWorkflowData creates the initial WorkflowData struct with basic fields populated.
//
//nolint:largefunc // Keep the existing workflow-data assembly together when adding metadata inputs.
func (c *Compiler) buildInitialWorkflowData(
	result *parser.FrontmatterResult,
	toolsResult *toolsProcessingResult,
	engineSetup *engineSetupResult,
	importsResult *parser.ImportsResult,
	policy workflowpolicy.Resolved,
) (*WorkflowData, error) {
	workflowBuilderLog.Print("Building initial workflow data")
	_, subAgents, err := parser.ExtractInlineSubAgents(result.Markdown)
	if err != nil {
		return nil, err
	}

	runnerCfg, err := decodeSection(result.Frontmatter, runner.FieldName, runner.Decode)
	if err != nil {
		return nil, err
	}
	enclavesCfg, err := resolveEnclaves(result.Frontmatter)
	if err != nil {
		return nil, err
	}
	triggers := summarizeTriggers(result.Frontmatter)
	workQueueCfg := captureWorkQueue(result.Frontmatter, toolsResult.tools, triggers)

	// When inlined-imports is true, agent file content is already inlined via ImportPaths → step 1b.
	// Clear AgentFile/AgentImportSpec so engines don't read it from disk separately at runtime.
	agentFile := importsResult.AgentFile
	agentImportSpec := importsResult.AgentImportSpec
	if policy.InlinedImports {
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

	workflowData := &WorkflowData{
		Triggers:                  triggers,
		Name:                      toolsResult.workflowName,
		FrontmatterName:           parsedFrontmatter.Name,
		FrontmatterEmoji:          parsedFrontmatter.Emoji,
		FrontmatterYAML:           strings.Join(result.FrontmatterLines, "\n"),
		ResolvedFrontmatterYAML:   result.ResolvedYAML,
		ActionPinSourceVersions:   sourceActionPinVersions(result, importsResult.ActionPinSourceVersions),
		FrontmatterFieldLines:     result.FieldLines,
		RawMarkdown:               result.Markdown,
		Description:               parsedFrontmatter.Description,
		Intent:                    parsedFrontmatter.Intent,
		Source:                    parsedFrontmatter.Source,
		Redirect:                  parsedFrontmatter.Redirect,
		TrackerID:                 parsedFrontmatter.TrackerID,
		Labels:                    parsedFrontmatter.Labels,
		Resources:                 parsedFrontmatter.Resources,
		ImportedFiles:             importsResult.ImportedFiles,
		ImportedMetadataDocuments: importsResult.MetadataDocuments,
		routingHashImports:        importsResult.RoutingHashImports,
		ImportedMarkdown:          toolsResult.importedMarkdown, // Only imports WITH inputs
		ImportPaths:               toolsResult.importPaths,      // Import paths for runtime-import macros (imports without inputs)
		PromptImports:             toolsResult.promptImports,    // Ordered prompt contributions from imports
		MainWorkflowMarkdown:      toolsResult.mainWorkflowMarkdown,
		PromptMarkdown:            toolsResult.promptMarkdown,
		IncludedFiles:             toolsResult.allIncludedFiles,
		ImportInputs:              importsResult.ImportInputs,
		Tools:                     tools,
		enginePrerequisites:       toolsResult.enginePrerequisites,
		MarkdownContent:           toolsResult.markdownContent,
		SubAgentModels:            append(toolsResult.subAgentModels, importsResult.SubAgentModels...),
		SubAgents:                 append(subAgents, importsResult.SubAgents...),
		Model:                     engineSetup.model,
		EngineConfig:              engineSetup.engineConfig,
		GHES:                      c.ghesArtifactCompat,
		AgentFile:                 agentFile,
		AgentImportSpec:           agentImportSpec,
		RepositoryImports:         importsResult.RepositoryImports,
		NeedsTextOutput:           toolsResult.needsTextOutput,
		ToolsTimeout:              toolsResult.toolsTimeout,
		ToolsStartupTimeout:       toolsResult.toolsStartupTimeout,
		TrialMode:                 c.trialMode,
		TrialLogicalRepo:          c.trialLogicalRepoSlug,
		StrictMode:                c.strictMode,
		AllowActionRefs:           c.allowActionRefs,
		ValidateAWFConfig:         !c.skipValidation,
		ActionMode:                c.actionMode,

		ThreatDetectionSuppressions: parsedFrontmatter.ThreatDetectionSuppressions,
		Slices: FeatureSlices{
			WorkflowPolicy: policy,
			Network:        engineSetup.networkSlice,
			Sandbox:        resolvedSandbox,
			Runner:         runnerCfg,
			LSP:            toolsResult.lsp,
			Enclaves:       enclavesCfg,
			ModelPolicy:    engineSetup.modelPolicy,
			Budgets:        engineSetup.budgetsSlice,
			WorkQueue:      workQueueCfg,
			Runtimes:       toolsResult.runtimes,
		},
	}

	if timeout := parsedFrontmatter.TimeoutMinutes; timeout != nil && *timeout != "" {
		workflowData.TimeoutMinutes = "timeout-minutes: " + timeout.String()
	}

	if !hasExplicitConcurrencyGroup(result.Frontmatter) {
		if importedConcurrency := resolveImportedConcurrencyGroup(importsResult.Frontmatters); importedConcurrency != nil {
			workflowData.Concurrency = c.extractTopLevelYAMLSection(map[string]any{"concurrency": importedConcurrency}, "concurrency")
		}
	}

	if err := wrapModelPolicyError(engineSetup.modelPolicy.ValidatePolicy()); err != nil {
		return nil, err
	}
	c.emitModelPolicyWarnings(engineSetup.modelPolicy.Warnings)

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
	config := NewTools(tools)
	// A custom MCP server can shadow a feature name without being owned by that feature.
	for _, name := range sliceTools {
		if server, ok := result.tools[name].(map[string]any); ok {
			if isMCP, _ := hasMCPConfig(server); isMCP {
				config.addShadowedMCPServer(name, server)
			}
		}
	}
	config.explicitlyDisabledTools = maps.Clone(result.explicitlyDisabledTools)
	config.disabled = collectExplicitlyDisabledTools(result.tools)
	config.hasExplicitGitHubTool = result.hasExplicitGitHubTool
	config.resolvedMCPServers = decodeMCPServerInventory(result.resolvedMCPServers)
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
