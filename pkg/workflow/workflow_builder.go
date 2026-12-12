package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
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

	workflowData := &WorkflowData{
		Name:                      toolsResult.workflowName,
		AdmissionEnabled:          c.isAdmissionEnabled(result.Frontmatter),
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
		LSP:                       toolsResult.lsp.agentServers,
		LSPAnalysisServers:        toolsResult.lsp.analysisServers,
		lspPins:                   toolsResult.lsp.pins,
		lspMCPExtensions:          toolsResult.lsp.mcpExtensions,
		lspMCPBackends:            toolsResult.lsp.mcpBackends,
		lspMCPRefactor:            toolsResult.lsp.mcpRefactor,
		LSPStructuralDiffs:        toolsResult.lsp.structuralDiffs,
		lspStructuralDiffFiles:    toolsResult.lsp.structuralDiffFiles,
		lspAgentConfigPath:        toolsResult.lsp.agentConfigPath,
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
		SandboxConfig:             applySandboxDefaults(engineSetup.sandboxConfig, engineSetup.engineConfig),
		RunnerConfig:              extractRunnerConfig(result.Frontmatter),
		Enclaves:                  extractEnclavesConfig(result.Frontmatter),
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
		Slices:                    FeatureSlices{WorkflowPolicy: policy},
		EngineConfigSteps:         engineSetup.configSteps,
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

	// Populate checkout configs from parsed frontmatter.
	workflowData.CheckoutConfigs = toolsResult.parsedFrontmatter.CheckoutConfigs
	workflowData.CheckoutDisabled = toolsResult.parsedFrontmatter.CheckoutDisabled
	workflowData.CheckoutExplicitlyDisabled = toolsResult.parsedFrontmatter.CheckoutExplicitlyDisabled
	workflowData.CheckoutSkipDefault = toolsResult.parsedFrontmatter.CheckoutSkipDefault

	// Merge checkout configs from imported shared workflows.
	// Imported configs are appended after the main workflow's configs so that the main
	// workflow's entries take precedence when CheckoutManager deduplicates by (repository, path).
	// checkout: false in the main workflow disables all checkout (including imports).
	if !workflowData.CheckoutDisabled && importsResult.MergedCheckout != "" {
		for line := range strings.SplitSeq(strings.TrimSpace(importsResult.MergedCheckout), "\n") {
			if line == "" {
				continue
			}
			var raw any
			//nolint:jsonunmarshalbytesconversion // Each imported checkout line must be one complete JSON value.
			if err := json.Unmarshal([]byte(line), &raw); err != nil {
				return nil, fmt.Errorf("invalid imported checkout JSON: %w", err)
			}
			importedConfigs, err := ParseCheckoutConfigs(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid imported checkout configuration: %w", err)
			}
			workflowData.CheckoutConfigs = append(workflowData.CheckoutConfigs, importedConfigs...)
		}
	}

	// Warn when permissions.contents: none skips the default checkout but no other
	// checkout: entries (own repo, imports) are configured, since that leaves the
	// agent with no working-directory checkout at all (effectively equivalent to
	// checkout: false, but without the explicit intent that flag signals).
	if workflowData.CheckoutSkipDefault && !workflowData.CheckoutDisabled && len(workflowData.CheckoutConfigs) == 0 {
		warningMsg := "permissions.contents: none skips the default workflow-repository checkout, " +
			"but no other checkout: entries are configured; the agent job will have no repository " +
			"checked out. Add a target checkout: entry, or set checkout: false to make the intent explicit."
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(warningMsg))
		c.IncrementWarningCount()
	}

	// Auto-disable checkout for pull_request_target-only workflows when not explicitly configured.
	// For pull_request_target events, the head branch is often deleted (closed/merged PRs)
	// or inaccessible (fork PRs), causing the "Checkout PR branch" step to fail.
	// Users who need checkout can explicitly set a checkout configuration in frontmatter.
	// This block runs after import merging so that imported checkout configs prevent auto-disable.
	// Auto-disable is skipped when pull_request (or other checkout-compatible) triggers co-exist,
	// because those events do have accessible head branches.
	onVal := result.Frontmatter["on"]
	hasPRT := frontmatterHasTrigger(onVal, "pull_request_target")
	hasPR := frontmatterHasTrigger(onVal, "pull_request")
	if hasPRT && !hasPR {
		// Mark the workflow as pull_request_target-only so ShouldGeneratePRCheckoutStep
		// suppresses the checkout_pr_branch.cjs step regardless of checkout configuration.
		workflowData.IsPullRequestTarget = true

		if !workflowData.CheckoutDisabled && len(workflowData.CheckoutConfigs) == 0 {
			if _, checkoutExplicitlySet := result.Frontmatter["checkout"]; !checkoutExplicitlySet {
				workflowBuilderLog.Print("Auto-disabling checkout for pull_request_target workflow")
				workflowData.CheckoutDisabled = true
			}
		}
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
