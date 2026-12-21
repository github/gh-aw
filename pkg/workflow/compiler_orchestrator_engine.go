package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/engineconfig"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

var orchestratorEngineLog = logger.New("workflow:compiler_orchestrator_engine")

// engineSetupResult holds the results of engine configuration and validation
type engineSetupResult struct {
	engines          engineBinding
	engineSetting    string
	model            string
	engineConfig     *EngineConfig
	mainEngine       engineconfig.Declaration
	agenticEngine    CodingAgentEngine
	networkSlice     network.Config
	sandboxSlice     sandbox.Config
	modelPolicy      modelpolicy.Resolved
	modelDiagnostics modelpolicy.Diagnostics
	budgetsSlice     budgets.Config
	importsResult    *parser.ImportsResult
	// modelChoiceDeclared is true when the workflow or its resolved imports choose a
	// model or routing configuration; compiler-synthesized fallback models do not count.
	modelChoiceDeclared bool
}

type engineResolution struct {
	*Compiler
	engines engineBinding
}

func (c *Compiler) newEngineResolution() engineResolution {
	return engineResolution{Compiler: c, engines: c.newEngineBinding()}
}

func (c engineResolution) enginePins() actionPinServices {
	return c.pinServicesFor(c.engines)
}

// setupEngineAndImports configures the AI engine, processes imports, and validates network/sandbox settings.
// This function handles:
// - Engine extraction and validation
// - Import processing and merging
// - Network permissions setup
// - Sandbox configuration
// - Strict mode validations
func (c *Compiler) setupEngineAndImports(result *parser.FrontmatterResult, cleanPath string, content []byte, markdownDir string) (*engineSetupResult, error) {
	return c.newEngineResolution().setupEngineAndImportsWithConnectors(result, cleanPath, content, markdownDir, nil)
}

