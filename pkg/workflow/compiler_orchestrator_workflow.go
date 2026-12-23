package workflow

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/feature/evals"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/feature/skills"
	"github.com/github/gh-aw/pkg/workflow/feature/skipifdecision"
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/triggers"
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
	cleanPath      string
	content        []byte
	frontmatter    *parser.FrontmatterResult
	markdownDir    string
	document       *aw.Document
	skills         skills.Config
	schedules      scheduleAnnotations
	sandboxedSteps sandboxedStepExpansion

	engineSetup  *engineSetupResult
	toolsResult  *toolsProcessingResult
	envValues    map[string]any
	workflowData *WorkflowData
}

// ParseWorkflowFile resolves a workflow and its imports without building jobs.
func (c *Compiler) ParseWorkflowFile(markdownPath string) (*WorkflowData, error) {
	return c.parseFile(c.diskInputsFor(markdownPath))
}

func (c *Compiler) parseFile(file fileInputs) (*WorkflowData, error) {
	return c.parseSource(file, nil)
}

func (c *Compiler) parseSource(file fileInputs, content *string) (*WorkflowData, error) {
	resolver := c.workflowResolver(file)
	defer c.acceptResolution(resolver)

	resolver.stringInput = resolver.stringInput || content != nil
	data, err := c.resolveWorkflow(resolver, content)
	// File batches propagate cancellation even through formatted import errors.
	// Editors still return the parsed document with unresolved action pins.
	if cancelErr := resolver.requestContext().Err(); content == nil && cancelErr != nil {
		return nil, cancelErr
	}
	return data, err
}

func (c *Compiler) workflowResolver(file fileInputs) *resolver {
	c.configureGHESCompatibility()
	r := c.newResolver(file, c.getSharedImportCache())
	c.activeImports = r.importCache
	r.report.ActionPinWarnings = c.report.ActionPinWarnings
	r.report.Defer = c.report.Defer
	r.pinWarning = c.pinWarning
	r.report.TipsShown = c.report.TipsShown
	if c.worker != nil && file.path != "" {
		r.workflowReads.recordPath(file.path)
	}
	return r
}

func (c *resolver) newResolver(file fileInputs, cache *parser.ImportCache) *resolver {
	settings := c.buildSettings
	settings.split = file.split
	r := &resolver{engineBinding: c.engineBinding, operation: operation{
		buildSettings: settings, compilerServices: c.compilerServices,
		ctx: file.ctx, markdownPath: file.path, stringInput: c.stringInput,
		workflowIdentifier: file.identifier, repositorySlug: file.repositorySlug,
		importCache: cache.WithContext(file.ctx),
		report:      diagnostics.Reporter{Sink: c.report.Sink, Batch: diagnostics.NewBatch()},
	}}
	r.importCache.SetDiagnosticSink(r.report.Notice)
	return r
}

// Failed parses contribute notices and reads too.
func (c *Compiler) acceptResolution(r *resolver) {
	c.report.AddFileContribution(r.report.FileContribution)
	c.report.Diagnostics = append(c.report.Diagnostics, r.report.Diagnostics...)
	c.finishOperation(&r.operation)
}

