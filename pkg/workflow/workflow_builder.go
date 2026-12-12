package workflow

import (
	"encoding/json"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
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
) (*WorkflowData, error) {
	workflowBuilderLog.Print("Building initial workflow data")
	_, subAgents, err := parser.ExtractInlineSubAgents(result.Markdown)
	if err != nil {
		return nil, err
	}

	policy, err := c.resolveWorkflowPolicy(result.Frontmatter, importsResult)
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
	workQueueCfg, err := decodeWorkQueue(result.Frontmatter, toolsResult.tools)
	if err != nil {
		return nil, err
	}

	// When inlined-imports is true, agent file content is already inlined via ImportPaths → step 1b.
	// Clear AgentFile/AgentImportSpec so engines don't read it from disk separately at runtime.
	agentFile := importsResult.AgentFile
	agentImportSpec := importsResult.AgentImportSpec
	if policy.InlinedImports {
		agentFile = ""
		agentImportSpec = ""
	}

	parsedFrontmatter := toolsResult.parsedFrontmatter
	skillRefs := extractFrontmatterSkillReferences(parsedFrontmatter)
	pluginRefs := mergeFrontmatterPluginReferences(parsedFrontmatter, importsResult.MergedPlugins, importsResult.MergedPluginObjects)
	var sandboxEngineID string
	if engineSetup.engineConfig != nil {
		sandboxEngineID = engineSetup.engineConfig.ID
	}
	resolvedSandbox := engineSetup.sandboxSlice.WithDefaults(sandboxEngineID)

	workflowData := &WorkflowData{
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
		Docs:                      policy.Docs,
		Source:                    parsedFrontmatter.Source,
		Redirect:                  parsedFrontmatter.Redirect,
		TrackerID:                 parsedFrontmatter.TrackerID,
		ImportedFiles:             importsResult.ImportedFiles,
		ImportedMetadataDocuments: importsResult.MetadataDocuments,
		routingHashImports:        importsResult.RoutingHashImports,
		Skills:                    skillRefsToStrings(skillRefs),
		SkillReferences:           skillRefs,
		Plugins:                   pluginRefsToStrings(pluginRefs),
		PluginReferences:          pluginRefs,
		ImportedMarkdown:          toolsResult.importedMarkdown, // Only imports WITH inputs
		ImportPaths:               toolsResult.importPaths,      // Import paths for runtime-import macros (imports without inputs)
		PromptImports:             toolsResult.promptImports,    // Ordered prompt contributions from imports
		MainWorkflowMarkdown:      toolsResult.mainWorkflowMarkdown,
		PromptMarkdown:            toolsResult.promptMarkdown,
		IncludedFiles:             toolsResult.allIncludedFiles,
		ImportInputs:              importsResult.ImportInputs,
		Tools:                     toolsResult.tools,
		ExplicitlyDisabledTools:   toolsResult.explicitlyDisabledTools,
		LSP:                       toolsResult.lsp.AgentServers,
		LSPAnalysisServers:        toolsResult.lsp.AnalysisServers,
		lspPins:                   toolsResult.lsp.Pins,
		lspMCPExtensions:          toolsResult.lsp.MCPExtensions,
		lspMCPBackends:            toolsResult.lsp.MCPBackends,
		lspMCPRefactor:            toolsResult.lsp.MCPRefactor,
		LSPStructuralDiffs:        toolsResult.lsp.StructuralDiffs,
		lspStructuralDiffFiles:    toolsResult.lsp.StructuralDiffFiles,
		lspAgentConfigPath:        toolsResult.lsp.AgentConfigPath,
		ParsedTools:               NewTools(toolsResult.tools),
		Runtimes:                  toolsResult.runtimes,
		RunInstallScripts:         toolsResult.runInstallScripts,
		MarkdownContent:           toolsResult.markdownContent,
		SubAgentModels:            append(toolsResult.subAgentModels, importsResult.SubAgentModels...),
		SubAgents:                 append(subAgents, importsResult.SubAgents...),
		AI:                        engineSetup.engineSetting,
		Model:                     engineSetup.model,
		EngineConfig:              engineSetup.engineConfig,
		GHES:                      c.ghesArtifactCompat,
		AgentFile:                 agentFile,
		AgentImportSpec:           agentImportSpec,
		RepositoryImports:         importsResult.RepositoryImports,
		NetworkPermissions:        engineSetup.networkPermissions,
		SandboxConfig:             sandboxConfigFromSlice(resolvedSandbox),
		NeedsTextOutput:           toolsResult.needsTextOutput,
		ToolsTimeout:              toolsResult.toolsTimeout,
		ToolsStartupTimeout:       toolsResult.toolsStartupTimeout,
		TrialMode:                 c.trialMode,
		TrialLogicalRepo:          c.trialLogicalRepoSlug,
		UseSamples:                policy.UseSamples,
		StrictMode:                c.strictMode,
		AllowActionRefs:           c.allowActionRefs,
		ValidateAWFConfig:         !c.skipValidation,
		ParsedFrontmatter:         toolsResult.parsedFrontmatter,
		RawFrontmatter:            result.Frontmatter,
		ResolvedMCPServers:        toolsResult.resolvedMCPServers,
		HasExplicitGitHubTool:     toolsResult.hasExplicitGitHubTool,
		ActionMode:                c.actionMode,
		InlinedImports:            policy.InlinedImports,
		TopLevelGitHubApp:         policy.GitHubApp,
		Slices: FeatureSlices{
			WorkflowPolicy: policy,
			Network:        networkSliceValue(engineSetup.networkPermissions),
			Sandbox:        resolvedSandbox,
			Runner:         runnerCfg,
			LSP:            toolsResult.lsp,
			Enclaves:       enclavesCfg,
			Budgets:        engineSetup.budgetsSlice,
			WorkQueue:      workQueueCfg,
		},
		EngineConfigSteps: engineSetup.configSteps,
	}
	if importsResult.MergedConcurrency != "" && !hasExplicitConcurrencyGroup(result.Frontmatter) {
		var importedConcurrency any
		//nolint:jsonunmarshalbytesconversion // Reject trailing data instead of decoding only the first JSON value.
		if err := json.Unmarshal([]byte(importsResult.MergedConcurrency), &importedConcurrency); err == nil {
			workflowData.Concurrency = c.extractTopLevelYAMLSection(map[string]any{"concurrency": importedConcurrency}, "concurrency")
		} else {
			workflowBuilderLog.Printf("Skipping imported concurrency merge: invalid JSON: %v", err)
		}
	}

	// Mark pull_request_target-only workflows so checkout resolution and
	// ShouldGeneratePRCheckoutStep suppress PR head checkout regardless of
	// checkout configuration.
	onVal := result.Frontmatter["on"]
	if frontmatterHasTrigger(onVal, "pull_request_target") && !frontmatterHasTrigger(onVal, "pull_request") {
		workflowData.IsPullRequestTarget = true
	}

	// Populate model mappings: builtin, then imported, then main-workflow aliases (main wins).
	workflowData.ModelMappings = MergeImportedModelAliases(importsResult.MergedModels, extractMainModelAliases(result.Frontmatter))

	mainModelCosts := extractMainModelCostsOverlay(toolsResult)
	mergedModelCosts := mergeModelCostOverlays(importsResult.MergedModelCosts, mainModelCosts)
	if len(mergedModelCosts) > 0 {
		workflowData.ModelCostOverrides = mergedModelCosts
		workflowData.ModelCosts = mergedModelCosts
	}
	mainModelPolicy := extractMainModelPolicyOverlay(toolsResult)
	allowedModels, disallowedModels := mergeModelPolicyOverlays(importsResult.MergedModelPolicies, mainModelPolicy)
	if len(allowedModels) > 0 {
		workflowData.ModelPolicyAllowed = allowedModels
	}
	if len(disallowedModels) > 0 {
		workflowData.ModelPolicyBlocked = disallowedModels
	}

	if pricing := resolveDefaultAiCreditsPricing(result.Frontmatter, importsResult.MergedDefaultAiCreditsPricing); pricing != nil {
		workflowData.DefaultAiCreditsPricing = pricing
	}

	return workflowData, nil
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