func (c engineResolution) setupEngineAndImportsWithConnectors(
	result *parser.FrontmatterResult,
	cleanPath string,
	content []byte,
	markdownDir string,
	connectorConfigs map[string]*WorkflowConnector,
) (*engineSetupResult, error) {
	orchestratorEngineLog.Printf("Setting up engine and processing imports")
	mainStrict, mainFeatures := c.resolveEngineStagePolicy(result.Frontmatter)
	mainModelPolicy := modelpolicy.Decode(modelPolicySection(result.Frontmatter))
	mainBudgets, err := decodeMainBudgets(result.Frontmatter)
	if err != nil {
		return nil, err
	}
	mainEngine, err := c.decodeAndValidateMainEngine(result.Frontmatter, mainModelPolicy, connectorConfigs, mainStrict)
	if err != nil {
		return nil, err
	}
	engineSetting, engineConfig, model := mainEngine.Setting, mainEngine.Config, mainEngine.Model
	mainNetwork, err := decodeMainNetwork(result.Frontmatter)
	if err != nil {
		return nil, err
	}
	preMergeNetwork := network.ApplyDefault(mainNetwork)
	if err := c.runStrictFrontmatterValidations(result.Frontmatter, &preMergeNetwork, mainEngine, mainStrict, mainFeatures); err != nil {
		return nil, err
	}
	engineSetting, engineConfig = c.applyEngineOverride(engineSetting, engineConfig)
	engineSetting, engineConfig, selectsEngine := c.injectBuiltinEngineImportIfNeeded(result.Frontmatter, mainEngine.IsStringForm, mainEngine.SelectsEngine, engineSetting, engineConfig)
	if err := c.validateEarlyEngineSetting(result.Frontmatter, engineSetting, engineConfig); err != nil {
		return nil, c.formatUnknownEngineError(result, cleanPath, content, err)
	}
	importsResult, resolvedNetwork, err := c.processEngineImportsAndMerge(result, cleanPath, content, markdownDir, engineSetting, mainNetwork, mainStrict)
	if err != nil {
		return nil, err
	}
	sandboxSlice, err := c.resolveSandbox(result.Frontmatter, importsResult)
	if err != nil {
		return nil, err
	}
	importedSummary := extractImportedEngineSummary(importsResult.Frontmatters)
	engineSetting, engineConfig, model, importedEngineDefinitions, err := c.resolveEngineFromIncludesAndImports(
		result,
		markdownDir,
		importedSummary.engines,
		selectsEngine,
		mainEngine.DisablesModelRouting,
		engineSetting,
		engineConfig,
		model,
	)
	if err != nil {
		return nil, err
	}
	modelPolicy, diagnostics, err := resolveModelPolicy(mainModelPolicy, importsResult)
	if err != nil {
		return nil, err
	}
	mergedImportedModel, importedModelChoice := foldImportedEngineModelPreferences(importedSummary.perImportPrefs, modelPolicy.ImportFacts)
	modelChoiceDeclared := declaresModelOrRoutingChoice(mainEngine.DeclaresModelChoice, model, importedEngineDefinitions, mergedImportedModel, importedModelChoice, modelPolicy)
	var engineMaxTurns string
	if engineConfig != nil {
		engineMaxTurns = engineConfig.DeprecatedMaxTurns
	}
	budgetsSlice := c.resolveBudgets(mainBudgets, importsResult, engineMaxTurns)
	engineConfig, model = c.applyEngineImportDefaults(engineImportDefaultsOptions{
		engineConfig:              engineConfig,
		model:                     model,
		engineSetting:             engineSetting,
		importedMCPToolTimeout:    importedSummary.mcpToolTimeout,
		importedMCPSessionTimeout: importedSummary.mcpSessionTimeout,
		importedModel:             mergedImportedModel,
		importedEngineDefinitions: importedEngineDefinitions,
	})
	model, err = applyRouterModelValue(engineConfig, model, modelPolicy.RouterShortlist)
	if err != nil {
		return nil, err
	}
	agenticEngine, err := c.resolveEngineRuntimeConfig(engineSetting, engineConfig, budgetsSlice)
	if err != nil {
		return nil, c.formatUnknownEngineError(result, cleanPath, content, err)
	}
	if agenticEngine.GetCapabilities().MaxTurns {
		budgetsSlice = budgetsSlice.WithDefaultMaxTurns(compilerenv.ResolveDefaultMaxTurns(""))
	}
	if behaviorEngine, ok := agenticEngine.(*BehaviorDefinedEngine); ok && model == "" && parser.BuiltinVirtualFileExists(builtinEnginePath(agenticEngine.GetID())) {
		model = behaviorEngine.definition.Models.Default
	}
	if _, ok := agenticEngine.(*AgyEngine); ok && model == "" {
		model = constants.AgyDefaultModel
	}
	networkSlice, sandboxSlice, err := c.runPostEngineValidations(result.Frontmatter, engineSetting, engineConfig, budgetsSlice, resolvedNetwork, sandboxSlice, agenticEngine, importsResult, mainStrict)
	if err != nil {
		return nil, err
	}
	c.emitGeminiDeprecationNotice(agenticEngine)
	return &engineSetupResult{
		engines:             c.engines,
		engineSetting:       engineSetting,
		model:               model,
		engineConfig:        engineConfig,
		mainEngine:          mainEngine,
		agenticEngine:       agenticEngine,
		networkSlice:        networkSlice,
		sandboxSlice:        sandboxSlice,
		modelPolicy:         modelPolicy,
		modelDiagnostics:    diagnostics,
		budgetsSlice:        budgetsSlice,
		importsResult:       importsResult,
		modelChoiceDeclared: modelChoiceDeclared,
	}, nil
}

func (c engineResolution) decodeAndValidateMainEngine(
	frontmatter map[string]any,
	mainModelPolicy modelpolicy.Config,
	connectorConfigs map[string]*WorkflowConnector,
	strict bool,
) (engineconfig.Declaration, error) {
	decoded := c.decodeMainEngine(frontmatter, mainModelPolicy.Model)
	if err := applyWorkflowConnectorInference(&decoded, frontmatter["env"], mainModelPolicy, connectorConfigs); err != nil {
		return engineconfig.Declaration{}, err
	}
	if err := c.withStrictMode(strict, func() error {
		return validateEngineCooldown(decoded.Config)
	}); err != nil {
		return engineconfig.Declaration{}, err
	}
	if err := c.engines.validateAndRegisterInlineEngineConfig(decoded.Config); err != nil {
		return engineconfig.Declaration{}, err
	}
	return decoded, nil
}

func (c *Compiler) formatUnknownEngineError(result *parser.FrontmatterResult, cleanPath string, content []byte, err error) error {
	var unknownErr *unknownEngineError
	if !errors.As(err, &unknownErr) {
		return err
	}

	line, column := findEngineIDPosition(result)
	if line == 0 {
		return err
	}
	return formatCompilerErrorWithContext(cleanPath, line, column, "error", err.Error(), err, readSourceContextLines(content, line))
}

func (c *Compiler) emitGeminiDeprecationNotice(engine CodingAgentEngine) {
	if engine.GetID() != string(constants.GeminiEngine) {
		return
	}
	if c.batchMode {
		c.featureUsage["gemini deprecation"]++
	} else if !c.quiet {
		c.emitDiagnostic(console.FormatInfoMessageStderr("The gemini engine is deprecated in favor of the experimental agy engine. Use engine: agy where supported; retain engine: gemini for Google WIF or features Agy does not support. See https://github.github.com/gh-aw/engines/agy/"))
	}
}

