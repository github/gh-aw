package workflow

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/jsonutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/goccy/go-yaml"
)

var orchestratorWorkflowLog = logger.New("workflow:compiler_orchestrator_workflow")

// workflowBuildContext captures the shared state across parse setup, validation,
// and workflow population phases.
//
// setupWorkflowBuildContext must run before validateWorkflowBuildContext or
// populateWorkflowBuildContext. engineSetup, toolsResult, and workflowData stay
// nil until setup completes successfully.
type workflowBuildContext struct {
	cleanPath   string
	content     []byte
	frontmatter *parser.FrontmatterResult
	markdownDir string
	document    *aw.Document

	engineSetup  *engineSetupResult
	toolsResult  *toolsProcessingResult
	workflowData *WorkflowData
}

// ParseWorkflowFile parses a workflow markdown file and returns a WorkflowData structure.
// This is the main orchestration function that coordinates all compilation phases.
func (c *Compiler) ParseWorkflowFile(markdownPath string) (*WorkflowData, error) {
	c.configureGHESCompatibility()

	// Behavior-defined engines are contributed by a workflow's imports, so their
	// registry and catalog must not affect subsequent compilations.
	c.engineRegistry = NewEngineRegistry()
	c.engineCatalog = NewEngineCatalog(c.engineRegistry)
	c.engineCatalog.offline = c.verifyAuthorization

	orchestratorWorkflowLog.Printf("Starting workflow file parsing: %s", markdownPath)

	parseResult, err := c.parseFrontmatterSection(markdownPath)
	if err != nil {
		return nil, err
	}

	if err := validateParseResultWorkflowType(parseResult); err != nil {
		return nil, err
	}
	ctx := newWorkflowBuildContext(parseResult)
	if err := c.setupWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	if err := c.validateWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	if err := c.populateWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	orchestratorWorkflowLog.Printf("Workflow file parsing completed successfully: %s", markdownPath)
	return ctx.workflowData, nil
}

func validateParseResultWorkflowType(parseResult *frontmatterParseResult) error {
	if parseResult.isSharedWorkflow {
		return &SharedWorkflowError{Path: parseResult.cleanPath}
	}
	if parseResult.isRedirectOnly {
		return &RedirectOnlyWorkflowError{Path: parseResult.cleanPath, Target: parseResult.redirectTarget}
	}
	return nil
}

// newWorkflowBuildContext initializes build context from frontmatter parse results.
func newWorkflowBuildContext(parseResult *frontmatterParseResult) *workflowBuildContext {
	return &workflowBuildContext{
		cleanPath:   parseResult.cleanPath,
		content:     parseResult.content,
		frontmatter: parseResult.frontmatterResult,
		markdownDir: parseResult.markdownDir,
		document:    parseResult.document,
	}
}

