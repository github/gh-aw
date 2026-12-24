package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/agentrun"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/runner"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/toolconfig"
	"github.com/github/gh-aw/pkg/workflow/triggers"
)

var workflowBuilderLog = logger.New("workflow:workflow_builder")

// buildInitialWorkflowData creates the initial WorkflowData struct with basic fields populated.
//
//nolint:largefunc // Keep the existing workflow-data assembly together when adding metadata inputs.
func buildInitialWorkflowData(
	result *parser.FrontmatterResult,
	r *resolutionResults,
) (*WorkflowData, error) {
	toolsResult, engineSetup, importsResult, prompt := r.tools, r.engine, r.engine.importsResult, r.prompt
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

	var timeoutMinutes, concurrency string
	if timeout := parsedFrontmatter.TimeoutMinutes; timeout != nil && *timeout != "" {
		timeoutMinutes = timeout.String()
	}
	if !hasExplicitConcurrencyGroup(result.Frontmatter) {
		if importedConcurrency := resolveImportedConcurrencyGroup(importsResult.Frontmatters); importedConcurrency != nil {
			concurrency = extractTopLevelYAMLSection(map[string]any{"concurrency": importedConcurrency}, "concurrency")
		}
	}
	// The external capability hook must see the authored tools and sandbox,
	// before connector, memory and job defaults are installed.
	resolvedSandbox.DockerImagePullPolicy = r.pullPolicy
	subAgents := append(toolsResult.subAgents, importsResult.SubAgents...)
	versions := sourceActionPinVersions(result, importsResult.ActionPinSourceVersions)
	var fallback bool
	switch engine := engineSetup.agenticEngine.(type) {
	case *ClaudeEngine, *CodexEngine, *GeminiEngine, *CopilotEngine, *PiEngine, *AgyEngine, *BehaviorDefinedEngine, *UniversalLLMConsumerEngine, *BaseEngine:
		fallback = engine.UsesWebFetchFallback(agentrun.WebFetchSettings(engineSetup.engineConfig, engineSetup.model, resolvedSandbox, engineSetup.networkSlice))
	default:
		fallback = engine.UsesWebFetchFallback(workflowEngineSettings(&WorkflowData{
			DisplayName: toolsResult.workflowName, Model: engineSetup.model, Engine: engineSetup.engineConfig,
			Tools: tools, Sandbox: resolvedSandbox, Network: engineSetup.networkSlice, Triggers: summary,
			WorkflowPolicy: r.policy, ModelPolicy: engineSetup.modelPolicy, TimeoutMinutes: timeoutMinutes,
			Runner: runnerCfg, Enclaves: enclavesCfg, Runtimes: toolsResult.runtimes, Budgets: engineSetup.budgetsSlice,
			SubAgents: subAgents, Document: WorkflowDocument{ActionPinSourceVersions: versions},
		}))
	}
	tools.Memory = r.memory
	sandbox := resolvedSandbox.WithAllowWritePaths(memoryWritePaths(r.memory.Cache, r.memory.Repo)...)
	decision, err := resolveSkipIfDecision(result.Frontmatter, isFirewallEnabled(sandbox, engineSetup.networkSlice), engineSetup.agenticEngine)
	if err != nil {
		return nil, err
	}
	concurrency, discriminator, runName := extractYAMLSections(result.Frontmatter, concurrency)
	source := &WorkflowData{
		WebFetchFallback: fallback, ConcurrencyJobDiscriminator: discriminator, RunName: runName,
		WorkflowPolicy: r.policy,
		Metadata:       r.metadata,
		GitHubApp:      r.app,
		Skills:         r.skills,

		Permissions:            r.jobs.Permissions,
		RunsOn:                 r.jobs.RunsOn,
		AgentImageRunner:       r.jobs.AgentImageRunner,
		RunsOnSlim:             r.jobs.RunsOnSlim,
		Environment:            r.jobs.Environment,
		Container:              r.jobs.Container,
		Cache:                  r.jobs.Cache,
		Services:               r.jobs.Services,
		ServicePortExpressions: r.jobs.ServicePortExpressions,
		Env:                    r.env,
		Checkout:               r.checkout,
		SkipIfDecision:         decision,
		Connectors:             r.connectors,
		WorkflowID:             r.id,
		EngineDefinitions:      r.definitions,
		Observability:          r.features.Observability,
		ExcludedEnv:            r.features.ExcludedEnv,
		AmbientFolders:         r.features.AmbientFolders,
		SecretMasking:          r.features.SecretMasking,
		DailyAICredits:         r.features.DailyAICredits,
		Evals:                  r.features.Evals,
		MCPScripts:             r.features.MCPScripts,
		Experiments:            r.features.Experiments,
		Graders:                r.features.Graders,
		Plugins:                r.features.Plugins,
		TimeoutMinutes:         timeoutMinutes,
		Concurrency:            concurrency,
		Triggers:               summary,
		DisplayName:            toolsResult.workflowName,
		Name:                   parsedFrontmatter.Name,
		Emoji:                  parsedFrontmatter.Emoji,
		Document: WorkflowDocument{
			FrontmatterYAML:           strings.Join(result.FrontmatterLines, "\n"),
			ResolvedFrontmatterYAML:   result.ResolvedYAML,
			ActionPinSourceVersions:   versions,
			Source:                    model.NewSourceDocument(r.document),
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
		Resources:                   parsedFrontmatter.Resources,
		Prompt:                      prompt,
		Tools:                       tools,
		EnginePrerequisites:         toolsResult.enginePrerequisites,
		SubAgentModels:              append(parser.InlineSubAgentModels(toolsResult.subAgents), importsResult.SubAgentModels...),
		SubAgents:                   subAgents,
		Model:                       engineSetup.model,
		Engine:                      engineSetup.engineConfig,
		AgentFile:                   agentFile,
		NeedsTextOutput:             toolsResult.needsTextOutput,
		ThreatDetectionSuppressions: parsedFrontmatter.ThreatDetectionSuppressions,
		Network:                     engineSetup.networkSlice,
		Sandbox:                     sandbox,
		Runner:                      runnerCfg,
		Enclaves:                    enclavesCfg,
		ModelPolicy:                 engineSetup.modelPolicy,
		Budgets:                     engineSetup.budgetsSlice,
		Runtimes:                    toolsResult.runtimes,
	}
	return source, nil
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