// Import defaults can still change the engine config after this typo check.
// Imported definitions are registered later and must skip early resolution.
func (c engineResolution) validateEarlyEngineSetting(frontmatter map[string]any, engineSetting string, engineConfig *EngineConfig) error {
	if engineSetting == "" || c.engineOverride != "" || frontmatterDeclaresImports(frontmatter) {
		return nil
	}
	_, err := c.engines.engineCatalog.Resolve(engineSetting, engineConfig)
	if err != nil {
		orchestratorEngineLog.Printf("Early engine validation failed for %q: %v", engineSetting, err)
	}
	return err
}

// frontmatterDeclaresImports reports whether the workflow frontmatter declares any
// imports. Imported files may contribute an engine definition, so engine-name
// validation must be deferred until imports have been processed.
func frontmatterDeclaresImports(frontmatter map[string]any) bool {
	switch imports := frontmatter["imports"].(type) {
	case []any:
		return len(imports) > 0
	case []string:
		return len(imports) > 0
	case map[string]any:
		switch aw := imports["aw"].(type) {
		case []any:
			return len(aw) > 0
		case []string:
			return len(aw) > 0
		}
	}
	return false
}

func (c engineBinding) validateAndRegisterInlineEngineConfig(engineConfig *EngineConfig) error {
	if engineConfig == nil || !engineConfig.IsInlineDefinition {
		return nil
	}
	if err := c.validateEngineInlineDefinition(engineConfig); err != nil {
		return err
	}
	if err := c.validateEngineAuthDefinition(engineConfig); err != nil {
		return err
	}
	c.registerInlineEngineDefinition(engineConfig)
	return nil
}

func (c engineResolution) runStrictFrontmatterValidations(frontmatter map[string]any, networkPermissions *NetworkPermissions, mainEngine engineconfig.Declaration, strict bool, features map[string]any) error {
	return c.withStrictMode(strict, func() error {
		orchestratorEngineLog.Printf("Performing strict mode validation (strict=%v)", c.effectiveStrictMode())
		if err := c.validateStrictMode(frontmatter, networkPermissions, features); err != nil {
			orchestratorEngineLog.Printf("Strict mode validation failed: %v", err)
			return err
		}
		validations := []struct {
			name string
			fn   func() error
		}{
			{name: "Env secrets", fn: func() error { return c.validateEarlyEnvSecretsForEngine(frontmatter, mainEngine) }},
			{name: "Steps secrets", fn: func() error { return c.validateStepsSecrets(frontmatter) }},
			{name: "Step shell scripts", fn: func() error { return c.validateStepShellScripts(frontmatter) }},
		}
		for _, validation := range validations {
			if err := validation.fn(); err != nil {
				orchestratorEngineLog.Printf("%s validation failed: %v", validation.name, err)
				return err
			}
		}
		return nil
	})
}

func (c *Compiler) withStrictMode(strict bool, fn func() error) error {
	previous := c.strictMode
	c.strictMode = strict
	defer func() { c.strictMode = previous }()
	return fn()
}

func (c *Compiler) applyEngineOverride(engineSetting string, engineConfig *EngineConfig) (string, *EngineConfig) {
	if c.engineOverride == "" {
		return engineSetting, engineConfig
	}
	if engineSetting != "" && engineSetting != c.engineOverride {
		c.emitCountedWarning(console.FormatWarningMessage(fmt.Sprintf("Command line --engine %s overrides markdown file engine: %s", c.engineOverride, engineSetting)))
	}
	if engineConfig != nil {
		engineConfig.ID = c.engineOverride
	}
	return c.engineOverride, engineConfig
}

func (c engineResolution) injectBuiltinEngineImportIfNeeded(frontmatter map[string]any, isStringForm, selectsEngine bool, engineSetting string, engineConfig *EngineConfig) (string, *EngineConfig, bool) {
	if c.engineOverride != "" || !isStringForm || engineSetting == "" {
		return engineSetting, engineConfig, selectsEngine
	}
	if c.engines.engineRuntimeID(engineSetting) != engineSetting {
		return engineSetting, engineConfig, selectsEngine
	}
	builtinPath := builtinEnginePath(engineSetting)
	if !parser.BuiltinVirtualFileExists(builtinPath) {
		return engineSetting, engineConfig, selectsEngine
	}
	orchestratorEngineLog.Printf("Injecting builtin engine import: %s", builtinPath)
	addImportToFrontmatter(frontmatter, builtinPath)
	delete(frontmatter, "engine")
	return "", nil, false
}

