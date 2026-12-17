package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/model"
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
	skills      skills.Config
	schedules   scheduleAnnotations

	engineSetup  *engineSetupResult
	toolsResult  *toolsProcessingResult
	workflowData *WorkflowData
}

// ParseWorkflowFile resolves a workflow and its imports without building jobs.
func (c *Compiler) ParseWorkflowFile(markdownPath string) (*WorkflowData, error) {
	return c.parseFile(c.inputsFor(markdownPath))
}

func (c *Compiler) parseFile(file fileInputs) (*WorkflowData, error) {
	resolver := c.workflowResolver(file)
	defer c.acceptResolution(resolver)

	data, err := resolver.parseWorkflowFile(file.path)
	// Formatted import diagnostics intentionally omit the underlying error chain.
	if cancelErr := resolver.requestContext().Err(); cancelErr != nil {
		return nil, cancelErr
	}
	return data, err
}

func (c *Compiler) workflowResolver(file fileInputs) *Compiler {
	c.configureGHESCompatibility()
	cache := c.getSharedImportCache()
	cache.SetContext(file.ctx)
	c.importRequestBound = true

	r := c.sourceResolver(file.path, cache)
	r.workflowIdentifier, r.repositorySlug = file.identifier, file.repositorySlug
	r.stringInput, r.inlinePrompt = c.stringInput, c.inlinePrompt
	r.engineBinding = c.engineBinding
	r.configuredModelValidator = c.configuredModelValidator
	r.dryRun, r.forceStaged, r.trialMode = c.dryRun, c.forceStaged, c.trialMode
	r.useSamples, r.refreshStopTime = c.useSamples, c.refreshStopTime
	r.defaultGHHost, r.repositoryPins = c.defaultGHHost, c.repositoryPins
	r.ghesArtifactCompat, r.skipValidation = c.ghesArtifactCompat, c.skipValidation
	r.allowActionRefs, r.actionMode = c.allowActionRefs, c.actionMode
	r.actionCache, r.actionResolver, r.actionPinWarnings = c.actionCache, c.actionResolver, c.actionPinWarnings
	r.forceRefreshActionPins, r.actionCacheCleared = c.forceRefreshActionPins, c.actionCacheCleared
	r.featureUsage, r.tipsShown = make(map[string]int), c.tipsShown
	r.worker = c.worker
	if r.worker != nil {
		// Keep the same disk cache and authorization evidence, but observe
		// includes alongside this parse's other reads.
		imports := *cache
		imports.SetLocalIncludeObserver(r.workflowReads.recordRuntimeImport)
		r.importCache = &imports
		if file.path != "" {
			r.workflowReads.recordPath(file.path)
		}
	}
	return r
}

// Failed parses contribute notices and reads too.
func (c *Compiler) acceptResolution(r *Compiler) {
	c.importRequestBound = false
	c.importCache.SetContext(c.ctx)
	c.actionCache, c.actionResolver, c.actionCacheCleared = r.actionCache, r.actionResolver, r.actionCacheCleared
	c.addFileContribution(r.fileContribution)
	c.diagnostics = append(c.diagnostics, r.diagnostics...)
	r.collectWorkflowReads()
	c.workflowReads = r.workflowReads
}

func (c *Compiler) parseWorkflowFile(markdownPath string) (*WorkflowData, error) {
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
	c.ensureSharedActionCacheAndResolver()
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
		skills:      parseResult.skills,
		schedules:   parseResult.schedules,
	}
}