// setupWorkflowBuildContext initializes engine/tools processing and builds base workflow data.
func (c *Compiler) setupWorkflowBuildContext(ctx *workflowBuildContext) error { //nolint:largefunc // Existing orchestration phase remains centralized.
	connectorConfigs, err := c.resolveWorkflowConnectors(ctx.frontmatter.Frontmatter)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := c.expandWorkflowConnectors(ctx.frontmatter.Frontmatter, connectorConfigs); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	engineSetup, err := c.resolveWorkflowEngine(ctx.frontmatter, ctx.cleanPath, ctx.content, ctx.markdownDir)
	if err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	if routing := engineSetup.engineConfig.ModelRouting; routing == nil || routing.requested == "" {
		if err := c.validateUniversalLLMConsumerModel(ctx.frontmatter.Frontmatter, engineSetup.agenticEngine); err != nil {
			return c.formatToolsProcessingError(ctx.cleanPath, err)
		}
	}
	if _, local := ctx.frontmatter.Frontmatter["runs-on"]; !local && engineSetup.importsResult.MergedRunsOn != nil {
		runsOn := engineSetup.importsResult.MergedRunsOn
		if err := validateRunsOnValue(runsOn); err != nil {
			return c.formatToolsProcessingError(ctx.cleanPath, fmt.Errorf("imported runner configuration: %w", err))
		}
		if err := validateRunsOn(map[string]any{"runs-on": runsOn}, ctx.cleanPath); err != nil {
			return err
		}
		ctx.frontmatter.Frontmatter["runs-on"] = runsOn
	}
	toolsResult, err := c.processToolsAndMarkdown(
		ctx.frontmatter,
		ctx.cleanPath,
		ctx.markdownDir,
		engineSetup.agenticEngine,
		engineSetup.engineSetting,
		engineSetup.importsResult,
	)
	if err != nil {
		var fcErr *frontmatterConfigError
		if errors.As(err, &fcErr) {
			return formatFrontmatterConfigError(ctx, fcErr)
		}
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	ctx.engineSetup = engineSetup
	ctx.toolsResult = toolsResult
	ctx.workflowData, err = c.buildInitialWorkflowData(ctx.frontmatter, toolsResult, engineSetup, engineSetup.importsResult)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := c.validateCopilotWebToolsSupport(engineSetup.agenticEngine, ctx.workflowData); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	ctx.workflowData.webFetchFallback = engineSetup.agenticEngine.UsesWebFetchFallback(ctx.workflowData)
	if usesWebFetchMCP(ctx.workflowData) && !isFirewallEnabled(ctx.workflowData) {
		return c.formatToolsProcessingError(ctx.cleanPath, NewValidationError(
			"tools.web-fetch", "web-fetch", "The built-in web fetch MCP server requires the AWF agent sandbox",
			"Enable the AWF sandbox:\n\nsandbox:\n  agent:\n    id: awf"))
	}
	if err := c.validateResolvedEngineEnvSecrets(ctx); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	if err := validateResolvedConnectorInference(ctx.workflowData, connectorConfigs, engineSetup.importsResult.MergedEnvSources); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	ctx.workflowData.WorkflowID = GetWorkflowIDFromPath(ctx.cleanPath)
	ctx.workflowData.Connectors = connectorConfigs
	ctx.workflowData.engineDefinition = c.engineCatalog.Get(engineSetup.engineSetting)
	ctx.workflowData.SourceDocument = ctx.document
	if config := ctx.workflowData.ParsedFrontmatter; config != nil && config.TokenBroker != nil {
		ctx.workflowData.TokenBrokerCopilotRequest = config.TokenBroker.CopilotRequest
		ctx.workflowData.TokenBrokerCopilotTask = config.TokenBroker.CopilotTask
		ctx.workflowData.TokenBrokerEnabled = config.TokenBroker.CopilotRequest || config.TokenBroker.CopilotTask
	}
	ctx.workflowData.TokenBrokerEnabled = ctx.workflowData.TokenBrokerEnabled ||
		usesTokenBrokerGitHubTool(ctx.workflowData) || usesTokenBrokerSafeOutputs(ctx.workflowData)
	resolveMaxDailyAICBackendIntoWorkflowData(ctx.workflowData, ctx.frontmatter.Frontmatter, engineSetup.importsResult.MergedMaxDailyAICredits)
	return nil
}

func (c *Compiler) formatEngineSetupError(ctx *workflowBuildContext, err error) error {
	if isFormattedCompilerError(err) {
		return err
	}
	engineLine := findFrontmatterFieldLine(ctx.frontmatter.FrontmatterLines, ctx.frontmatter.FrontmatterStart, "engine")
	if engineLine > 0 {
		contextLines := readSourceContextLines(ctx.content, engineLine)
		return formatCompilerErrorWithContext(ctx.cleanPath, engineLine, 1, "error", err.Error(), err, contextLines)
	}
	return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
}

func (c *Compiler) formatToolsProcessingError(cleanPath string, err error) error {
	if isFormattedCompilerError(err) {
		return err
	}
	return formatCompilerError(cleanPath, "error", err.Error(), err)
}

func formatFrontmatterConfigError(ctx *workflowBuildContext, fcErr *frontmatterConfigError) error {
	line, col := locateFrontmatterField(ctx.frontmatter, fcErr.field)
	return formatCompilerErrorWithContext(ctx.cleanPath, line, col, "error", fcErr.Error(), fcErr, readSourceContextLines(ctx.content, line))
}

func locateFrontmatterField(result *parser.FrontmatterResult, field string) (int, int) {
	if len(result.FrontmatterLines) > 0 && strings.Contains(field, ".") {
		builder := (&yaml.PathBuilder{}).Root()
		for seg := range strings.SplitSeq(field, ".") {
			builder = builder.Child(seg)
		}
		if node, err := builder.Build().ReadNode(strings.NewReader(strings.Join(result.FrontmatterLines, "\n"))); err == nil && node != nil && node.GetToken() != nil && node.GetToken().Position != nil {
			pos := node.GetToken().Position
			return result.FrontmatterStart + pos.Line - 1, pos.Column
		}
	}
	topField, _, _ := strings.Cut(field, ".")
	if line := result.FieldLines[topField]; line > 0 {
		return line, 1
	}
	if result.FrontmatterStart > 0 {
		return result.FrontmatterStart, 1
	}
	return 1, 1
}

// validateWorkflowBuildContext runs model, engine, and tool validations for the workflow.
func (c *Compiler) validateWorkflowBuildContext(ctx *workflowBuildContext) error {
	if err := validateProtectedSessionCaptureEvals(ctx.engineSetup.agenticEngine, ctx.workflowData.Evals); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.validateWorkflowModelAliasMap(ctx); err != nil {
		return err
	}
	c.warnCodexCopilotModelCompatibility(ctx.workflowData, ctx.cleanPath)
	c.warnEngineCannotResolveModelAlias(ctx.workflowData, ctx.cleanPath)
	c.warnCopilotIntegrationModelAvailability(ctx.workflowData, ctx.cleanPath)
	c.warnClaudeCopilotSettingsOverride(ctx.workflowData, ctx.cleanPath)
	c.warnUnknownConfiguredModels(ctx.workflowData, ctx.cleanPath)
	c.warnRoutedSubAgentModels(ctx.workflowData)
	if err := validateModelRouting(ctx.workflowData, ctx.engineSetup.agenticEngine.GetID()); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	if err := c.validateWorkflowEngineSettings(ctx.cleanPath, ctx.workflowData); err != nil {
		return err
	}
	return c.validateWorkflowToolConfigurations(ctx)
}

func validateProtectedSessionCaptureEvals(engine CodingAgentEngine, evals *EvalsConfig) error {
	behaviorEngine, ok := engine.(*BehaviorDefinedEngine)
	if !ok || !behaviorEngine.protectedSessionCaptureEnabled() || evals == nil || !evals.HasEvals() {
		return nil
	}
	return errors.New("engine.behaviors.execution.protected-session-capture is not supported with evals because the evals job runs a secondary engine invocation that reads evals.log; remove evals or disable protected-session-capture, for example:\nengine:\n  behaviors:\n    execution:\n      protected-session-capture: false")
}

func (c *Compiler) validateWorkflowModelAliasMap(ctx *workflowBuildContext) error {
	var engineModel string
	if ctx.workflowData.EngineConfig != nil {
		engineModel = ctx.workflowData.Model
	}
	// Imported alias maps get the same key and entry checks as the main workflow's.
	if ctx.engineSetup != nil && ctx.engineSetup.importsResult != nil {
		for _, imported := range ctx.engineSetup.importsResult.MergedModels {
			if err := c.validateUserModelAliases(imported, ctx.cleanPath); err != nil {
				return err
			}
		}
	}
	return c.validateModelAliasMap(ctx.workflowData.ModelMappings, extractMainModelAliases(ctx.frontmatter.Frontmatter), engineModel, ctx.cleanPath)
}

func (c *Compiler) validateWorkflowEngineSettings(cleanPath string, workflowData *WorkflowData) error {
	// Preserve legacy ParseWorkflowFile error precedence: return the first
	// engine-setting validation failure in the same order the monolithic
	// implementation executed these checks.
	checks := []func(*WorkflowData) error{
		c.validateRunInstallScripts,
		c.validateEngineVersion,
		c.validateEngineDurable,
		c.validatePlaywrightMode,
		c.validateLSPSupport,
		c.validateEngineHarnessScript,
		validateEngineFallbackModels,
		c.validateEngineDriver,
		c.validateEngineMCPSessionTimeout,
		c.validateEngineMCPToolTimeout,
		validateCopilotSDKEngineArgs,
		validateCopilotSDKPin,
		validateCopilotSDKModelCatalog,
		validatePiSubagents,
	}
	for _, check := range checks {
		if err := check(workflowData); err != nil {
			return fmt.Errorf("%s: %w", cleanPath, err)
		}
	}
	return nil
}

func (c *Compiler) validateWorkflowToolConfigurations(ctx *workflowBuildContext) error {
	if ctx.workflowData.InlinedImports && ctx.engineSetup.importsResult.AgentFile != "" {
		return formatCompilerError(ctx.cleanPath, "error",
			fmt.Sprintf("inlined-imports cannot be used with agent file imports: '%s'. "+
				"Agent files require runtime access and will not be resolved without sources. "+
				"Remove 'inlined-imports: true' or do not import agent files.",
				ctx.engineSetup.importsResult.AgentFile), nil)
	}
	if err := validateBashToolConfig(ctx.workflowData.ParsedTools, ctx.workflowData.Name); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateCLIProxyBashCompatibility(ctx.workflowData.Tools, ctx.workflowData.Name); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateGitHubToolConfig(ctx.workflowData.ParsedTools, ctx.workflowData.Name); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateGitHubReadOnly(ctx.workflowData.ParsedTools, ctx.workflowData.Name); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateGitHubGuardPolicy(ctx.workflowData.ParsedTools, ctx.workflowData.Name); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	emitGitHubLockdownGuardPolicyWarning(c, ctx.workflowData.ParsedTools, ctx.cleanPath)
	emitMinIntegrityNoneBashWarning(c, ctx.workflowData.ParsedTools, ctx.cleanPath)
	var gatewayConfig *MCPGatewayRuntimeConfig
	if ctx.workflowData.SandboxConfig != nil {
		gatewayConfig = ctx.workflowData.SandboxConfig.MCP
	}
	if err := validateIntegrityReactions(ctx.workflowData.ParsedTools, ctx.workflowData.Name, ctx.workflowData, gatewayConfig); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	return nil
}

// populateWorkflowBuildContext merges imported configuration and finalizes workflow data.
func (c *Compiler) populateWorkflowBuildContext(ctx *workflowBuildContext) error {
	c.attachSharedActionResolver(ctx.workflowData)
	if err := c.extractYAMLSections(ctx.frontmatter.Frontmatter, ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.mergeImportedWorkflowConfiguration(ctx); err != nil {
		return err
	}
	if err := c.processAndMergeSteps(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.processAndMergePreSteps(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.processAndMergePreAgentSteps(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.processAndMergePostSteps(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := injectSandboxedRunAWFInstall(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	c.processAndMergeServices(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult)
	ctx.workflowData.KnownActionCredentialEnvVars = DetectKnownCredentialLeakingActionsFromWorkflowData(ctx.workflowData)
	if err := c.extractAdditionalConfigurations(ctx.frontmatter.Frontmatter, ctx.toolsResult.tools, ctx.markdownDir, ctx.workflowData, ctx.engineSetup.importsResult, ctx.toolsResult.rawMainMarkdown, ctx.toolsResult.safeOutputs); err != nil {
		var validationErr *WorkflowValidationError
		if errors.As(err, &validationErr) && strings.HasPrefix(validationErr.Field, "tools.repo-memory") {
			fieldPath, pathErr := yaml.PathString("$." + validationErr.Field)
			if pathErr == nil {
				node, nodeErr := fieldPath.ReadNode(strings.NewReader(strings.Join(ctx.frontmatter.FrontmatterLines, "\n")))
				if nodeErr == nil && node != nil && node.GetToken() != nil && node.GetToken().Position != nil {
					position := node.GetToken().Position
					validationErr.File = ctx.cleanPath
					validationErr.Line = ctx.frontmatter.FrontmatterStart + position.Line - 1
					validationErr.Column = position.Column
				}
			}
			return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
		}
		return err
	}
	if err := validateSkipIfDecisionEngine(ctx.engineSetup.agenticEngine, ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.mergeImportedOnFields(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return err
	}
	ambientFolders, err := resolveAmbientFolders(ctx.frontmatter.Frontmatter, ctx.engineSetup.importsResult)
	if err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	ctx.workflowData.AmbientFolders = ambientFolders
	if err := c.processOnSectionAndFilters(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.cleanPath); err != nil {
		return err
	}
	if err := validateRouterModelValuePlacement(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	// runs-on is resolved only now, so explicit routing's host check runs here.
	if err := validateModelRoutingRuntimeCompatibility(ctx.workflowData); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	if err := c.validateConnectorAzureBoundary(ctx.workflowData); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	// Shared by every parse entry point so file, string, document, and Wasm
	// compilation resolve the implicit model-routing default identically.
	c.applyDefaultModelRouting(ctx)
	c.applyAutoModelRouting(ctx)
	c.applyDynamicModelRouting(ctx)
	if err := c.applyAdaptiveRouting(ctx); err != nil {
		return err
	}
	if err := c.validateConnectorInferenceConsumers(ctx.workflowData); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	return nil
}

func (c *Compiler) attachSharedActionResolver(workflowData *WorkflowData) {
	actionCache, actionResolver := c.ensureSharedActionCacheAndResolver()
	workflowData.Ctx = c.ctx
	workflowData.ActionCache = actionCache
	workflowData.ActionResolver = actionResolver
	workflowData.ActionPinWarnings = c.actionPinWarnings
	workflowData.ActionPinMappings = c.getActionPinMappings()
	workflowData.ActionPinPrefixes = c.getActionPinPrefixes()
	workflowData.ContainerPinMappings = c.getContainerPinMappings()
}

func hasExplicitConcurrencyGroup(frontmatter map[string]any) bool {
	concurrencyValue, ok := frontmatter["concurrency"]
	if !ok {
		return false
	}
	if concurrencyString, ok := concurrencyValue.(string); ok {
		return strings.TrimSpace(concurrencyString) != ""
	}
	concurrencyMap, ok := concurrencyValue.(map[string]any)
	if !ok {
		return false
	}
	groupValue, ok := concurrencyMap["group"]
	if !ok {
		return false
	}
	groupString, ok := groupValue.(string)
	return ok && strings.TrimSpace(groupString) != ""
}

func (c *Compiler) mergeImportedWorkflowConfiguration(ctx *workflowBuildContext) error {
	if err := c.mergeImportedCaches(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult.MergedCaches); err != nil {
		return fmt.Errorf("failed to merge cache from imports: %w", err)
	}
	if ctx.engineSetup.importsResult.MergedConcurrency != "" && !hasExplicitConcurrencyGroup(ctx.frontmatter.Frontmatter) {
		var importedConcurrency any
		if err := jsonutil.UnmarshalString(ctx.engineSetup.importsResult.MergedConcurrency, &importedConcurrency); err == nil {
			ctx.workflowData.Concurrency = c.extractTopLevelYAMLSection(map[string]any{"concurrency": importedConcurrency}, "concurrency")
		} else {
			orchestratorWorkflowLog.Printf("Skipping imported concurrency merge: invalid JSON: %v", err)
		}
	}
	if ctx.workflowData.ConcurrencyJobDiscriminator == "" {
		ctx.workflowData.ConcurrencyJobDiscriminator = ctx.engineSetup.importsResult.MergedJobDiscriminator
	}
	c.mergeImportedObservability(ctx.workflowData, ctx.engineSetup.importsResult.MergedObservability)
	if err := validateOTLPWorkloadIdentity(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := validateOTLPMetricsURLs(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := resolveOTLPMetadataReferences(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.mergeWorkflowEnv(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	c.injectOTLPConfig(ctx.workflowData)
	if len(ctx.engineSetup.importsResult.MergedFeatures) == 0 {
		return nil
	}
	mergedFeatures, err := c.MergeFeatures(ctx.workflowData.Features, ctx.engineSetup.importsResult.MergedFeatures)
	if err != nil {
		return fmt.Errorf("failed to merge features from imports: %w", err)
	}
	ctx.workflowData.Features = mergedFeatures
	return nil
}

// mergeImportedObservability merges imported OTLP config into raw frontmatter with main precedence.
func (c *Compiler) mergeImportedObservability(workflowData *WorkflowData, mergedObservability string) {
	if mergedObservability == "" || isOTLPDisabled(workflowData.RawFrontmatter) {
		return
	}
	var importedObs map[string]any
	if err := jsonutil.UnmarshalString(mergedObservability, &importedObs); err != nil {
		orchestratorWorkflowLog.Printf("Skipping imported observability merge: invalid JSON: %v", err)
		return
	}
	mainObs := extractRawObservabilityMap(workflowData.RawFrontmatter)
	mergedEndpoints, mainCount, importAdded := mergeRawOTLPEndpoints(mainObs, importedObs)
	mergedAttrs := mergeOTLPStringMaps(
		extractOTLPCustomAttributesFromObsMap(mainObs),
		extractOTLPCustomAttributesFromObsMap(importedObs),
	)
	mergedResourceAttrs := mergeOTLPStringMaps(
		extractOTLPResourceAttributesFromObsMap(mainObs),
		extractOTLPResourceAttributesFromObsMap(importedObs),
	)
	githubApp := extractRawOTLPGitHubAppMap(mainObs)
	if githubApp == nil {
		githubApp = extractRawOTLPGitHubAppMap(importedObs)
	}
	applyMergedRawObservability(
		workflowData.RawFrontmatter,
		mergedEndpoints,
		mergedAttrs,
		mergedResourceAttrs,
		githubApp,
		mainCount,
		importAdded,
	)
}

func extractRawObservabilityMap(rawFrontmatter map[string]any) map[string]any {
	if rawFrontmatter == nil {
		return nil
	}
	obs, ok := rawFrontmatter["observability"].(map[string]any)
	if !ok {
		return nil
	}
	return obs
}

func mergeRawOTLPEndpoints(mainObs map[string]any, importedObs map[string]any) (mergedEndpoints []any, mainCount int, importAdded int) {
	seen := make(map[string]struct {
	})
	for _, ep := range extractRawOTLPEndpointMaps(mainObs) {
		if url, ok := ep["url"].(string); ok && url != "" && !setutil.Contains(seen, url) {
			seen[url] = struct {
			}{}
			mergedEndpoints = append(mergedEndpoints, ep)
		}
	}
	mainCount = len(mergedEndpoints)
	for _, ep := range extractRawOTLPEndpointMaps(importedObs) {
		if url, ok := ep["url"].(string); ok && url != "" && !setutil.Contains(seen, url) {
			seen[url] = struct {
			}{}
			mergedEndpoints = append(mergedEndpoints, ep)
			importAdded++
		}
	}
	return mergedEndpoints, mainCount, importAdded
}

func applyMergedRawObservability(
	rawFrontmatter map[string]any,
	mergedEndpoints []any,
	mergedAttrs map[string]string,
	mergedResourceAttrs map[string]string,
	githubApp map[string]any,
	mainCount int,
	importAdded int,
) {
	if len(mergedEndpoints) == 0 && len(mergedAttrs) == 0 && len(mergedResourceAttrs) == 0 && githubApp == nil {
		return
	}
	newOTLP := map[string]any{}
	if len(mergedEndpoints) > 0 {
		newOTLP["endpoint"] = mergedEndpoints
	}
	if len(mergedAttrs) > 0 {
		newOTLP["attributes"] = mergedAttrs
	}
	if len(mergedResourceAttrs) > 0 {
		newOTLP["resource-attributes"] = mergedResourceAttrs
	}
	if githubApp != nil {
		newOTLP["github-app"] = githubApp
	}
	rawFrontmatter["observability"] = map[string]any{"otlp": newOTLP}
	orchestratorWorkflowLog.Printf("Merged OTLP endpoints into RawFrontmatter: %d from main workflow, %d from imports (%d total)", mainCount, importAdded, len(mergedEndpoints))
	if len(mergedAttrs) > 0 {
		orchestratorWorkflowLog.Printf("Merged %d custom OTLP attributes into RawFrontmatter", len(mergedAttrs))
	}
	if len(mergedResourceAttrs) > 0 {
		orchestratorWorkflowLog.Printf("Merged %d OTLP resource attributes into RawFrontmatter", len(mergedResourceAttrs))
	}
}

func (c *Compiler) mergeWorkflowEnv(frontmatter map[string]any, workflowData *WorkflowData, importsResult *parser.ImportsResult) error {
	topEnv := ExtractMapField(frontmatter, "env")
	var importedEnvJSON string
	if importsResult != nil {
		importedEnvJSON = importsResult.MergedEnv
	}

	mergedEnvMap, err := mergeEnv(topEnv, importedEnvJSON)
	if err != nil {
		return fmt.Errorf("failed to merge env from imports: %w", err)
	}
	if err := validateTopLevelEnvExpressions(mergedEnvMap); err != nil {
		return err
	}
	if frontmatterDeclaresImports(frontmatter) {
		if err := c.withEffectiveStrictMode(frontmatter, func() error {
			return c.validateEnvSecretsSection(map[string]any{"env": mergedEnvMap}, "env", nil)
		}); err != nil {
			return err
		}
	}
	if err := validateDeclarativeModelRoutingTarget(workflowData, mergedEnvMap); err != nil {
		return err
	}
	if len(mergedEnvMap) == 0 {
		return nil
	}
	if importedEnvJSON == "" {
		setMainWorkflowEnvSources(workflowData, topEnv)
	} else {
		workflowData.EnvSources = buildMergedEnvSources(mergedEnvMap, topEnv, importsResult.MergedEnvSources)
	}
	workflowData.Env = c.extractTopLevelYAMLSection(map[string]any{"env": mergedEnvMap}, "env")
	return nil
}

func setMainWorkflowEnvSources(workflowData *WorkflowData, topEnv map[string]any) {
	if len(topEnv) == 0 {
		return
	}
	envSources := make(map[string]string, len(topEnv))
	for key := range topEnv {
		envSources[key] = "(main workflow)"
	}
	workflowData.EnvSources = envSources
}

func buildMergedEnvSources(mergedEnv map[string]any, topEnv map[string]any, importedSources map[string]string) map[string]string {
	envSources := make(map[string]string, len(mergedEnv))
	for key := range mergedEnv {
		if _, inTop := topEnv[key]; inTop {
			envSources[key] = "(main workflow)"
		} else if src, ok := importedSources[key]; ok {
			envSources[key] = src
		}
	}
	return envSources
}

// extractAdditionalConfigurations extracts cache-memory, repo-memory, mcp-scripts, and safe-outputs configurations
func (c *Compiler) extractAdditionalConfigurations( //nolint:largefunc // Existing orchestration phase remains centralized; this change only adds SDK validation state.
	frontmatter map[string]any,
	tools map[string]any,
	markdownDir string,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
	markdown string,
	safeOutputs *SafeOutputsConfig,
) error {
	orchestratorWorkflowLog.Print("Extracting additional configurations")

	if repoMemory, ok := tools["repo-memory"]; ok && containsLegacyRepoMemoryLedger(repoMemory) {
		return errors.New("tools.repo-memory.ledger is no longer supported; migrate to tools.ledger")
	}

	// Extract cache-memory config and check for errors
	cacheMemoryConfig, err := c.extractCacheMemoryConfigFromMap(tools)
	if err != nil {
		return err
	}
	workflowData.CacheMemoryConfig = cacheMemoryConfig
	ensureCacheMemoryWritePaths(workflowData.SandboxConfig, cacheMemoryConfig)

	// Extract experimental drive-memory config and check for errors.
	toolsConfig, err := ParseToolsConfig(tools)
	if err != nil {
		return err
	}
	if err := resolveLedgerSchemas(toolsConfig.Ledger, markdownDir); err != nil {
		return err
	}
	driveMemoryConfig, err := c.extractDriveMemoryConfig(toolsConfig)
	if err != nil {
		return err
	}
	workflowData.DriveMemoryConfig = driveMemoryConfig

	// Extract repo-memory config and check for errors
	repoMemoryConfig, err := c.extractRepoMemoryConfig(toolsConfig, workflowData.WorkflowID)
	if err != nil {
		return err
	}
	if err := validateRepoMemoryBranchesNotReserved(repoMemoryConfig); err != nil {
		return err
	}
	workflowData.RepoMemoryConfig = repoMemoryConfig
	ensureRepoMemoryWritePaths(workflowData.SandboxConfig, repoMemoryConfig)
	workflowData.LedgerConfig = toolsConfig.Ledger
	if workflowData.LedgerConfig != nil && workflowData.LedgerConfig.Enabled() {
		if workflowData.CheckoutDisabled || workflowData.CheckoutSkipDefault || workflowData.Permissions == "permissions: {}" {
			return errors.New("tools.ledger requires the workflow repository checkout and contents: read permission")
		}
	}

	// Extract and process mcp-scripts and safe-outputs
	workflowData.Command, workflowData.CommandEvents, workflowData.CommandCentralized, workflowData.CommandPlaceholder = c.extractCommandConfig(frontmatter)
	workflowData.LabelCommand, workflowData.LabelCommandEvents, workflowData.LabelCommandDecentralized, workflowData.LabelCommandRemoveLabel = c.extractLabelCommandConfig(frontmatter)
	workflowData.Jobs = c.extractJobsFromFrontmatter(frontmatter)

	// Merge jobs from imported YAML workflows
	if importsResult.MergedJobs != "" && importsResult.MergedJobs != "{}" {
		mergedJobs, err := c.mergeJobsFromYAMLImports(workflowData.Jobs, importsResult.MergedJobs)
		if err != nil {
			return err
		}
		workflowData.Jobs = mergedJobs
	}

	workflowData.Roles = c.extractRoles(frontmatter)
	workflowData.Bots = expandBotNames(mergeBots(c.extractBots(frontmatter), importsResult.MergedBots))
	workflowData.LabelNames = c.extractLabelNames(frontmatter)
	workflowData.RateLimit = c.extractRateLimitConfig(frontmatter)
	workflowData.SkipRoles = mergeSkipRoles(c.extractSkipRoles(frontmatter), importsResult.MergedSkipRoles)
	workflowData.SkipBots = expandBotNames(mergeSkipBots(c.extractSkipBots(frontmatter), importsResult.MergedSkipBots))
	workflowData.SkipAuthorAssociations = c.extractSkipAuthorAssociations(frontmatter)
	workflowData.AllowBotAuthoredTriggerComment = c.extractAllowBotAuthoredTriggerComment(frontmatter)
	workflowData.ActivationGitHubToken = c.resolveActivationGitHubToken(frontmatter, importsResult)
	workflowData.ActivationGitHubApp = c.resolveActivationGitHubApp(frontmatter, importsResult)
	workflowData.TopLevelGitHubApp = resolveTopLevelGitHubApp(frontmatter, importsResult)

	// Use the already extracted output configuration
	workflowData.SafeOutputs = safeOutputs

	// comment-memory belongs under tools: next to cache-memory and repo-memory.
	workflowData.CommentMemoryConfig = c.extractCommentMemoryConfig(toolsConfig)
	if workflowData.LedgerConfig.hasCommentStorage() {
		if workflowData.CommentMemoryConfig == nil {
			return errors.New("tools.ledger storage: comment-memory requires tools.comment-memory")
		}
		target := workflowData.CommentMemoryConfig.Target
		if target != "" && target != "triggering" && target != "*" {
			number, err := strconv.Atoi(target)
			if err != nil || number <= 0 {
				return fmt.Errorf("tools.comment-memory.target value %q is not supported for comment-backed ledgers. Expected triggering, '*', or a literal positive issue/PR number. Example:\ntools:\n  comment-memory:\n    target: 42", target)
			}
			workflowData.CommentMemoryConfig.Target = strconv.Itoa(number)
		}
		if strings.Contains(workflowData.CommentMemoryConfig.TargetRepoSlug, "${{") {
			return fmt.Errorf("tools.comment-memory.target-repo value %q uses an expression. Expected a literal owner/repo for comment-backed ledgers. Example:\ntools:\n  comment-memory:\n    target-repo: github/gh-aw", workflowData.CommentMemoryConfig.TargetRepoSlug)
		}
	}

	// Extract mcp-scripts configuration
	workflowData.MCPScripts = c.extractMCPScriptsConfig(frontmatter)

	// Merge mcp-scripts from imports
	if len(importsResult.MergedMCPScripts) > 0 {
		workflowData.MCPScripts = c.mergeMCPScripts(workflowData.MCPScripts, importsResult.MergedMCPScripts)
	}

	// Extract safe-jobs from safe-outputs.jobs location
	topSafeJobs := extractSafeJobsFromFrontmatter(frontmatter)

	// Process @include directives to extract additional safe-outputs configurations
	includedSafeOutputsConfigs, err := parser.ExpandIncludesForSafeOutputs(markdown, markdownDir, c.getSharedImportCache())
	if err != nil {
		return fmt.Errorf("failed to expand includes for safe-outputs: %w", err)
	}

	// Combine imported safe-outputs with included safe-outputs
	var allSafeOutputsConfigs []string
	if len(importsResult.MergedSafeOutputs) > 0 {
		allSafeOutputsConfigs = append(allSafeOutputsConfigs, importsResult.MergedSafeOutputs...)
	}
	if len(includedSafeOutputsConfigs) > 0 {
		allSafeOutputsConfigs = append(allSafeOutputsConfigs, includedSafeOutputsConfigs...)
	}

	// Merge safe-jobs from all safe-outputs configurations (imported and included)
	includedSafeJobs, err := c.mergeSafeJobsFromIncludedConfigs(topSafeJobs, allSafeOutputsConfigs)
	if err != nil {
		return fmt.Errorf("failed to merge safe-jobs from includes: %w", err)
	}

	// Merge app configuration from included safe-outputs configurations
	includedApp, err := c.mergeAppFromIncludedConfigs(workflowData.SafeOutputs, allSafeOutputsConfigs)
	if err != nil {
		return fmt.Errorf("failed to merge app from includes: %w", err)
	}

	// Ensure SafeOutputs exists and populate the Jobs field with merged jobs
	if workflowData.SafeOutputs == nil && len(includedSafeJobs) > 0 {
		workflowData.SafeOutputs = &SafeOutputsConfig{}
	}
	// Always use the merged includedSafeJobs as it contains both main and imported jobs
	if workflowData.SafeOutputs != nil && len(includedSafeJobs) > 0 {
		workflowData.SafeOutputs.Jobs = includedSafeJobs
	}

	// Populate the App field if it's not set in the top-level workflow but is in an included config
	if workflowData.SafeOutputs != nil && !workflowData.SafeOutputs.TokenBroker && workflowData.SafeOutputs.GitHubApp == nil && includedApp != nil {
		workflowData.SafeOutputs.GitHubApp = includedApp
	}

	// Merge safe-outputs types from imports.
	// Pass the raw safe-outputs map from frontmatter so MergeSafeOutputs can distinguish
	// between types the user explicitly configured and types that were auto-defaulted by
	// extractSafeOutputsConfig. Without this, auto-defaults (e.g. threat-detection) would
	// prevent imported configurations for those types from being merged.
	rawSafeOutputsMap, ok := frontmatter["safe-outputs"].(map[string]any)
	if !ok {
		rawSafeOutputsMap = nil
	}
	mergedSafeOutputs, err := c.MergeSafeOutputs(workflowData.SafeOutputs, allSafeOutputsConfigs, rawSafeOutputsMap)
	if err != nil {
		return fmt.Errorf("failed to merge safe-outputs from imports: %w", err)
	}
	workflowData.SafeOutputs = mergedSafeOutputs
	if err := c.attachConnectorInputSchemas(workflowData); err != nil {
		return err
	}
	if workflowData.SafeOutputs == nil && workflowData.LedgerConfig != nil && workflowData.LedgerConfig.Enabled() {
		workflowData.SafeOutputs = &SafeOutputsConfig{}
	}

	// Force-disable threat detection when samples replay is active. This mirrors the
	// force-disable in extractSafeOutputsConfig, but is re-applied here because
	// workflowData.UseSamples can become true only after imported `features.samples: true`
	// is folded in (see samplesEnabledFromImports), which happens after the main
	// frontmatter's safe-outputs were first extracted.
	if workflowData.UseSamples && workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil {
		orchestratorWorkflowLog.Print("Disabling threat-detection because samples replay is enabled (via imports)")
		workflowData.SafeOutputs.ThreatDetection = nil
	}

	// Apply default threat detection when safe-outputs came entirely from imports/includes
	// (i.e. the main frontmatter has no safe-outputs: section). In this case the merge
	// produces a non-nil SafeOutputs but leaves ThreatDetection nil, which would suppress
	// the detection gate on the safe_outputs job. Mirroring the behaviour of
	// extractSafeOutputsConfig for direct frontmatter declarations, we enable detection by
	// default unless any imported config explicitly sets threat-detection: false.
	if safeOutputs == nil && workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection == nil {
		if !isThreatDetectionExplicitlyDisabledInConfigs(allSafeOutputsConfigs) {
			orchestratorWorkflowLog.Print("Applying default threat-detection for safe-outputs assembled from imports/includes")
			workflowData.SafeOutputs.ThreatDetection = &ThreatDetectionConfig{}
		}
	}

	// Auto-inject create-issues if safe-outputs is configured but has no non-builtin outputs.
	// This ensures every workflow with safe-outputs has at least one meaningful action handler.
	applyDefaultCreateIssue(workflowData)
	if err := c.applyRepoSafeOutputAuthorization(workflowData); err != nil {
		return err
	}
	if err := resolveWorkflowSafeOutputAuthorizations(workflowData); err != nil {
		return err
	}

	// Apply the top-level github-app as a fallback for all nested github-app token minting operations.
	// This runs last so that all section-specific configurations have been resolved first.
	applyTopLevelGitHubAppFallbacks(workflowData)
	workflowData.TokenBrokerEnabled = workflowData.TokenBrokerEnabled ||
		usesTokenBrokerGitHubTool(workflowData) || usesTokenBrokerSafeOutputs(workflowData)

	frontmatter, err = mergeImportedExperimentBrokerSettings(frontmatter, importsResult.MergedExperiments)
	if err != nil {
		return err
	}
	// Extract experiments configuration once; derive the simple variants map from the configs.
	workflowData.ExperimentConfigs = extractExperimentConfigsFromFrontmatter(frontmatter)
	workflowData.Experiments = experimentVariantsFromConfigs(workflowData.ExperimentConfigs)
	workflowData.ExperimentsStorage = extractExperimentsStorageFromFrontmatter(frontmatter)
	if experiments, ok := frontmatter["experiments"].(map[string]any); ok {
		if raw, exists := experiments["broker-url"]; exists {
			var valid bool
			workflowData.ExperimentsBrokerURL, valid = raw.(string)
			if !valid || workflowData.ExperimentsBrokerURL == "" {
				return errors.New("experiments.broker-url must be a non-empty string")
			}
		}
	}
	if err := validateExperimentBrokerURL(workflowData.ExperimentsBrokerURL); err != nil {
		return err
	}

	// Rewrite ${{ experiments.<name> }} references that ended up in engine.model (e.g.
	// `engine: { model: ${{ experiments.model }} }`) so the compiled workflow reads the
	// variant from the activation job's output instead of the non-existent `experiments`
	// context. Most consumers (agent job model env vars, GH_AW_ENGINE_MODEL, etc.) run in
	// jobs downstream of activation, so they resolve via `needs.activation.outputs.<name>`.
	// The one exception (the activation job's own info step) rewrites this again locally.
	// RewriteExperimentsReferenceForDownstreamJobs is a no-op when there are no experiments
	// or workflowData.Model is empty, so no extra guard is needed here.
	workflowData.Model = RewriteExperimentsReferenceForDownstreamJobs(workflowData.Model, workflowData.Experiments)

	// Extract BinEval evals configuration.
	evalsConfig, err := c.parseEvalsFromFrontmatter(frontmatter)
	if err != nil {
		return fmt.Errorf("invalid evals configuration: %w", err)
	}
	workflowData.Evals = evalsConfig
	workflowData.SkipIfDecision, err = parseSkipIfDecision(frontmatter)
	if err != nil {
		return err
	}
	if len(workflowData.SkipIfDecision) > 0 && !isFirewallEnabled(workflowData) {
		return errors.New("skip-if-decision requires the AWF agent sandbox: enable sandbox.agent or remove skip-if-decision")
	}

	// Extract deterministic graders configuration, including graders contributed by imports.
	gradersFrontmatter, err := mergeImportedGradersFrontmatter(frontmatter, importsResult.MergedGraders)
	if err != nil {
		return fmt.Errorf("failed to merge graders from imports: %w", err)
	}
	gradersConfig, err := c.parseGradersFromFrontmatter(gradersFrontmatter)
	if err != nil {
		return fmt.Errorf("invalid graders configuration: %w", err)
	}
	workflowData.Graders = gradersConfig
	if err := validateExperimentMetricReferences(workflowData.ExperimentConfigs, workflowData.Evals, workflowData.Graders); err != nil {
		return fmt.Errorf("invalid experiments configuration: %w", err)
	}

	return nil
}

// mergeImportedOnFields copies import-safe on.* fields from imports into the main workflow frontmatter.
// Top-level on.* fields in the main workflow always take precedence.
func (c *Compiler) mergeImportedOnFields(frontmatter map[string]any, workflowData *WorkflowData, importsResult *parser.ImportsResult) error {
	if importsResult == nil {
		return nil
	}

	onMap := ensureOnMap(frontmatter)
	if onMap == nil {
		return nil
	}

	if _, exists := onMap["skip-if-match"]; !exists && importsResult.MergedSkipIfMatch != "" {
		var value any
		if err := jsonutil.UnmarshalString(importsResult.MergedSkipIfMatch, &value); err != nil {
			return fmt.Errorf("failed to parse imported on.skip-if-match value: %w", err)
		}
		onMap["skip-if-match"] = value
		if workflowData != nil && workflowData.ParsedFrontmatter != nil {
			if workflowData.ParsedFrontmatter.On == nil {
				workflowData.ParsedFrontmatter.On = make(map[string]any)
			}
			workflowData.ParsedFrontmatter.On["skip-if-match"] = value
		}
	}

	if _, exists := onMap["skip-if-no-match"]; !exists && importsResult.MergedSkipIfNoMatch != "" {
		var value any
		if err := jsonutil.UnmarshalString(importsResult.MergedSkipIfNoMatch, &value); err != nil {
			return fmt.Errorf("failed to parse imported on.skip-if-no-match value: %w", err)
		}
		onMap["skip-if-no-match"] = value
		if workflowData != nil && workflowData.ParsedFrontmatter != nil {
			if workflowData.ParsedFrontmatter.On == nil {
				workflowData.ParsedFrontmatter.On = make(map[string]any)
			}
			workflowData.ParsedFrontmatter.On["skip-if-no-match"] = value
		}
	}

	return nil
}

func ensureOnMap(frontmatter map[string]any) map[string]any {
	if frontmatter == nil {
		return nil
	}
	onValue, exists := frontmatter["on"]
	if !exists {
		on := make(map[string]any)
		frontmatter["on"] = on
		return on
	}
	onMap, ok := onValue.(map[string]any)
	if ok {
		return onMap
	}
	return nil
}

// processOnSectionAndFilters processes the on section configuration and applies various filters
func (c *Compiler) processOnSectionAndFilters( //nolint:largefunc // Existing orchestration phase remains centralized; unrelated to SDK tool catalog changes.
	frontmatter map[string]any,
	workflowData *WorkflowData,
	cleanPath string,
) error {
	orchestratorWorkflowLog.Print("Processing on section and filters")

	var err error
	workflowData.IssueStatusFilter, err = extractIssueStatusFilter(frontmatter)
	if err != nil {
		return err
	}
	frontmatter, err = c.processWebhookTriggers(frontmatter, workflowData)
	if err != nil {
		return err
	}

	// Process stop-after configuration from the on: section
	if err := c.processStopAfterConfiguration(frontmatter, workflowData, cleanPath); err != nil {
		return err
	}

	// Process skip-if-match configuration from the on: section
	if err := c.processSkipIfMatchConfiguration(frontmatter, workflowData); err != nil {
		return err
	}

	// Process skip-if-no-match configuration from the on: section
	if err := c.processSkipIfNoMatchConfiguration(frontmatter, workflowData); err != nil {
		return err
	}

	// Process skip-if-check-failing configuration from the on: section
	if err := c.processSkipIfCheckFailingConfiguration(frontmatter, workflowData); err != nil {
		return err
	}

	// Process manual-approval configuration from the on: section
	if err := c.processManualApprovalConfiguration(frontmatter, workflowData); err != nil {
		return err
	}

	// Parse the "on" section for command triggers, reactions, and other events
	if err := c.parseOnSection(frontmatter, workflowData, cleanPath); err != nil {
		return err
	}

	// Apply defaults
	if err := c.applyDefaults(workflowData, cleanPath); err != nil {
		return err
	}

	// Apply pull request draft filter if specified
	c.applyPullRequestDraftFilter(workflowData, frontmatter)

	// Apply pull request fork filter if specified
	c.applyPullRequestForkFilter(workflowData, frontmatter)

	// Apply pull request stack filter (default: latest stacked PR only)
	c.applyPullRequestStackFilter(workflowData, frontmatter)

	// Apply label filter if specified
	c.applyLabelFilter(workflowData, frontmatter)

	// Extract on.steps for pre-activation step injection
	onSteps, err := extractOnSteps(frontmatter)
	if err != nil {
		return err
	}

	// Apply action pinning to on.steps
	if len(onSteps) > 0 {
		anySteps := make([]any, len(onSteps))
		for i, s := range onSteps {
			anySteps[i] = s //nolint:uncheckedsliceindex // anySteps is allocated with len(onSteps).
		}
		typedSteps, convErr := SliceToSteps(anySteps)
		if convErr == nil {
			typedSteps, convErr = applyActionPinsToTypedSteps(typedSteps, workflowData)
			if convErr != nil {
				return fmt.Errorf("on.steps: %w", convErr)
			}
			for i, s := range typedSteps {
				onSteps[i] = s.ToMap() //nolint:uncheckedsliceindex // Conversion and pinning preserve the onSteps length.
			}
		} else {
			orchestratorWorkflowLog.Printf("Failed to convert on.steps to typed steps for action pinning: %v", convErr)
		}
	}

	workflowData.OnSteps = onSteps

	// Extract on.permissions for pre-activation job permissions
	workflowData.OnPermissions = extractOnPermissions(frontmatter)

	// Extract on.needs for pre-activation/activation job dependencies
	onNeeds, err := extractOnNeeds(frontmatter)
	if err != nil {
		return err
	}
	workflowData.OnNeeds = onNeeds

	// Extract on.restore-memory to opt in to pre-activation memory restore for on.steps.
	onRestoreMemory, err := extractOnRestoreMemory(frontmatter)
	if err != nil {
		return err
	}
	workflowData.OnRestoreMemory = onRestoreMemory

	return nil
}