func (c *Compiler) processEngineImportsAndMerge(
	result *parser.FrontmatterResult,
	cleanPath string,
	content []byte,
	markdownDir string,
	engineSetting string,
	mainNetwork network.Config,
	strict bool,
) (*parser.ImportsResult, network.Config, error) {
	orchestratorEngineLog.Printf("Processing imports from frontmatter")
	importCache := c.getSharedImportCache()
	importsResult, err := parser.ProcessImportsFromFrontmatterWithSource(result.Frontmatter, markdownDir, importCache, cleanPath, string(content))
	if err != nil {
		orchestratorEngineLog.Printf("Import processing failed: %v", err)
		var cycleErr *parser.ImportCycleError
		if errors.As(err, &cycleErr) {
			return nil, network.Config{}, parser.FormatImportCycleError(cycleErr)
		}
		return nil, network.Config{}, err
	}
	if err := scanImportedMarkdownFiles(c.diagnosticSink, importsResult.ImportedFiles, markdownDir, importCache); err != nil {
		return nil, network.Config{}, err
	}
	resolvedNetwork, err := c.resolveNetwork(strict, mainNetwork, importsResult)
	if err != nil {
		orchestratorEngineLog.Printf("Network permissions resolution failed: %v", err)
		return nil, network.Config{}, err
	}
	if err := c.validateImportedPermissions(result.Frontmatter, importsResult.Frontmatters); err != nil {
		orchestratorEngineLog.Printf("Included permissions validation failed: %v", err)
		return nil, network.Config{}, fmt.Errorf("permission validation failed: %w", err)
	}
	return importsResult, resolvedNetwork, nil
}

func scanImportedMarkdownFiles(sink diagnosticSink, importedFiles []string, markdownDir string, importCache *parser.ImportCache) error {
	for _, importedFile := range importedFiles {
		importFilePath := importedFile
		if idx := strings.Index(importFilePath, "#"); idx >= 0 {
			importFilePath = importFilePath[:idx]
		}
		if !shouldScanImportedMarkdown(importFilePath) {
			continue
		}
		fullPath, resolveErr := parser.ResolveIncludePath(importFilePath, markdownDir, importCache)
		if resolveErr != nil {
			if err := importCache.Context().Err(); err != nil {
				return err
			}
			orchestratorEngineLog.Printf("Skipping security scan for unresolvable import: %s: %v", importedFile, resolveErr)
			sink.emitDiagnostic(console.FormatWarningMessage(fmt.Sprintf("Skipping security scan for unresolvable import '%s': %v", importedFile, resolveErr)))
			continue
		}
		importContent, readErr := parser.ReadFile(fullPath)
		if readErr != nil {
			orchestratorEngineLog.Printf("Skipping security scan for unreadable import: %s: %v", fullPath, readErr)
			sink.emitDiagnostic(console.FormatWarningMessage(fmt.Sprintf("Skipping security scan for unreadable import '%s' (resolved path: %s): %v", importedFile, fullPath, readErr)))
			continue
		}
		if findings := scanImportedMarkdownSecurity(string(importContent)); len(findings) > 0 {
			orchestratorEngineLog.Printf("Security scan failed for imported file: %s (%d findings)", importedFile, len(findings))
			return fmt.Errorf("imported workflow '%s' failed security scan: %s", importedFile, FormatSecurityFindings(findings, importedFile))
		}
	}
	return nil
}

