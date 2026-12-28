package workflow

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/github/gh-aw/pkg/actionpins"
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
	"github.com/github/gh-aw/pkg/workflow/feature/workflowpolicy"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/triggers"
)

var orchestratorWorkflowLog = logger.New("workflow:compiler_orchestrator_workflow")

// workflowBuildContext captures the shared state across parse setup, validation,
// and workflow population phases.
//
// setupWorkflowBuildContext must run before populateWorkflowBuildContext. engineSetup and toolsResult stay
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

	engineSetup *engineSetupResult
	toolsResult *toolsProcessingResult
	envValues   map[string]any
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
	defer c.acceptResolution(&resolver.operation)

	resolver.stringInput = resolver.stringInput || content != nil
	data, err := c.resolveWorkflow(resolver, content)
	// File batches propagate cancellation even through formatted import errors.
	// Editors still return the parsed document with unresolved action pins.
	if cancelErr := resolver.requestContext(resolver.ctx).Err(); content == nil && cancelErr != nil {
		return nil, cancelErr
	}
	return data, err
}

func (c *Compiler) workflowResolver(file fileInputs) *resolver {
	c.configureGHESCompatibility()
	r := newResolver(file, c.getSharedImportCache(), c.buildSettings, c.compilerServices, c.engineBinding, c.report.Sink, c.stringInput)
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

func newResolver(file fileInputs, cache *parser.ImportCache, settings buildSettings, services compilerServices, engines engineBinding, sink diagnostics.Sink, stringInput bool) *resolver {
	settings.split = file.split
	r := &resolver{engineBinding: engines, operation: operation{
		buildSettings: settings, compilerServices: services,
		stringInput: stringInput,
		fileContext: fileContext{importCache: cache.WithContext(file.ctx), ctx: file.ctx, markdownPath: file.path, workflowIdentifier: file.identifier, repositorySlug: file.repositorySlug},
		report:      diagnostics.Reporter{Sink: sink, Batch: diagnostics.NewBatch()},
	}}
	r.importCache.SetDiagnosticSink(r.report.Notice)
	return r
}

// Failed parses contribute notices and reads too.
func (c *Compiler) acceptResolution(r *operation) {
	c.report.AddFileContribution(r.report.FileContribution)
	c.report.Diagnostics = append(c.report.Diagnostics, r.report.Diagnostics...)
	c.finishOperation(r)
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
	source, err := resolver.setupWorkflowBuildContext(ctx)
	if err != nil {
		return nil, err
	}
	resolver.actionCache, resolver.actionResolver = c.ensureSharedActionCacheAndResolver()
	// Report authored settings before any later resolution error can suppress warnings.
	run := workflowEngineSettings(source)
	if err := resolver.validateWorkflowModelAliasMap(ctx.cleanPath, ctx.engineSetup); err != nil {
		return nil, err
	}
	resolver.warnCodexCopilotModelCompatibility(run, ctx.cleanPath)
	resolver.warnEngineCannotResolveModelAlias(run, ctx.cleanPath)
	resolver.warnCopilotIntegrationModelAvailability(run, ctx.cleanPath)
	resolver.warnClaudeCopilotSettingsOverride(run, ctx.cleanPath)
	resolver.warnUnknownConfiguredModels(source, ctx.cleanPath)
	warnRoutedSubAgentModels(resolver.report.Warning, resolver.actionCache, routingModels{run, source.SubAgentModels})
	if err := resolver.validateAuthoredEngine(ctx, run, source.Runtimes.RunInstallScripts); err != nil {
		return nil, err
	}
	if source.Engine != nil && (source.Engine.Durable != nil || source.Engine.DurableError != nil || len(source.Engine.FallbackModels) > 0) {
		pins := resolver.pinServicesFor(ctx.engineSetup.engines)
		authored := pins.settings(source)
		// Durable dependencies can emit pin warnings before tool and telemetry checks.
		if err := validateEngineDurable(ctx.engineSetup.agenticEngine, authored, pins, source.Concurrency, hasWorkflowCallTrigger(source.Triggers.YAML)); err != nil {
			return nil, fmt.Errorf("%s: %w", ctx.cleanPath, err)
		}
		if err := validateEngineFallbackModelsWithPins(authored, pins); err != nil {
			return nil, fmt.Errorf("%s: %w", ctx.cleanPath, err)
		}
	}
	if err := validatePiSubagents(resolver.pinServicesFor(ctx.engineSetup.engines).settings(source)); err != nil {
		return nil, fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if source.Prompt.InlinedImports && ctx.engineSetup.importsResult.AgentFile != "" {
		return nil, formatCompilerError(ctx.cleanPath, "error",
			fmt.Sprintf("inlined-imports cannot be used with agent file imports: '%s'. "+
				"Agent files require runtime access and will not be resolved without sources. "+
				"Remove 'inlined-imports: true' or do not import agent files.",
				ctx.engineSetup.importsResult.AgentFile), nil)
	}
	if err := resolver.validateWorkflowToolConfigurations(ctx.cleanPath, source.Tools, source.DisplayName, source.WorkflowPolicy.Features, source.Sandbox.MCP); err != nil {
		return nil, err
	}
	return resolver.populateWorkflowBuildContext(ctx, source)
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
func (c *resolver) setupWorkflowBuildContext(ctx *workflowBuildContext) (*WorkflowData, error) {
	r, err := c.resolveSourceSettings(ctx)
	if err != nil {
		return nil, err
	}
	if err := wrapModelPolicyError(r.engine.modelDiagnostics.Policy); err != nil {
		return nil, formatToolsProcessingError(ctx.cleanPath, err)
	}
	emitModelPolicyWarnings(&c.report, r.engine.modelDiagnostics.Warnings)
	fm, imports := ctx.frontmatter.Frontmatter, r.engine.importsResult
	r.jobs, err = resolveJobSettings(&c.report, fm, imports)
	if err != nil {
		return nil, err
	}
	r.env, ctx.envValues, err = mergeWorkflowEnv(fm, imports)
	if err != nil {
		return nil, formatToolsProcessingError(ctx.cleanPath, err)
	}
	if frontmatterDeclaresImports(fm) {
		if err := validateEnvSecretsSection(&c.report, c.bindStrictMode(r.policy.Strict()), ctx.envValues, true, "env"); err != nil {
			return nil, formatToolsProcessingError(ctx.cleanPath, err)
		}
	}
	r.checkout, err = resolveCheckout(&c.report, fm, triggers.Summarize(fm).PullRequestTargetOnly(), imports)
	if err != nil {
		return nil, formatWorkflowSettingsError(ctx, err)
	}
	ledgerCheckout := !r.checkout.Disabled && !r.checkout.SkipDefault && !r.jobs.Permissions.IsExplicitEmpty()
	r.memory, err = c.workflowReads.resolveMemory(r.tools.tools, ctx.markdownDir, r.id, ledgerCheckout)
	if err != nil {
		return nil, formatMemoryError(ctx, err)
	}
	ctx.engineSetup = r.engine
	ctx.toolsResult = r.tools
	data, err := buildInitialWorkflowData(ctx.frontmatter, r)
	if err != nil {
		return nil, formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := validateCopilotWebToolsSupport(r.engine.agenticEngine, r.engine.engineConfig, r.engine.model, data.EffectiveTools()); err != nil {
		return nil, formatToolsProcessingError(ctx.cleanPath, err)
	}
	if data.WebFetchFallback && data.EffectiveTools().WebFetch != nil && !isFirewallEnabled(data.Sandbox, r.engine.networkSlice) {
		return nil, formatToolsProcessingError(ctx.cleanPath, NewValidationError(
			"tools.web-fetch", "web-fetch", "The built-in web fetch MCP server requires the AWF agent sandbox",
			"Enable the AWF sandbox:\n\nsandbox:\n  agent:\n    id: awf"))
	}
	return data, nil
}

func (c *resolver) resolveSourceSettings(ctx *workflowBuildContext) (*resolutionResults, error) {
	connectorConfigs, err := c.resolveWorkflowConnectors(ctx.frontmatter.Frontmatter)
	if err != nil {
		return nil, formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := c.expandWorkflowConnectors(ctx.frontmatter.Frontmatter, connectorConfigs); err != nil {
		return nil, formatToolsProcessingError(ctx.cleanPath, err)
	}
	engineSetup, err := c.resolveWorkflowEngine(ctx.frontmatter, ctx.cleanPath, ctx.content, ctx.markdownDir, connectorConfigs)
	if err != nil {
		var fcErr *frontmatterConfigError
		if errors.As(err, &fcErr) {
			return nil, formatFrontmatterConfigError(ctx, fcErr)
		}
		return nil, formatEngineSetupError(ctx, err)
	}
	if routing := engineSetup.engineConfig.ModelRouting; routing == nil || routing.Requested == "" {
		if err := validateUniversalLLMConsumerModelConfig(engineSetup.mainEngine.Config, engineSetup.mainEngine.Model, engineSetup.agenticEngine); err != nil {
			return nil, formatToolsProcessingError(ctx.cleanPath, err)
		}
	}
	if runsOn, fromImport := resolveEffectiveRunsOn(ctx.frontmatter.Frontmatter, engineSetup.importsResult.Frontmatters); fromImport {
		if err := validateRunsOnValue(runsOn); err != nil {
			return nil, formatToolsProcessingError(ctx.cleanPath, fmt.Errorf("imported runner configuration: %w", err))
		}
		if err := validateRunsOn(map[string]any{"runs-on": runsOn}, ctx.cleanPath); err != nil {
			return nil, err
		}
	}
	frontmatter := ctx.frontmatter.Frontmatter
	parsedFrontmatter, err := ParseFrontmatterConfig(frontmatter)
	if err != nil {
		return nil, formatWorkflowSettingsError(ctx, err)
	}
	imports := engineSetup.importsResult.Frontmatters
	workflowPolicy, err := resolveWorkflowPolicy(frontmatter, imports)
	if err != nil {
		return nil, formatWorkflowSettingsError(ctx, err)
	}
	if workflowPolicy.AuthoredSplit != nil {
		c.split = *workflowPolicy.AuthoredSplit
	}
	prompt, err := decodePromptConfig(frontmatter["inlined-imports"])
	if err != nil {
		return nil, formatWorkflowSettingsError(ctx, err)
	}
	workflowPolicy.Split = c.split
	if workflowPolicy.Split && !prompt.InlinedImports {
		prompt.InlinedImports, prompt.InlinedImportsForced = true, true
	}
	metadata, err := resolveWorkflowMetadata(frontmatter["metadata"], imports)
	if err != nil {
		return nil, formatWorkflowSettingsError(ctx, err)
	}
	pullPolicy, err := sandbox.DecodeDockerImagePullPolicy(frontmatter["docker-image-pull-policy"])
	if err != nil {
		return nil, formatFrontmatterConfigError(ctx, &frontmatterConfigError{field: "docker-image-pull-policy", cause: err})
	}
	app, err := resolveTopLevelGitHubApp(frontmatter["github-app"], imports)
	if err != nil {
		return nil, formatWorkflowSettingsError(ctx, err)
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
		return nil, formatWorkflowSettingsError(ctx, err)
	}
	resolution := c.engineResolutionFor(engineSetup.engines)
	if err := resolution.validateResolvedEngineEnvSecrets(c.bindStrictMode(workflowPolicy.Strict()), frontmatterDeclaresImports(frontmatter), engineSetup); err != nil {
		return nil, formatEngineSetupError(ctx, err)
	}
	auth, err := resolveConnectorInferenceAuth(connectorConfigs, engineSetup.engineConfig, engineSetup.model, collectImportedEnvSources(imports))
	if err != nil {
		return nil, formatEngineSetupError(ctx, err)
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
	jobs     jobSettings
	env      model.WorkflowEnv
	checkout checkout.Resolved
	memory   memory.Config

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

type resolvedSections struct {
	steps    *resolvedAgentSteps
	triggers *triggerResult
	defaults *resolvedDefaults
	failures []actionpins.ResolutionFailure
	env      model.WorkflowEnv
	network  NetworkPermissions
}

// A routing trial starts from the same resolved inputs as the final workflow.
// Only the engine fields affected by selection need a private copy.
func assembleWorkflow(data WorkflowData, choice modelChoice, sections *resolvedSections) *WorkflowData {
	if sections != nil {
		s, t, d := sections.steps, sections.triggers, sections.defaults
		data.Jobs = s.jobs
		data.Steps = s.steps
		data.PreSteps = s.preSteps
		data.PreAgentSteps = s.preAgentSteps
		data.PostSteps = s.postSteps
		data.EnginePrerequisites = s.prerequisites
		data.SandboxedInstallSection = s.sandbox.firstSandboxedSection()
		data.SandboxedAgentStepCount = s.sandbox.count
		data.Triggers = t.summary
		data.If = t.condition
		data.Connectors.WebhookSubscriptions = t.subscriptions
		data.ConcurrencyJobDiscriminator = d.discriminator
		data.RunName = d.runName
		data.TimeoutMinutes = d.timeout
		data.RunsOn = d.runsOn
		data.Permissions = d.permissions
		data.Tools = d.tools
		data.SafeOutputs = d.outputs
		data.Checkout.Entries = d.checkouts
		data.Triggers.ActivationCredentials = d.activation
		data.TokenBroker = d.broker
		// Bot isolation depends on the effective safe-output credentials.
		data.Concurrency = GenerateConcurrencyConfig(&data, d.commandGenerated)
		data.Document.UnresolvedActions = sections.failures
		data.Env, data.Network = sections.env, sections.network
	}
	data.Model = choice.model
	data.ModelPolicy.AutoRouting = choice.auto
	if data.Engine != nil {
		engine := *data.Engine
		engine.LLMProvider, engine.ModelRouting = choice.provider, choice.routing
		data.Engine = &engine
	}
	return &data
}

func formatEngineSetupError(ctx *workflowBuildContext, err error) error {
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

func formatToolsProcessingError(cleanPath string, err error) error {
	if isFormattedCompilerError(err) {
		return err
	}
	return formatCompilerError(cleanPath, "error", err.Error(), err)
}

func formatWorkflowSettingsError(ctx *workflowBuildContext, err error) error {
	var fcErr *frontmatterConfigError
	if errors.As(err, &fcErr) {
		return formatFrontmatterConfigError(ctx, fcErr)
	}
	return formatToolsProcessingError(ctx.cleanPath, err)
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

func (c *resolver) validateAuthoredEngine(ctx *workflowBuildContext, run *EngineRun, installScripts bool) error {
	if config := run.EngineConfig(); config != nil && config.ChildSessions && !ctx.engineSetup.agenticEngine.GetCapabilities().ChildSessions {
		return formatEngineSetupError(ctx, fmt.Errorf("engine.child-sessions is not supported by %q; remove the setting or choose an engine that supports it", ctx.engineSetup.agenticEngine.GetID()))
	}
	if err := validateModelRoutingWithCache(run, ctx.engineSetup.agenticEngine.GetID(), c.actionCache); err != nil {
		return formatEngineSetupError(ctx, err)
	}
	// Diagnose unsupported providers before checking their inferred API targets.
	if err := validateDeclarativeModelRoutingTarget(run, ctx.envValues); err != nil {
		return formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := validateSubagentRoutingEnv(run, ctx.envValues); err != nil {
		return formatToolsProcessingError(ctx.cleanPath, err)
	}
	if err := validateRunInstallScripts(&c.report, c.effectiveStrictMode(), installScripts); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	if err := c.validateEngineVersion(run); err != nil {
		return fmt.Errorf("%s: %w", ctx.cleanPath, err)
	}
	return nil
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

func (c *resolver) validateWorkflowEngineSettings(cleanPath string, workflowData *WorkflowData, setup *engineSetupResult) error {
	if _, builtin := setup.agenticEngine.(actionPinDurableEngine); !builtin && workflowData.Engine != nil && workflowData.Engine.Durable != nil {
		// External engines validate through a public callback that needs the finished workflow.
		if _, err := validatedDurablePlan(setup.agenticEngine, workflowData, c.pinServicesFor(setup.engines)); err != nil {
			return fmt.Errorf("%s: %w", cleanPath, err)
		}
	}
	checks := []func() error{
		func() error { return validateLSPSupport(workflowData) },
		func() error { return validateEngineHarnessScript(workflowData.Engine) },
		func() error { return validateEngineDriver(workflowData.Engine) },
		func() error { return validateEngineMCPSessionTimeout(workflowData.Engine) },
		func() error { return validateEngineMCPToolTimeout(workflowData.Engine) },
		func() error { return validateCopilotSDKEngineArgs(workflowEngineSettings(workflowData)) },
		func() error { return validateCopilotSDKPin(workflowData) },
		func() error { return validateCopilotSDKModelCatalog(workflowData.Engine) },
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return fmt.Errorf("%s: %w", cleanPath, err)
		}
	}
	return nil
}

func (c *resolver) validateWorkflowToolConfigurations(path string, tools *Tools, name string, features map[string]any, gateway *sandbox.MCPConfig) error {
	if err := validatePlaywrightMode(tools); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := validateBashToolConfig(tools, name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := validateCLIProxyBashCompatibility(tools, name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := validateGitHubToolConfig(tools, name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := validateGitHubReadOnly(tools, name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if err := validateGitHubGuardPolicy(tools, name); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	emitGitHubLockdownGuardPolicyWarning(c, tools, path)
	emitMinIntegrityNoneBashWarning(c, tools, path)
	if err := validateIntegrityReactions(tools, name, features, gateway); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Resolve each section against the source settings, not a progressively modified workflow.
func (c *resolver) populateWorkflowBuildContext(ctx *workflowBuildContext, source *WorkflowData) (*WorkflowData, error) {
	activation, err := c.resolveActivationSettings(ctx, source)
	if err != nil {
		return nil, formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := validateOTLPWorkloadIdentity(source.Observability); err != nil {
		return nil, formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := validateOTLPMetricsURLs(source.Observability); err != nil {
		return nil, formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	env, network := resolveOTLPConfig(source)
	steps, err := c.resolveAgentSteps(ctx, source)
	if err != nil {
		return nil, err
	}
	outputs, err := c.resolveSafeOutputs(source, ctx.markdownDir, ctx.toolsResult.rawMainMarkdown, ctx.engineSetup.importsResult, ctx.toolsResult.safeOutputs)
	if err != nil {
		return nil, err
	}
	if err := source.Skills.ValidateConditions(source.Experiments.Variants()); err != nil {
		return nil, err
	}
	if err := validateExperimentMetricReferences(source.Experiments.Experiments, source.Evals, &source.Graders); err != nil {
		return nil, fmt.Errorf("invalid experiments configuration: %w", err)
	}
	resolved, err := c.processOnSectionAndFilters(ctx.frontmatter.Frontmatter, source, ctx.cleanPath, activation)
	if err != nil {
		return nil, err
	}
	defaults, err := applyDefaults(ctx, source, resolved, outputs.config)
	if err != nil {
		return nil, err
	}
	sections := &resolvedSections{steps: steps, triggers: resolved, defaults: defaults, failures: c.sourceFailures, env: env, network: network}
	choice := authoredChoice(source)
	choice.model = RewriteExperimentsReferenceForDownstreamJobs(choice.model, source.Experiments.Variants())
	candidate := assembleWorkflow(*source, choice, sections)
	if err := c.validateWorkflowEngineSettings(ctx.cleanPath, candidate, ctx.engineSetup); err != nil {
		return nil, err
	}
	if err := validateRouterModelValuePlacement(candidate); err != nil {
		return nil, formatCompilerError(ctx.cleanPath, "error", err.Error(), err)
	}
	if err := validateModelRoutingRuntimeCompatibility(workflowEngineSettings(candidate)); err != nil {
		return nil, formatEngineSetupError(ctx, err)
	}
	if err := c.validateConnectorAzureBoundary(candidate); err != nil {
		return nil, formatEngineSetupError(ctx, err)
	}
	data := assembleWorkflow(*source, c.chooseModel(ctx, candidate), sections)
	if err := c.validateAdaptiveRouting(ctx, data); err != nil {
		return nil, err
	}
	if err := c.validateConnectorInferenceConsumers(data); err != nil {
		return nil, formatEngineSetupError(ctx, err)
	}
	if err := validateSubagentModelRouting(workflowEngineSettings(data), ctx.engineSetup.agenticEngine.GetID()); err != nil {
		return nil, formatEngineSetupError(ctx, err)
	}
	return data, nil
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

type safeOutputResult struct {
	config *SafeOutputsConfig
}

func (c *resolver) resolveSafeOutputs(data *WorkflowData, markdownDir, markdown string, importsResult *parser.ImportsResult, safeOutputs *SafeOutputsConfig) (*safeOutputResult, error) {
	includedSafeOutputsConfigs, err := parser.ExpandIncludesForSafeOutputs(markdown, markdownDir, c.getSharedImportCache())
	if err != nil {
		return nil, fmt.Errorf("failed to expand includes for safe-outputs: %w", err)
	}

	// Combine imported safe-outputs with included safe-outputs
	var allSafeOutputsConfigs []string
	if importsResult != nil {
		allSafeOutputsConfigs = ExtractImportedSafeOutputs(importsResult.Frontmatters)
	}
	allSafeOutputsConfigs = append(allSafeOutputsConfigs, includedSafeOutputsConfigs...)
	outputs, err := c.mergeSafeOutputSettings(safeOutputs, allSafeOutputsConfigs)
	if err != nil {
		return nil, err
	}
	if err := c.attachConnectorInputSchemas(outputs, data.Connectors.Resolved); err != nil {
		return nil, err
	}
	tools := data.EffectiveTools()
	if outputs == nil && tools.Memory.Ledger != nil && tools.Memory.Ledger.Enabled() {
		outputs = &SafeOutputsConfig{}
	}

	// Apply default threat detection when safe-outputs came entirely from imports/includes
	// (i.e. the main frontmatter has no safe-outputs: section). In this case the merge
	// produces a non-nil SafeOutputs but leaves ThreatDetection nil, which would suppress
	// the detection gate on the safe_outputs job. Mirroring the behaviour of
	// extractSafeOutputsConfig for direct frontmatter declarations, we enable detection by
	// default unless any imported config explicitly sets threat-detection: false.
	if safeOutputs == nil && outputs != nil && outputs.ThreatDetection == nil {
		if !isThreatDetectionExplicitlyDisabledInConfigs(allSafeOutputsConfigs) {
			orchestratorWorkflowLog.Print("Applying default threat-detection for safe-outputs assembled from imports/includes")
			outputs.ThreatDetection = &ThreatDetectionConfig{}
		}
	}

	// Force-disable threat detection during parse only for authored/imported
	// features.samples: true; host --use-samples is bound at compile time so
	// parsed WorkflowData remains reusable by non-samples compilers.
	if data.WorkflowPolicy.SamplesEnabled() && outputs != nil && outputs.ThreatDetection != nil {
		orchestratorWorkflowLog.Print("Disabling threat-detection because samples replay is enabled")
		outputs.ThreatDetection = nil
	}

	outputs = applyDefaultCreateIssue(outputs, data.WorkflowID, tools)
	if err := resolveDraftIssueStatus(outputs, data.WorkflowPolicy.MainFeatures); err != nil {
		return nil, err
	}
	if err := c.applyRepoSafeOutputAuthorization(outputs); err != nil {
		return nil, err
	}
	if err := resolveWorkflowSafeOutputAuthorizationsForMode(outputs, tools, c.dryRun); err != nil {
		return nil, err
	}
	return &safeOutputResult{config: outputs}, nil
}

func (c *resolver) mergeSafeOutputSettings(outputs *SafeOutputsConfig, configs []string) (*SafeOutputsConfig, error) {
	var topJobs map[string]*SafeJobConfig
	if outputs != nil {
		topJobs = outputs.Jobs
	}
	jobs, err := c.mergeSafeJobsFromIncludedConfigs(topJobs, configs)
	if err != nil {
		return nil, fmt.Errorf("failed to merge safe-jobs from includes: %w", err)
	}
	app, err := c.mergeAppFromIncludedConfigs(outputs, configs)
	if err != nil {
		return nil, fmt.Errorf("failed to merge app from includes: %w", err)
	}
	if len(jobs) > 0 {
		if outputs == nil {
			outputs = &SafeOutputsConfig{}
		}
		outputs.Jobs = jobs
	}
	if outputs != nil && !outputs.TokenBroker && outputs.GitHubApp == nil {
		outputs.GitHubApp = app
	}
	merged, err := c.MergeSafeOutputs(outputs, configs, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to merge safe-outputs from imports: %w", err)
	}
	return merged, nil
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

func (c *resolver) processOnSectionAndFilters(frontmatter map[string]any, data *WorkflowData, path string, activation *triggerResult) (*triggerResult, error) {
	t := activation.summary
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
		t.YAML = extractTopLevelYAMLSection(map[string]any{"on": display}, "on")
		t.Names = triggers.Names(on)
	}
	t, err = c.parseOnSection(frontmatter, t, path)
	if err != nil {
		return nil, err
	}
	result, err := c.resolveTriggerDefaults(t, activation.condition)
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