func (c *Compiler) resolveWorkflow(resolver *resolver, content *string) (*WorkflowData, error) {
	parseResult, err := resolver.parseFrontmatter(resolver.markdownPath, content)
	if err != nil {
		return nil, err
	}
	if err := validateParseResultWorkflowType(parseResult); err != nil {
		return nil, err
	}
	ctx := newWorkflowBuildContext(parseResult)
	if err := resolver.setupWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	resolver.actionCache, resolver.actionResolver = c.ensureSharedActionCacheAndResolver()
	if err := resolver.validateWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
	if err := resolver.populateWorkflowBuildContext(ctx); err != nil {
		return nil, err
	}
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
func (c *resolver) setupWorkflowBuildContext(ctx *workflowBuildContext) error {
	r, err := c.resolveSourceSettings(ctx)
	if err != nil {
		return err
	}
	initial, err := c.buildInitialWorkflowData(ctx.frontmatter, r.tools, r.engine, r.engine.importsResult, r.prompt)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	fm, imports := ctx.frontmatter.Frontmatter, r.engine.importsResult
	r.jobs, err = resolveJobSettings(&c.report, fm, imports)
	if err != nil {
		return err
	}
	r.env, ctx.envValues, err = mergeWorkflowEnv(fm, imports)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if frontmatterDeclaresImports(fm) {
		if err := c.validateEnvSecretsSection(c.bindStrictMode(r.policy.Strict()), map[string]any{"env": ctx.envValues}, "env", nil); err != nil {
			return c.formatToolsProcessingError(ctx.cleanPath, err)
		}
	}
	r.checkout, err = resolveCheckout(&c.report, fm, initial.Triggers.PullRequestTargetOnly(), imports)
	if err != nil {
		return c.formatWorkflowSettingsError(ctx, err)
	}
	ledgerCheckout := !r.checkout.Disabled && !r.checkout.SkipDefault && !r.jobs.Permissions.IsExplicitEmpty()
	r.memory, err = c.workflowReads.resolveMemory(r.tools.tools, ctx.markdownDir, r.id, ledgerCheckout)
	if err != nil {
		return formatMemoryError(ctx, err)
	}
	r.sandbox = initial.Sandbox.WithAllowWritePaths(memoryWritePaths(r.memory.Cache, r.memory.Repo)...)
	r.sandbox.DockerImagePullPolicy = r.pullPolicy
	r.decision, err = resolveSkipIfDecision(fm, isFirewallEnabled(r.sandbox, r.engine.networkSlice), r.engine.agenticEngine)
	if err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	ctx.engineSetup = r.engine
	ctx.toolsResult = r.tools
	ctx.workflowData = applyResolutionResults(initial, r)
	if err := validateCopilotWebToolsSupport(r.engine.agenticEngine, r.engine.engineConfig, r.engine.model, initial.EffectiveTools()); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if ctx.workflowData.WebFetchFallback && ctx.workflowData.EffectiveTools().WebFetch != nil && !isFirewallEnabled(ctx.workflowData.Sandbox, r.engine.networkSlice) {
		return c.formatToolsProcessingError(ctx.cleanPath, NewValidationError(
			"tools.web-fetch", "web-fetch", "The built-in web fetch MCP server requires the AWF agent sandbox",
			"Enable the AWF sandbox:\n\nsandbox:\n  agent:\n    id: awf"))
	}
	return nil
}

func (c *resolver) resolveSourceSettings(ctx *workflowBuildContext) (*resolutionResults, error) {
	connectorConfigs, err := c.resolveWorkflowConnectors(ctx.frontmatter.Frontmatter)
	if err != nil {
		return nil, c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := c.expandWorkflowConnectors(ctx.frontmatter.Frontmatter, connectorConfigs); err != nil {
		return nil, c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	engineSetup, err := c.resolveWorkflowEngine(ctx.frontmatter, ctx.cleanPath, ctx.content, ctx.markdownDir, connectorConfigs)
	if err != nil {
		var fcErr *frontmatterConfigError
		if errors.As(err, &fcErr) {
			return nil, formatFrontmatterConfigError(ctx, fcErr)
		}
		return nil, c.formatEngineSetupError(ctx, err)
	}
	if routing := engineSetup.engineConfig.ModelRouting; routing == nil || routing.Requested == "" {
		if err := c.validateUniversalLLMConsumerModelConfig(engineSetup.mainEngine.Config, engineSetup.mainEngine.Model, engineSetup.agenticEngine); err != nil {
			return nil, c.formatToolsProcessingError(ctx.cleanPath, err)
		}
	}
	if runsOn, fromImport := resolveEffectiveRunsOn(ctx.frontmatter.Frontmatter, engineSetup.importsResult.Frontmatters); fromImport {
		if err := validateRunsOnValue(runsOn); err != nil {
			return nil, c.formatToolsProcessingError(ctx.cleanPath, fmt.Errorf("imported runner configuration: %w", err))
		}
		if err := validateRunsOn(map[string]any{"runs-on": runsOn}, ctx.cleanPath); err != nil {
			return nil, err
		}
	}
	frontmatter := ctx.frontmatter.Frontmatter
	parsedFrontmatter, err := ParseFrontmatterConfig(frontmatter)
	if err != nil {
		return nil, c.formatWorkflowSettingsError(ctx, err)
	}
	imports := engineSetup.importsResult.Frontmatters
	workflowPolicy, err := resolveWorkflowPolicy(frontmatter, imports)
	if err != nil {
		return nil, c.formatWorkflowSettingsError(ctx, err)
	}
	if workflowPolicy.AuthoredSplit != nil {
		c.split = *workflowPolicy.AuthoredSplit
	}
	prompt, err := decodePromptConfig(frontmatter["inlined-imports"])
	if err != nil {
		return nil, c.formatWorkflowSettingsError(ctx, err)
	}
	workflowPolicy.Split = c.split
	if workflowPolicy.Split && !prompt.InlinedImports {
		prompt.InlinedImports, prompt.InlinedImportsForced = true, true
	}
	metadata, err := resolveWorkflowMetadata(frontmatter["metadata"], imports)
	if err != nil {
		return nil, c.formatWorkflowSettingsError(ctx, err)
	}
	pullPolicy, err := sandbox.DecodeDockerImagePullPolicy(frontmatter["docker-image-pull-policy"])
	if err != nil {
		return nil, formatFrontmatterConfigError(ctx, &frontmatterConfigError{field: "docker-image-pull-policy", cause: err})
	}
	app, err := resolveTopLevelGitHubApp(frontmatter["github-app"], imports)
	if err != nil {
		return nil, c.formatWorkflowSettingsError(ctx, err)
	}
	toolsResult, err := c.processToolsAndMarkdownWithFrontmatter(
		ctx.frontmatter,
		ctx.cleanPath,
		ctx.markdownDir,
		engineSetup,
		prompt.InlinedImports,
		parsedFrontmatter,
	)
	if err != nil {
		return nil, c.formatWorkflowSettingsError(ctx, err)
	}
	resolution := engineResolution{c, engineSetup.engines}
	if err := resolution.validateResolvedEngineEnvSecrets(c.bindStrictMode(workflowPolicy.Strict()), frontmatterDeclaresImports(frontmatter), engineSetup); err != nil {
		return nil, c.formatEngineSetupError(ctx, err)
	}
	auth, err := resolveConnectorInferenceAuth(connectorConfigs, engineSetup.engineConfig, engineSetup.model, collectImportedEnvSources(imports))
	if err != nil {
		return nil, c.formatEngineSetupError(ctx, err)
	}
	features, err := resolveSettingsFeatures(frontmatter, engineSetup.importsResult, engineSetup.agenticEngine)
	if err != nil {
		return nil, formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	return &resolutionResults{
		tools: toolsResult, prompt: prompt,
		policy: workflowPolicy, metadata: metadata, pullPolicy: pullPolicy, app: app, skills: ctx.skills,
		connectors: ConnectorState{Resolved: connectorConfigs, InferenceAuth: auth},
		id:         GetWorkflowIDFromPath(ctx.cleanPath), document: ctx.document,
		definitions: engineSetup.engines.workflowEngineDefinitions(c.engineCatalog, engineSetup.engineSetting),
		features:    features, engine: engineSetup,
	}, nil
}

type triggerResult struct {
	summary          TriggerSummary
	condition        string
	subscriptions    []WebhookSubscription
	commandGenerated bool
}

func formatMemoryError(ctx *workflowBuildContext, err error) error {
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

type resolutionResults struct {
	jobs        jobSettings
	env         model.WorkflowEnv
	checkout    checkout.Resolved
	memory      memory.Config
	sandbox     sandbox.Config
	decision    skipifdecision.Config
	triggers    *triggerResult
	policy      workflowpolicy.Resolved
	metadata    WorkflowMetadata
	pullPolicy  sandbox.DockerImagePullPolicy
	app         *GitHubAppConfig
	skills      skills.Config
	connectors  ConnectorState
	id          string
	document    *aw.Document
	definitions EngineDefinitions
	features    *settingsFeatures
	engine      *engineSetupResult
	tools       *toolsProcessingResult
	prompt      PromptConfig
}

func applyResolutionResults(data *WorkflowData, r *resolutionResults) *WorkflowData {
	if t := r.triggers; t != nil {
		data.Triggers = t.summary
		data.If = t.condition
		data.Connectors.WebhookSubscriptions = t.subscriptions
		return data
	}
	data.WorkflowPolicy = r.policy
	data.Metadata = r.metadata
	data.Sandbox.DockerImagePullPolicy = r.pullPolicy
	data.GitHubApp = r.app
	data.Skills = r.skills
	// External engines expect the original pre-connector capability inputs.
	data.WebFetchFallback = r.engine.agenticEngine.UsesWebFetchFallback(workflowEngineSettings(data))
	data.Permissions = r.jobs.Permissions
	data.RunsOn = r.jobs.RunsOn
	data.AgentImageRunner = r.jobs.AgentImageRunner
	data.RunsOnSlim = r.jobs.RunsOnSlim
	data.Environment = r.jobs.Environment
	data.Container = r.jobs.Container
	data.Cache = r.jobs.Cache
	data.Services = r.jobs.Services
	data.ServicePortExpressions = r.jobs.ServicePortExpressions
	data.Env = r.env
	data.Checkout = r.checkout
	data.Tools.Memory = r.memory
	data.Sandbox = r.sandbox
	data.SkipIfDecision = r.decision
	data.Connectors = r.connectors
	data.WorkflowID = r.id
	data.EngineDefinitions = r.definitions
	data.Document.Source = model.NewSourceDocument(r.document)
	data.Observability = r.features.Observability
	data.ExcludedEnv = r.features.ExcludedEnv
	data.AmbientFolders = r.features.AmbientFolders
	data.SecretMasking = r.features.SecretMasking
	data.DailyAICredits = r.features.DailyAICredits
	data.Evals = r.features.Evals
	data.MCPScripts = r.features.MCPScripts
	data.Experiments = r.features.Experiments
	data.Graders = r.features.Graders
	data.Plugins = r.features.Plugins
	return data
}

func (c *resolver) formatEngineSetupError(ctx *workflowBuildContext, err error) error {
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

func (c *resolver) formatToolsProcessingError(cleanPath string, err error) error {
	if isFormattedCompilerError(err) {
		return err
	}
	return formatCompilerError(cleanPath, "error", err.Error(), err)
}

func (c *resolver) formatWorkflowSettingsError(ctx *workflowBuildContext, err error) error {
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
func (c *resolver) validateWorkflowBuildContext(ctx *workflowBuildContext) error {
	if err := c.validateWorkflowModelAliasMap(ctx.cleanPath, ctx.engineSetup); err != nil {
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
	// Diagnose unsupported providers before checking their inferred API targets.
	if err := validateDeclarativeModelRoutingTarget(ctx.workflowData, ctx.envValues); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := validateSubagentRoutingEnv(ctx.workflowData, ctx.envValues); err != nil {
		return c.formatToolsProcessingError(ctx.cleanPath, err)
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

func (c *resolver) validateWorkflowModelAliasMap(path string, setup *engineSetupResult) error {
	var engineModel string
	if setup.engineConfig != nil {
		engineModel = setup.model
	}
	// Imported alias maps get the same key and entry checks as the main workflow's.
	for _, imported := range setup.modelPolicy.ImportedAliases {
		if err := c.validateUserModelAliases(imported, path); err != nil {
			return err
		}
	}
	return c.validateModelAliasMap(setup.modelPolicy.Aliases, setup.modelPolicy.MainAliases, engineModel, path)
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

func (c *resolver) validateWorkflowToolConfigurations(ctx *workflowBuildContext) error {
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
func (c *resolver) populateWorkflowBuildContext(ctx *workflowBuildContext) error {
	c.extractYAMLSections(ctx.frontmatter.Frontmatter, ctx.workflowData)
	activation, err := c.resolveActivationSettings(ctx)
	if err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	// Credential fallbacks and token resolution need the imported activation settings.
	applyResolutionResults(ctx.workflowData, &resolutionResults{triggers: activation})
	if err := c.mergeImportedWorkflowConfiguration(ctx); err != nil {
		return err
	}
	if err := c.processAndMergeSteps(ctx); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.processAndMergePreSteps(ctx); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.processAndMergePreAgentSteps(ctx); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := c.processAndMergePostSteps(ctx); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	ctx.workflowData.SandboxedInstallSection = ctx.sandboxedSteps.firstSandboxedSection()
	ctx.workflowData.SandboxedAgentStepCount = ctx.sandboxedSteps.count
	if err := c.extractAdditionalConfigurations(ctx.frontmatter.Frontmatter, ctx.markdownDir, ctx.workflowData, ctx.engineSetup.importsResult, ctx.toolsResult.rawMainMarkdown, ctx.toolsResult.safeOutputs); err != nil {
		return err
	}
	if err := c.resolveTokenBroker(ctx.frontmatter.Frontmatter, ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	resolved, err := c.processOnSectionAndFilters(ctx.frontmatter.Frontmatter, ctx.workflowData, ctx.cleanPath)
	if err != nil {
		return err
	}
	applyResolutionResults(ctx.workflowData, &resolutionResults{triggers: resolved})
	if err := c.applyDefaults(ctx.workflowData, resolved.commandGenerated); err != nil {
		return err
	}
	if err := validateRouterModelValuePlacement(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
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

func (c *resolver) mergeImportedWorkflowConfiguration(ctx *workflowBuildContext) error {
	if ctx.workflowData.ConcurrencyJobDiscriminator == "" {
		ctx.workflowData.ConcurrencyJobDiscriminator = resolveImportedConcurrencyJobDiscriminator(ctx.engineSetup.importsResult.Frontmatters)
	}
	if err := validateOTLPWorkloadIdentity(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := validateOTLPMetricsURLs(ctx.workflowData); err != nil {
		return formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	c.injectOTLPConfig(ctx.workflowData)
	return nil
}

func mergeWorkflowEnv(frontmatter map[string]any, importsResult *parser.ImportsResult) (model.WorkflowEnv, map[string]any, error) {
	topEnv := ExtractMapField(frontmatter, "env")
	var frontmatters []parser.ImportedFrontmatter
	if importsResult != nil {
		frontmatters = importsResult.Frontmatters
	}

	mergedEnvMap, err := mergeEnv(topEnv, frontmatters)
	if err != nil {
		return model.WorkflowEnv{}, nil, fmt.Errorf("failed to merge env from imports: %w", err)
	}
	if err := conditions.ValidateTopLevelEnvExpressions(mergedEnvMap); err != nil {
		return model.WorkflowEnv{}, nil, wrapConditionValidationError(err)
	}
	if len(mergedEnvMap) == 0 {
		return model.WorkflowEnv{YAML: renderTopLevelYAMLSection(frontmatter, "env")}, mergedEnvMap, nil
	}
	envSources := collectImportedEnvSources(frontmatters)
	if envSources == nil {
		envSources = make(map[string]string, len(topEnv))
	}
	for key := range topEnv {
		envSources[key] = "(main workflow)"
	}
	return model.WorkflowEnv{Sources: envSources, YAML: renderTopLevelYAMLSection(map[string]any{"env": mergedEnvMap}, "env")}, mergedEnvMap, nil
}

// extractAdditionalConfigurations extracts jobs and safe-outputs configurations
func (c *resolver) extractAdditionalConfigurations( //nolint:largefunc // Existing orchestration phase remains centralized; this change only adds SDK validation state.
	frontmatter map[string]any,
	markdownDir string,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
	markdown string,
	safeOutputs *SafeOutputsConfig,
) error {
	orchestratorWorkflowLog.Print("Extracting additional configurations")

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
	if err := resolveDraftIssueStatus(workflowData); err != nil {
		return err
	}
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

	if err := workflowData.Skills.ValidateConditions(workflowData.Experiments.Variants()); err != nil {
		return err
	}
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

func (c *resolver) processOnSectionAndFilters(frontmatter map[string]any, data *WorkflowData, path string) (*triggerResult, error) {
	t := data.Triggers
	var err error
	t.IssueStatusFilter, err = extractIssueStatusFilter(frontmatter)
	if err != nil {
		return nil, err
	}
	frontmatter, subscriptions, err := c.processWebhookTriggers(frontmatter, data.WorkflowID, data.Connectors.Resolved, t.TriggerAccess.Roles)
	if err != nil {
		return nil, err
	}
	if len(subscriptions) > 0 {
		on := triggerMapping(frontmatter["on"])
		display := maps.Clone(on)
		addDisplayImportedSkipSearchGates(display, t.SkipConditions)
		t.YAML = c.extractTopLevelYAMLSection(map[string]any{"on": display}, "on")
		t.Names = triggers.Names(on)
	}
	t, err = c.parseOnSection(frontmatter, t, path)
	if err != nil {
		return nil, err
	}
	result, err := c.resolveTriggerDefaults(t, data.If)
	if err != nil {
		return nil, err
	}
	result.subscriptions = subscriptions
	onMap := triggerMapping(frontmatter["on"])
	// Inline commands capture filters from merged events during lowering.
	if !t.Commands.Slash.Enabled() {
		result.summary.LabelFilters = decodeLabelFilters(onMap)
	}
	stack, limit := pullRequestStackFilter(frontmatter)
	result.summary.PullRequestMaxStack = limit
	result.condition = combineTriggerConditions(result.condition, pullRequestDraftFilter(onMap))
	result.condition = combineTriggerConditions(result.condition, pullRequestForkFilter(onMap)...)
	result.condition = combineTriggerConditions(result.condition, stack)
	result.condition = combineTriggerConditions(result.condition, labelFilterConditions(result.summary.LabelFilters)...)
	// Pin after workflow steps so the shared action cache is populated.
	result.summary.ActivationHooks, err = c.resolveActivationHooks(frontmatter, data)
	if err != nil {
		return nil, err
	}
	return result, nil
}