func (c engineResolution) resolveEngineFromIncludesAndImports(
	result *parser.FrontmatterResult,
	markdownDir string,
	importedEngines []string,
	selectsEngine bool,
	mainDisablesModelRouting bool,
	engineSetting string,
	engineConfig *EngineConfig,
	model string,
) (string, *EngineConfig, string, []string, error) {
	orchestratorEngineLog.Printf("Expanding includes for engine configurations")
	includedEngines, err := parser.ExpandIncludesForEngines(result.Markdown, markdownDir, c.getSharedImportCache())
	if err != nil {
		orchestratorEngineLog.Printf("Failed to expand includes for engines: %v", err)
		return "", nil, "", nil, fmt.Errorf("failed to expand includes for engines: %w", err)
	}
	allEngines := slices.Concat(importedEngines, includedEngines)
	orchestratorEngineLog.Printf("Validating single engine specification")
	finalEngineSetting, err := c.validateSingleEngineSpecification(engineSetting, allEngines)
	if err != nil {
		orchestratorEngineLog.Printf("Engine specification validation failed: %v", err)
		return "", nil, "", nil, err
	}
	if finalEngineSetting != "" {
		engineSetting = finalEngineSetting
	}
	for _, engineJSON := range allEngines {
		if err := c.engines.registerNamedEngineDefinitionFromJSON(engineJSON); err != nil {
			return "", nil, "", nil, fmt.Errorf("failed to register engine definition from included file: %w", err)
		}
	}
	engineConfig, model, err = c.mergeImportedEngineConfig(selectsEngine, allEngines, engineConfig, model)
	if err != nil {
		return "", nil, "", nil, err
	}
	engineConfig = c.mergeImportedModelRoutingConfigs(engineConfig, allEngines, mainDisablesModelRouting)
	if engineSetting == "" {
		defaultEngine := c.engines.engineRegistry.GetDefaultEngine()
		engineSetting = defaultEngine.GetID()
		workflowLog.Printf("No 'engine:' setting found, defaulting to: %s", engineSetting)
	}
	if engineConfig == nil {
		engineConfig = &EngineConfig{ID: engineSetting}
	} else if engineConfig.ID == "" && engineSetting != "" {
		engineConfig.ID = engineSetting
		orchestratorEngineLog.Printf("Normalized engineConfig.ID from engineSetting: %s", engineSetting)
	}
	return engineSetting, engineConfig, model, allEngines, nil
}

// mergeImportedModelRoutingConfigs merges imported routing objects into the
// resolved engine config. An explicit `model-routing: false` in the main workflow
// wins over imported routing; an imported `false` applies only when no routing
// object is configured, and is preserved as ModelRoutingDisabled rather than
// collapsing into an absent setting.
func (c *Compiler) mergeImportedModelRoutingConfigs(engineConfig *EngineConfig, importedEngines []string, mainDisabled bool) *EngineConfig {
	if engineConfig == nil {
		return nil
	}
	importedDisabled := false
	defer func() {
		switch {
		case mainDisabled:
			engineConfig.ModelRouting = nil
			engineConfig.ModelRoutingDisabled = true
		case engineConfig.ModelRouting != nil:
			engineConfig.ModelRoutingDisabled = false
		case importedDisabled:
			engineConfig.ModelRoutingDisabled = true
		}
	}()
	for _, engineJSON := range importedEngines {
		importedConfig, _, err := c.extractEngineConfigFromJSON(engineJSON)
		if err != nil {
			continue
		}
		if importedConfig.ID != "" && engineConfig.ID != "" && !strings.EqualFold(importedConfig.ID, engineConfig.ID) {
			continue
		}
		if importedConfig.ModelRoutingDisabled {
			importedDisabled = true
			continue
		}
		if importedConfig.ModelRouting == nil || mainDisabled {
			continue
		}
		if engineConfig.ModelRouting == nil {
			routing := *importedConfig.ModelRouting
			routing.AllowedModels = append([]string(nil), routing.AllowedModels...)
			engineConfig.ModelRouting = &routing
			continue
		}
		// An omitted allowed-models list means "any model", so it wins over any list.
		if engineConfig.ModelRouting.AllowedModels == nil || importedConfig.ModelRouting.AllowedModels == nil {
			engineConfig.ModelRouting.AllowedModels = nil
			continue
		}
		seen := make(map[string]struct{}, len(engineConfig.ModelRouting.AllowedModels))
		for _, model := range engineConfig.ModelRouting.AllowedModels {
			seen[model] = struct{}{}
		}
		for _, model := range importedConfig.ModelRouting.AllowedModels {
			if _, exists := seen[model]; exists {
				continue
			}
			engineConfig.ModelRouting.AllowedModels = append(engineConfig.ModelRouting.AllowedModels, model)
			seen[model] = struct{}{}
		}
	}
	return engineConfig
}