// setupWorkflowBuildContext initializes engine/tools processing and builds base workflow data.
func (c *Compiler) setupWorkflowBuildContext(ctx *workflowBuildContext) error { //nolint:largefunc // Existing orchestration phase remains centralized.
	// After schema validation, expand normalized connectors into native MCP
	// servers, safe outputs, and engine config before downstream consumers run.
	connectorConfigs, err := c.resolveWorkflowConnectors(ctx.frontmatter.Frontmatter)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := c.expandWorkflowConnectors(ctx.frontmatter.Frontmatter, connectorConfigs); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	engineSetup, err := c.resolveWorkflowEngine(ctx.frontmatter, ctx.cleanPath, ctx.content, ctx.markdownDir, connectorConfigs)
	if err != nil {
		var fcErr *frontmatterConfigError
		if errors.As(err, &fcErr) {
			return formatFrontmatterConfigError(ctx, fcErr)
		}
		return c.formatEngineSetupError(ctx, err)
	}
	if routing := engineSetup.engineConfig.ModelRouting; routing == nil || routing.Requested == "" {
		if err := c.validateUniversalLLMConsumerModelConfig(engineSetup.mainEngine.config, engineSetup.mainEngine.model, engineSetup.agenticEngine); err != nil {
			return c.formatToolsProcessingError(ctx.cleanPath, err)
		}
	}
	if runsOn, fromImport := resolveEffectiveRunsOn(ctx.frontmatter.Frontmatter, engineSetup.importsResult.Frontmatters); fromImport {
		if err := validateRunsOnValue(runsOn); err != nil {
			return c.formatToolsProcessingError(ctx.cleanPath, fmt.Errorf("imported runner configuration: %w", err))
		}
		if err := validateRunsOn(map[string]any{"runs-on": runsOn}, ctx.cleanPath); err != nil {
			return err
		}
	}
	frontmatter := ctx.frontmatter.Frontmatter
	imports := engineSetup.importsResult.Frontmatters
	workflowPolicy, err := resolveWorkflowPolicy(frontmatter, imports)
	if err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	prompt, err := decodePromptConfig(frontmatter["inlined-imports"])
	if err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	metadata, err := resolveWorkflowMetadata(frontmatter["metadata"], imports)
	if err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	pullPolicy, err := sandbox.DecodeDockerImagePullPolicy(frontmatter["docker-image-pull-policy"])
	if err != nil {
		return formatFrontmatterConfigError(ctx, &frontmatterConfigError{field: "docker-image-pull-policy", cause: err})
	}
	app, err := resolveTopLevelGitHubApp(frontmatter["github-app"], imports)
	if err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	toolsResult, err := c.processToolsAndMarkdown(
		ctx.frontmatter,
		ctx.cleanPath,
		ctx.markdownDir,
		engineSetup,
		prompt.InlinedImports,
	)
	if err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	ctx.engineSetup = engineSetup
	ctx.toolsResult = toolsResult
	ctx.workflowData, err = c.buildInitialWorkflowData(ctx.frontmatter, toolsResult, engineSetup, engineSetup.importsResult, prompt)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	ctx.workflowData.WorkflowPolicy = workflowPolicy
	ctx.workflowData.Metadata = metadata
	ctx.workflowData.Sandbox.DockerImagePullPolicy = pullPolicy
	ctx.workflowData.GitHubApp = app
	ctx.workflowData.Skills = ctx.skills
	if err := c.resolveCheckout(ctx.frontmatter.Frontmatter, ctx.workflowData, engineSetup.importsResult); err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	if err := c.validateCopilotWebToolsSupport(engineSetup.agenticEngine, ctx.workflowData); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	ctx.workflowData.WebFetchFallback = engineSetup.agenticEngine.UsesWebFetchFallback(workflowEngineSettings(ctx.workflowData))
	if usesWebFetchMCP(ctx.workflowData) && !isFirewallEnabled(ctx.workflowData) {
		return c.formatToolsProcessingError(ctx.cleanPath, NewValidationError(
			"tools.web-fetch", "web-fetch", "The built-in web fetch MCP server requires the AWF agent sandbox",
			"Enable the AWF sandbox:\n\nsandbox:\n  agent:\n    id: awf"))
	}
	resolution := engineResolution{c, engineSetup.engines}
	if err := resolution.validateResolvedEngineEnvSecrets(ctx); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	ctx.workflowData.Connectors.Resolved = connectorConfigs
	if err := validateResolvedConnectorInference(ctx.workflowData, collectImportedEnvSources(engineSetup.importsResult.Frontmatters)); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	ctx.workflowData.WorkflowID = GetWorkflowIDFromPath(ctx.cleanPath)
	ctx.workflowData.EngineDefinitions = engineSetup.engines.workflowEngineDefinitions(c.baseCatalog, engineSetup.engineSetting)
	ctx.workflowData.Document.Source = model.NewSourceDocument(ctx.document)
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

func (c *Compiler) formatWorkflowSettingsError(ctx *workflowBuildContext, err error) error {
	var fcErr *frontmatterConfigError
	if errors.As(err, &fcErr) {
		return formatFrontmatterConfigError(ctx, fcErr)
	}
	return c.formatToolsProcessingError(ctx.cleanPath, err)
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
	if err := c.validateWorkflowModelAliasMap(ctx); err != nil {
		return err
	}
	c.warnCodexCopilotModelCompatibility(ctx.workflowData, ctx.cleanPath)
	c.warnEngineCannotResolveModelAlias(ctx.workflowData, ctx.cleanPath)
	c.warnCopilotIntegrationModelAvailability(ctx.workflowData, ctx.cleanPath)
	c.warnClaudeCopilotSettingsOverride(ctx.workflowData, ctx.cleanPath)
	c.warnUnknownConfiguredModels(ctx.workflowData, ctx.cleanPath)
	c.warnRoutedSubAgentModels(ctx.workflowData)
	if err := validateModelRoutingWithCache(ctx.workflowData, ctx.engineSetup.agenticEngine.GetID(), c.actionCache); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	resolution := engineResolution{c, ctx.engineSetup.engines}
	if err := resolution.validateWorkflowEngineSettings(ctx.cleanPath, ctx.workflowData); err != nil {
		return err
	}
	return c.validateWorkflowToolConfigurations(ctx)
}

func validateProtectedSessionCaptureEvals(engine CodingAgentEngine, cfg evals.Config) error {
	if !engineHasProtectedSessionCapture(engine) || !cfg.HasEvals() {
		return nil
	}
	return errors.New("engine.behaviors.execution.protected-session-capture is not supported with evals; remove evals or disable protected-session-capture, for example:\nengine:\n  behaviors:\n    execution:\n      protected-session-capture: false")
}

func (c *Compiler) validateWorkflowModelAliasMap(ctx *workflowBuildContext) error {
	var engineModel string
	if ctx.workflowData.Engine != nil {
		engineModel = ctx.workflowData.Model
	}
	// Imported alias maps get the same key and entry checks as the main workflow's.
	for _, imported := range ctx.workflowData.ModelPolicy.ImportedAliases {
		if err := c.validateUserModelAliases(imported, ctx.cleanPath); err != nil {
			return err
		}
	}
	return c.validateModelAliasMap(ctx.workflowData.ModelPolicy.Aliases, ctx.workflowData.ModelPolicy.MainAliases, engineModel, ctx.cleanPath)
}

func (c engineResolution) validateWorkflowEngineSettings(cleanPath string, workflowData *WorkflowData) error {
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
		func(data *WorkflowData) error { return validateEngineFallbackModelsWithPins(data, c.enginePins()) },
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
	if ctx.workflowData.Prompt.InlinedImports && ctx.engineSetup.importsResult.AgentFile != "" {
		return formatCompilerError(ctx.cleanPath, "error",
			fmt.Sprintf("inlined-imports cannot be used with agent file imports: '%s'. "+
				"Agent files require runtime access and will not be resolved without sources. "+
				"Remove 'inlined-imports: true' or do not import agent files.",
				ctx.engineSetup.importsResult.AgentFile), nil)
	}
	if err := validateBashToolConfig(ctx.workflowData.Tools, ctx.workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateCLIProxyBashCompatibility(ctx.workflowData.Tools, ctx.workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateGitHubToolConfig(ctx.workflowData.Tools, ctx.workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateGitHubReadOnly(ctx.workflowData.Tools, ctx.workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := validateGitHubGuardPolicy(ctx.workflowData.Tools, ctx.workflowData.DisplayName); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	emitGitHubLockdownGuardPolicyWarning(c, ctx.workflowData.Tools, ctx.cleanPath)
	emitMinIntegrityNoneBashWarning(c, ctx.workflowData.Tools, ctx.cleanPath)
	if err := validateIntegrityReactions(ctx.workflowData.Tools, ctx.workflowData.DisplayName, ctx.workflowData, ctx.workflowData.Sandbox.MCP); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	return nil
}

// populateWorkflowBuildContext merges imported configuration and finalizes workflow data.
func (c *Compiler) populateWorkflowBuildContext(ctx *workflowBuildContext) error {
	if err := c.extractYAMLSections(ctx.frontmatter.Frontmatter, ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	triggers := &ctx.workflowData.Triggers
	triggers.YAML = ctx.schedules.addFriendlyScheduleComments(triggers.YAML)
	triggers.ScheduleSources = ctx.schedules.sources
	if err := c.resolveSettingsFeatures(ctx); err != nil {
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
	if err := c.sandboxedSteps.injectSandboxedRunAWFInstall(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	ctx.workflowData.SandboxedAgentStepCount = c.sandboxedSteps.count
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
	if err := c.resolveTokenBroker(ctx.frontmatter.Frontmatter, ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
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
	c.applySizeAliasRouting(ctx.workflowData)
	c.applyDynamicModelRouting(ctx)
	if err := c.validateAdaptiveRouting(ctx); err != nil {
		return err
	}
	if err := c.validateConnectorInferenceConsumers(ctx.workflowData); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	if err := validateSubagentModelRouting(ctx.workflowData, ctx.engineSetup.agenticEngine.GetID()); err != nil {
		return c.formatEngineSetupError(ctx, err)
	}
	return nil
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
	if err := c.mergeImportedCaches(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult.Frontmatters); err != nil {
		return fmt.Errorf("failed to merge cache from imports: %w", err)
	}
	if runsOn, fromImport := resolveEffectiveRunsOn(ctx.frontmatter.Frontmatter, ctx.engineSetup.importsResult.Frontmatters); fromImport {
		ctx.workflowData.RunsOn = c.extractTopLevelYAMLSection(map[string]any{"runs-on": runsOn}, "runs-on")
		ctx.workflowData.AgentImageRunner = formatAgentImageRunnerIdentifier(runsOn)
	}
	if ctx.workflowData.ConcurrencyJobDiscriminator == "" {
		ctx.workflowData.ConcurrencyJobDiscriminator = resolveImportedConcurrencyJobDiscriminator(ctx.engineSetup.importsResult.Frontmatters)
	}
	if err := validateOTLPWorkloadIdentity(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := validateOTLPMetricsURLs(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.mergeWorkflowEnv(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.engineSetup.importsResult); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	c.injectOTLPConfig(ctx.workflowData)
	return nil
}

func (c *Compiler) mergeWorkflowEnv(frontmatter map[string]any, workflowData *WorkflowData, importsResult *parser.ImportsResult) error {
	topEnv := ExtractMapField(frontmatter, "env")
	var frontmatters []parser.ImportedFrontmatter
	if importsResult != nil {
		frontmatters = importsResult.Frontmatters
	}

	mergedEnvMap, err := mergeEnv(topEnv, frontmatters)
	if err != nil {
		return fmt.Errorf("failed to merge env from imports: %w", err)
	}
	if err := validateTopLevelEnvExpressions(mergedEnvMap); err != nil {
		return err
	}
	if frontmatterDeclaresImports(frontmatter) {
		if err := c.withStrictMode(c.workflowStrict(workflowData), func() error {
			return c.validateEnvSecretsSection(map[string]any{"env": mergedEnvMap}, "env", nil)
		}); err != nil {
			return err
		}
	}
	if err := validateDeclarativeModelRoutingTarget(workflowData, mergedEnvMap); err != nil {
		return err
	}
	if err := validateSubagentRoutingEnv(workflowData, mergedEnvMap); err != nil {
		return err
	}
	if len(mergedEnvMap) == 0 {
		return nil
	}
	envSources := collectImportedEnvSources(frontmatters)
	if envSources == nil {
		envSources = make(map[string]string, len(topEnv))
	}
	for key := range topEnv {
		envSources[key] = "(main workflow)"
	}
	workflowData.Env.Sources = envSources
	workflowData.Env.YAML = c.extractTopLevelYAMLSection(map[string]any{"env": mergedEnvMap}, "env")
	return nil
}

// extractAdditionalConfigurations extracts cache-memory, repo-memory, and safe-outputs configurations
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

	if err := c.resolveMemory(tools, markdownDir, workflowData); err != nil {
		return err
	}

	// Extract and process jobs and safe-outputs
	workflowData.Jobs = c.extractJobsFromFrontmatter(frontmatter)

	// Merge jobs from imported Markdown and YAML workflows
	mergedJobs, err := c.mergeJobsFromImports(workflowData.Jobs, importsResult)
	if err != nil {
		return err
	}
	workflowData.Jobs = mergedJobs

	// Use the already extracted output configuration
	workflowData.SafeOutputs = safeOutputs

	// Reuse the already-decoded top-level safe-jobs when merging imported/included jobs.
	var topSafeJobs map[string]*SafeJobConfig
	if workflowData.SafeOutputs != nil {
		topSafeJobs = workflowData.SafeOutputs.Jobs
	}

	// Process @include directives to extract additional safe-outputs configurations
	includedSafeOutputsConfigs, err := parser.ExpandIncludesForSafeOutputs(markdown, markdownDir, c.getSharedImportCache())
	if err != nil {
		return fmt.Errorf("failed to expand includes for safe-outputs: %w", err)
	}

	// Combine imported safe-outputs with included safe-outputs
	var allSafeOutputsConfigs []string
	if importsResult != nil {
		allSafeOutputsConfigs = append(allSafeOutputsConfigs, ExtractImportedSafeOutputs(importsResult.Frontmatters)...)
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

	mergedSafeOutputs, err := c.MergeSafeOutputs(workflowData.SafeOutputs, allSafeOutputsConfigs, nil)
	if err != nil {
		return fmt.Errorf("failed to merge safe-outputs from imports: %w", err)
	}
	workflowData.SafeOutputs = mergedSafeOutputs
	if err := c.attachConnectorInputSchemas(workflowData); err != nil {
		return err
	}
	if workflowData.SafeOutputs == nil && workflowData.EffectiveTools().Memory.Ledger != nil && workflowData.EffectiveTools().Memory.Ledger.Enabled() {
		workflowData.SafeOutputs = &SafeOutputsConfig{}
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

	// Force-disable threat detection during parse only for authored/imported
	// features.samples: true; host --use-samples is bound at compile time so
	// parsed WorkflowData remains reusable by non-samples compilers.
	if workflowData.WorkflowPolicy.SamplesEnabled() && workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil {
		orchestratorWorkflowLog.Print("Disabling threat-detection because samples replay is enabled")
		workflowData.SafeOutputs.ThreatDetection = nil
	}

	// Auto-inject create-issues if safe-outputs is configured but has no non-builtin outputs.
	// This ensures every workflow with safe-outputs has at least one meaningful action handler.
	applyDefaultCreateIssue(workflowData)
	if err := c.applyRepoSafeOutputAuthorization(workflowData); err != nil {
		return err
	}
	if err := resolveWorkflowSafeOutputAuthorizationsForMode(workflowData, c.dryRun); err != nil {
		return err
	}

	// Apply the top-level github-app as a fallback for all nested github-app token minting operations.
	// This runs last so that all section-specific configurations have been resolved first.
	applyTopLevelGitHubAppFallbacks(workflowData)

	// Rewrite ${{ experiments.<name> }} references that ended up in engine.model (e.g.
	// `engine: { model: ${{ experiments.model }} }`) so the compiled workflow reads the
	// variant from the activation job's output instead of the non-existent `experiments`
	// context. Most consumers (agent job model env vars, GH_AW_ENGINE_MODEL, etc.) run in
	// jobs downstream of activation, so they resolve via `needs.activation.outputs.<name>`.
	// The one exception (the activation job's own info step) rewrites this again locally.
	// RewriteExperimentsReferenceForDownstreamJobs is a no-op when there are no experiments
	// or workflowData.Model is empty, so no extra guard is needed here.
	workflowData.Model = RewriteExperimentsReferenceForDownstreamJobs(workflowData.Model, workflowData.Experiments.Variants())

	if err := validateExperimentMetricReferences(workflowData.Experiments.Experiments, workflowData.Evals, &workflowData.Graders); err != nil {
		return fmt.Errorf("invalid experiments configuration: %w", err)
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
	workflowData.Triggers.IssueStatusFilter, err = extractIssueStatusFilter(frontmatter)
	if err != nil {
		return err
	}
	frontmatter, err = c.processWebhookTriggers(frontmatter, workflowData)
	if err != nil {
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
	onMap := triggerMapping(frontmatter["on"])
	c.applyPullRequestDraftFilter(workflowData, onMap)

	// Apply pull request fork filter if specified
	c.applyPullRequestForkFilter(workflowData, onMap)

	// Apply pull request stack filter (default: latest stacked PR only)
	c.applyPullRequestStackFilter(workflowData, frontmatter)

	// Inline slash commands can add labeled to existing event types. Their
	// filters were captured from the merged events during command lowering.
	if !workflowData.Triggers.Commands.Slash.Enabled() {
		workflowData.Triggers.LabelFilters = decodeLabelFilters(onMap)
	}
	c.applyLabelFilter(workflowData)

	// Resolve activation hooks (on.steps, on.permissions, on.restore-memory, on.needs)
	// after workflow steps have run so action pinning sees the same shared cache state
	// and parse errors retain their exact diagnostic format.
	return c.resolveActivationHooks(frontmatter, workflowData)
}