// mergeImportedEngineConfig resolves the engine config contributed by imports and
// included files. The main workflow frontmatter may produce a non-nil engineConfig
// without selecting an engine: top-level `model:`/`max-turns:`/budgets, or a
// preference-only `engine:` object (`model`/`mcp` only). Such a config carries only
// overrides, so the imported engine config must still be extracted and the overrides
// re-applied on top of it; otherwise imported settings such as `engine.auth` would be
// silently dropped.
func (c engineResolution) mergeImportedEngineConfig(
	selectsEngine bool,
	allEngines []string,
	engineConfig *EngineConfig,
	model string,
) (*EngineConfig, string, error) {
	if len(allEngines) == 0 {
		return engineConfig, model, nil
	}
	if engineConfig != nil && selectsEngine {
		// The main workflow selects its own engine, which wins. Only adopt
		// the model from the imported engine config when the main workflow does not
		// pin one, so that an engine.model pin in an import is not silently dropped.
		if model == "" {
			if _, extractedModel, extractErr := c.extractEngineConfigFromJSON(allEngines[0]); extractErr == nil && extractedModel != "" {
				model = extractedModel
				orchestratorEngineLog.Printf("Applied model from imported engine config: %s", model)
			}
		}
		return engineConfig, model, nil
	}
	orchestratorEngineLog.Printf("Extracting engine config from included file")
	if c.engineOverride == "" {
		allEngines = allEngines[:1]
	}
	for _, spec := range allEngines {
		importedConfig, extractedModel, err := c.extractEngineConfigFromJSON(spec)
		if err != nil {
			return nil, "", fmt.Errorf("failed to extract engine config from included file: %w", err)
		}
		// An imported definition registers an engine, but cannot replace a CLI override.
		if importedConfig == nil || (c.engineOverride != "" && importedConfig.ID != "" && !strings.EqualFold(importedConfig.ID, c.engineOverride)) {
			continue
		}
		applyMainWorkflowEngineOverrides(importedConfig, engineConfig)
		if model == "" {
			model = extractedModel
		}
		if err := c.engines.validateAndRegisterInlineEngineConfig(importedConfig); err != nil {
			return nil, "", err
		}
		return importedConfig, model, nil
	}
	return engineConfig, model, nil
}

// applyMainWorkflowEngineOverrides copies non-budget overrides declared by the
// main workflow (cooldown and preference-only `engine.mcp` settings) onto an
// engine config extracted from an import. Budget limits are resolved separately
// by the budgets slice and applied afterward. The copied fields must stay in
// sync with the preference keys accepted by engineconfig.IsPreferenceOnly
// (currently `model`, handled via the returned model, and `mcp`).
func applyMainWorkflowEngineOverrides(engineConfig, overrides *EngineConfig) {
	if engineConfig == nil || overrides == nil {
		return
	}
	if overrides.Cooldown != nil {
		engineConfig.Cooldown = overrides.Cooldown
	}
	if overrides.MCPSessionTimeout != "" {
		engineConfig.MCPSessionTimeout = overrides.MCPSessionTimeout
	}
	if overrides.MCPToolTimeout != "" {
		engineConfig.MCPToolTimeout = overrides.MCPToolTimeout
	}
}

type engineImportDefaultsOptions struct {
	engineConfig              *EngineConfig
	model                     string
	engineSetting             string
	importedMCPToolTimeout    string
	importedMCPSessionTimeout string
	importedModel             string
	importedEngineDefinitions []string
}

// applyEngineImportDefaults merges import-derived engine defaults into engineConfig.
// It mutates the provided config when non-nil and returns the effective pointer.
// Callers must always use the returned value because a new config may be allocated
// when the input engineConfig is nil.
func (c *Compiler) applyEngineImportDefaults(opts engineImportDefaultsOptions) (*EngineConfig, string) {
	engineConfig := opts.engineConfig
	model := opts.model
	if engineConfig == nil {
		engineConfig = &EngineConfig{ID: opts.engineSetting}
	}
	if engineConfig.MCPToolTimeout == "" && opts.importedMCPToolTimeout != "" {
		engineConfig.MCPToolTimeout = opts.importedMCPToolTimeout
		orchestratorEngineLog.Printf("Applied engine.mcp.tool-timeout from import: %s", engineConfig.MCPToolTimeout)
	}
	if engineConfig.MCPSessionTimeout == "" && opts.importedMCPSessionTimeout != "" {
		engineConfig.MCPSessionTimeout = opts.importedMCPSessionTimeout
		orchestratorEngineLog.Printf("Applied engine.mcp.session-timeout from import: %s", engineConfig.MCPSessionTimeout)
	}
	if model == "" && opts.importedModel != "" {
		model = opts.importedModel
		orchestratorEngineLog.Printf("Applied model preference from import: %s", model)
	}
	if engineConfig.Version == "" && engineConfig.ID != "" {
		if def := findImportedEngineDefinition(opts.importedEngineDefinitions, engineConfig.ID); def != nil && def.Version != "" {
			engineConfig.Version = def.Version
			orchestratorEngineLog.Printf("Applied default engine version from engine definition %q: %s", engineConfig.ID, engineConfig.Version)
		}
	}
	return engineConfig, model
}

func findImportedEngineDefinition(engineDefinitions []string, id string) *EngineDefinition {
	for _, engineJSON := range engineDefinitions {
		def, err := parseEngineDefinitionFromJSON(engineJSON)
		if err == nil && isEngineDefinitionForm(def) && def.ID == id {
			return def
		}
	}
	return nil
}

func (c engineResolution) resolveEngineRuntimeConfig(engineSetting string, engineConfig *EngineConfig, budgetsSlice budgets.Config) (CodingAgentEngine, error) {
	orchestratorEngineLog.Printf("Resolving engine setting: %s", engineSetting)
	resolvedEngine, err := c.engines.engineCatalog.Resolve(engineSetting, engineConfig)
	if err != nil {
		orchestratorEngineLog.Printf("Engine resolution failed: %v", err)
		return nil, err
	}
	agenticEngine := resolvedEngine.Runtime
	if err := validateEngineAllowedByPolicy(agenticEngine.GetID()); err != nil {
		return nil, err
	}
	if _, ok := agenticEngine.(*BehaviorDefinedEngine); ok && engineConfig != nil && engineConfig.Version == "" && parser.BuiltinVirtualFileExists(builtinEnginePath(agenticEngine.GetID())) {
		engineConfig.Version = resolvedEngine.Definition.Version
	}
	if agenticEngine.GetID() == string(constants.AgyEngine) {
		if err := validateAgyEngineConfig(engineConfig, budgetsSlice); err != nil {
			return nil, err
		}
		if engineConfig != nil && engineConfig.Version == "" {
			engineConfig.Version = string(constants.DefaultAgyVersion)
		}
	}
	workflowLog.Printf("AI engine: %s (%s)", agenticEngine.GetDisplayName(), engineSetting)
	if agenticEngine.GetID() == string(constants.AgyEngine) {
		c.emitDiagnostic(console.FormatInfoMessageStderr("Using experimental engine: " + agenticEngine.GetDisplayName() + " (Gemini API key only; retain engine: gemini for WIF)"))
	} else if agenticEngine.IsExperimental() && c.verbose {
		c.emitDiagnostic(console.FormatWarningMessage("Using experimental engine: " + agenticEngine.GetDisplayName()))
		c.IncrementExperimentalWarningCount()
	}
	return agenticEngine, nil
}

func (c *Compiler) runPostEngineValidations(
	frontmatter map[string]any,
	engineSetting string,
	engineConfig *EngineConfig,
	budgetsSlice budgets.Config,
	networkSlice network.Config,
	sandboxSlice sandbox.Config,
	agenticEngine CodingAgentEngine,
	importsResult *parser.ImportsResult,
	strict bool,
) (network.Config, sandbox.Config, error) {
	if err := validateEngineFeatures(engineConfig); err != nil {
		return networkSlice, sandboxSlice, err
	}
	sandboxConfig := &sandboxSlice
	networkSlice = enableFirewallByDefaultForCopilot(engineSetting, networkSlice, sandboxConfig)
	networkSlice = enableFirewallByDefaultForClaude(engineSetting, networkSlice, sandboxConfig)
	networkSlice = enableFirewallByDefaultForPi(engineSetting, networkSlice, sandboxConfig)
	networkSlice = enableFirewallByDefaultForGemini(engineSetting, networkSlice, sandboxConfig)
	if engineSetting == string(constants.AgyEngine) {
		networkSlice = enableFirewallByDefaultForEngine(engineSetting, networkSlice, sandboxConfig)
	}
	if err := validateMaxTurnsConfig(budgetsSlice, agenticEngine); err != nil {
		return networkSlice, sandboxSlice, err
	}
	if err := validateMaxToolDenialsConfig(engineConfig, budgetsSlice, agenticEngine); err != nil {
		return networkSlice, sandboxSlice, err
	}
	if err := validateMaxToolCallsConfig(engineConfig, budgetsSlice, agenticEngine); err != nil {
		return networkSlice, sandboxSlice, err
	}
	if err := validateProtectedSessionCaptureSandbox(agenticEngine, &WorkflowData{Sandbox: sandboxSlice, Network: networkSlice}); err != nil {
		return networkSlice, sandboxSlice, err
	}
	err := c.withStrictMode(strict, func() error {
		if err := validateEngineCooldown(engineConfig); err != nil {
			return err
		}
		orchestratorEngineLog.Printf("Validating strict firewall (strict=%v)", c.effectiveStrictMode())
		if err := c.validateStrictFirewall(engineSetting, &networkSlice, sandboxConfig); err != nil {
			orchestratorEngineLog.Printf("Strict firewall validation failed: %v", err)
			return err
		}
		orchestratorEngineLog.Printf("Validating strict sandbox customization (strict=%v)", c.effectiveStrictMode())
		resolvedSandbox, err := resolveStrictSandbox(sandboxSlice, c.effectiveStrictMode())
		if err != nil {
			orchestratorEngineLog.Printf("Strict sandbox customization validation failed: %v", err)
			return err
		}
		sandboxSlice = resolvedSandbox
		if err := c.checkNetworkSupport(agenticEngine, &networkSlice); err != nil {
			orchestratorEngineLog.Printf("Network support check failed: %v", err)
			return err
		}
		orchestratorEngineLog.Printf("Validating imported steps for agentic secrets (strict=%v)", c.effectiveStrictMode())
		if err := c.validateImportedStepsNoAgenticSecrets(engineConfig, engineSetting); err != nil {
			orchestratorEngineLog.Printf("Imported steps validation failed: %v", err)
			return err
		}
		orchestratorEngineLog.Printf("Validating checkout persist-credentials (strict=%v)", c.effectiveStrictMode())
		if err := c.validateCheckoutPersistCredentials(frontmatter, importsResult); err != nil {
			orchestratorEngineLog.Printf("Checkout persist-credentials validation failed: %v", err)
			return err
		}
		return nil
	})
	return networkSlice, sandboxSlice, err
}

func validateProtectedSessionCaptureSandbox(engine CodingAgentEngine, data *WorkflowData) error {
	behaviorEngine, ok := engine.(*BehaviorDefinedEngine)
	if !ok || !behaviorEngine.protectedSessionCaptureEnabled() {
		return nil
	}
	return validateNativeSessionCapture(data)
}

func validateNativeSessionCapture(input engineInput) error {
	data := engineSettings(input)
	if isFirewallDisabledBySandboxAgent(data) {
		return errors.New("protected-session-capture requires sandbox.agent to be enabled")
	}
	if !awfVersionAtLeast(getFirewallConfig(data), constants.AWFProtectedCommandOutputMinVersion) {
		return fmt.Errorf("protected-session-capture requires AWF %s or newer; update sandbox.agent.version", constants.AWFProtectedCommandOutputMinVersion)
	}
	if isCloudHypervisorRuntime(data) || isNVXRuntime(data) {
		return errors.New("protected-session-capture requires a Docker runtime; AWF native command output capture does not support microVM runtimes")
	}
	if agent := getAgentConfig(data); agent != nil {
		for _, arg := range agent.Args {
			flag, _, _ := strings.Cut(arg, "=")
			switch flag {
			case "--tty", "--enable-dind", "--container-runtime":
				return fmt.Errorf("protected-session-capture does not support sandbox.agent.args flag %s; use a non-TTY Docker runtime without agent Docker-socket access", flag)
			}
		}
	}
	return nil
}

// shouldScanImportedMarkdown reports whether an import path should be processed by
// markdown security scanning.
func shouldScanImportedMarkdown(importFilePath string) bool {
	if parser.IsWorkflowSpec(importFilePath) {
		importFilePath, _, _ = strings.Cut(importFilePath, "@")
	}
	if !strings.HasSuffix(importFilePath, ".md") {
		return false
	}
	return !strings.HasPrefix(importFilePath, parser.BuiltinPathPrefix)
}

// addImportToFrontmatter appends importPath to the "imports" slice in frontmatter.
// It handles the case where "imports" may be absent, a []any, a []string, or a
// single string (which is converted to a two-element slice preserving the original value).
// When "imports" is an object (map) with an "aw" subfield, the path is appended to "aw".
// Any other unexpected type is left unchanged and importPath is not injected.
func addImportToFrontmatter(frontmatter map[string]any, importPath string) {
	existing, hasImports := frontmatter["imports"]
	if !hasImports {
		frontmatter["imports"] = []any{importPath}
		return
	}
	switch v := existing.(type) {
	case []any:
		frontmatter["imports"] = append(v, importPath)
	case []string:
		newSlice := make([]any, 0, len(v)+1)
		for _, s := range v {
			newSlice = append(newSlice, s)
		}
		newSlice = append(newSlice, importPath)
		frontmatter["imports"] = newSlice
	case string:
		// Single string import — preserve it and append the new one.
		frontmatter["imports"] = []any{v, importPath}
	case map[string]any:
		// Object form — append to the "aw" subfield.
		if awAny, hasAW := v["aw"]; hasAW {
			switch aw := awAny.(type) {
			case []any:
				v["aw"] = append(aw, importPath)
			case []string:
				newSlice := make([]any, 0, len(aw)+1)
				for _, s := range aw {
					newSlice = append(newSlice, s)
				}
				newSlice = append(newSlice, importPath)
				v["aw"] = newSlice
			}
		} else {
			// No "aw" subfield yet — create it.
			v["aw"] = []any{importPath}
		}
		// For any other unexpected type, leave the field untouched so the
		// downstream parser can still report its own error for the invalid value.
	}
}
