package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
)

var orchestratorEngineLog = logger.New("workflow:compiler_orchestrator_engine")

// engineSetupResult holds the results of engine configuration and validation
type engineSetupResult struct {
	engineSetting      string
	model              string
	engineConfig       *EngineConfig
	agenticEngine      CodingAgentEngine
	networkPermissions *NetworkPermissions
	sandboxSlice       sandbox.Config
	importsResult      *parser.ImportsResult
	configSteps        []map[string]any // steps returned by RenderConfig (may be nil)
	// modelChoiceDeclared is true when the workflow or its resolved imports choose a
	// model or routing configuration; compiler-synthesized fallback models do not count.
	modelChoiceDeclared bool
}

// setupEngineAndImports configures the AI engine, processes imports, and validates network/sandbox settings.
// This function handles:
// - Engine extraction and validation
// - Import processing and merging
// - Network permissions setup
// - Sandbox configuration
// - Strict mode validations
func (c *Compiler) setupEngineAndImports(result *parser.FrontmatterResult, cleanPath string, content []byte, markdownDir string) (*engineSetupResult, error) {
	orchestratorEngineLog.Printf("Setting up engine and processing imports")
	engineSetting, engineConfig, model, err := c.extractAndValidateEngineConfig(result.Frontmatter)
	if err != nil {
		return nil, err
	}
	preservedMaxTurns, preservedMaxAICredits, preservedMaxRuns, preservedMaxTurnCacheMisses := extractEngineBudgetLimits(engineConfig)
	networkPermissions := defaultNetworkPermissions(c.extractNetworkPermissions(result.Frontmatter))
	if err := c.runStrictFrontmatterValidations(result.Frontmatter, networkPermissions); err != nil {
		return nil, err
	}
	engineSetting, engineConfig = c.applyEngineOverride(engineSetting, engineConfig)
	engineSetting, engineConfig = c.injectBuiltinEngineImportIfNeeded(result.Frontmatter, engineSetting, engineConfig)
	if err := c.validateEarlyEngineSetting(result.Frontmatter, engineSetting, engineConfig); err != nil {
		return nil, c.formatUnknownEngineError(result, cleanPath, content, err)
	}
	importsResult, networkPermissions, err := c.processEngineImportsAndMerge(result, cleanPath, content, markdownDir, engineSetting, networkPermissions)
	if err != nil {
		return nil, err
	}
	sandboxSlice, err := c.resolveSandbox(result.Frontmatter, importsResult)
	if err != nil {
		return nil, err
	}
	engineSetting, engineConfig, model, importedEngineDefinitions, err := c.resolveEngineFromIncludesAndImports(result, markdownDir, importsResult, engineSetting, engineConfig, model)
	if err != nil {
		return nil, err
	}
	modelChoiceDeclared := declaresModelOrRoutingChoice(result.Frontmatter, model, importedEngineDefinitions, importsResult.MergedEngineModel, importsResult.EngineModelChoiceDeclared)
	engineConfig, model = c.applyEngineImportDefaults(engineImportDefaultsOptions{
		engineConfig:                engineConfig,
		model:                       model,
		engineSetting:               engineSetting,
		importsResult:               importsResult,
		importedEngineDefinitions:   importedEngineDefinitions,
		preservedMaxTurns:           preservedMaxTurns,
		preservedMaxAICredits:       preservedMaxAICredits,
		preservedMaxRuns:            preservedMaxRuns,
		preservedMaxTurnCacheMisses: preservedMaxTurnCacheMisses,
	})
	shortlist, err := workflowRouterShortlist(result.Frontmatter, importsResult.RouterShortlists)
	if err != nil {
		return nil, err
	}
	model, err = applyRouterModelValue(engineConfig, model, shortlist)
	if err != nil {
		return nil, err
	}
	agenticEngine, configSteps, err := c.resolveEngineRuntimeConfig(engineSetting, engineConfig)
	if err != nil {
		return nil, c.formatUnknownEngineError(result, cleanPath, content, err)
	}
	if behaviorEngine, ok := agenticEngine.(*BehaviorDefinedEngine); ok && model == "" && parser.BuiltinVirtualFileExists(builtinEnginePath(agenticEngine.GetID())) {
		model = behaviorEngine.definition.Models.Default
	}
	if _, ok := agenticEngine.(*AgyEngine); ok && model == "" {
		model = constants.AgyDefaultModel
	}
	sandboxSlice, err = c.runPostEngineValidations(result.Frontmatter, engineSetting, engineConfig, networkPermissions, sandboxSlice, agenticEngine, importsResult)
	if err != nil {
		return nil, err
	}
	c.emitGeminiDeprecationNotice(agenticEngine)
	return &engineSetupResult{
		engineSetting:       engineSetting,
		model:               model,
		engineConfig:        engineConfig,
		agenticEngine:       agenticEngine,
		networkPermissions:  networkPermissions,
		sandboxSlice:        sandboxSlice,
		importsResult:       importsResult,
		configSteps:         configSteps,
		modelChoiceDeclared: modelChoiceDeclared,
	}, nil
}

func (c *Compiler) extractAndValidateEngineConfig(frontmatter map[string]any) (string, *EngineConfig, string, error) {
	setting, config, model := c.ExtractEngineConfig(frontmatter)
	if err := c.withEffectiveStrictMode(frontmatter, func() error {
		return validateEngineCooldown(config)
	}); err != nil {
		return "", nil, "", err
	}
	if err := c.validateAndRegisterInlineEngineConfig(config); err != nil {
		return "", nil, "", err
	}
	return setting, config, model, nil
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
		fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr("The gemini engine is deprecated in favor of the experimental agy engine. Use engine: agy where supported; retain engine: gemini for Google WIF or features Agy does not support. See https://github.github.com/gh-aw/engines/agy/"))
	}
}

// Import defaults can still change the engine config after this typo check.
// Imported definitions are registered later and must skip early resolution.
func (c *Compiler) validateEarlyEngineSetting(frontmatter map[string]any, engineSetting string, engineConfig *EngineConfig) error {
	if engineSetting == "" || c.engineOverride != "" || frontmatterDeclaresImports(frontmatter) {
		return nil
	}
	_, err := c.engineCatalog.Resolve(engineSetting, engineConfig)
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

func extractEngineBudgetLimits(engineConfig *EngineConfig) (string, int64, int, int) {
	if engineConfig == nil {
		return "", 0, 0, 0
	}
	return engineConfig.MaxTurns, engineConfig.MaxAICredits, engineConfig.MaxRuns, engineConfig.MaxTurnCacheMisses
}

func defaultNetworkPermissions(networkPermissions *NetworkPermissions) *NetworkPermissions {
	if networkPermissions != nil {
		return networkPermissions
	}
	return &NetworkPermissions{Allowed: []string{"defaults"}}
}

func (c *Compiler) validateAndRegisterInlineEngineConfig(engineConfig *EngineConfig) error {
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

func (c *Compiler) runStrictFrontmatterValidations(frontmatter map[string]any, networkPermissions *NetworkPermissions) error {
	return c.withEffectiveStrictMode(frontmatter, func() error {
		orchestratorEngineLog.Printf("Performing strict mode validation (strict=%v)", c.strictMode)
		if err := c.validateStrictMode(frontmatter, networkPermissions); err != nil {
			orchestratorEngineLog.Printf("Strict mode validation failed: %v", err)
			return err
		}
		validations := []struct {
			name string
			fn   func(map[string]any) error
		}{
			{name: "Env secrets", fn: c.validateEarlyEnvSecrets},
			{name: "Steps secrets", fn: c.validateStepsSecrets},
			{name: "Step shell scripts", fn: c.validateStepShellScripts},
		}
		for _, validation := range validations {
			if err := validation.fn(frontmatter); err != nil {
				orchestratorEngineLog.Printf("%s validation failed: %v", validation.name, err)
				return err
			}
		}
		return nil
	})
}

func (c *Compiler) withEffectiveStrictMode(frontmatter map[string]any, fn func() error) error {
	initialStrictMode := c.strictMode
	c.strictMode = c.effectiveStrictMode(frontmatter)
	defer func() {
		c.strictMode = initialStrictMode
	}()
	return fn()
}

func (c *Compiler) applyEngineOverride(engineSetting string, engineConfig *EngineConfig) (string, *EngineConfig) {
	if c.engineOverride == "" {
		return engineSetting, engineConfig
	}
	if engineSetting != "" && engineSetting != c.engineOverride {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Command line --engine %s overrides markdown file engine: %s", c.engineOverride, engineSetting)))
		c.IncrementWarningCount()
	}
	if engineConfig != nil {
		engineConfig.ID = c.engineOverride
	}
	return c.engineOverride, engineConfig
}

func (c *Compiler) injectBuiltinEngineImportIfNeeded(frontmatter map[string]any, engineSetting string, engineConfig *EngineConfig) (string, *EngineConfig) {
	if c.engineOverride != "" || !isStringFormEngine(frontmatter) || engineSetting == "" {
		return engineSetting, engineConfig
	}
	builtinPath := builtinEnginePath(engineSetting)
	if !parser.BuiltinVirtualFileExists(builtinPath) {
		return engineSetting, engineConfig
	}
	orchestratorEngineLog.Printf("Injecting builtin engine import: %s", builtinPath)
	addImportToFrontmatter(frontmatter, builtinPath)
	delete(frontmatter, "engine")
	return "", nil
}

func (c *Compiler) processEngineImportsAndMerge(
	result *parser.FrontmatterResult,
	cleanPath string,
	content []byte,
	markdownDir string,
	engineSetting string,
	networkPermissions *NetworkPermissions,
) (*parser.ImportsResult, *NetworkPermissions, error) {
	orchestratorEngineLog.Printf("Processing imports from frontmatter")
	importCache := c.getSharedImportCache()
	importsResult, err := parser.ProcessImportsFromFrontmatterWithSource(result.Frontmatter, markdownDir, importCache, cleanPath, string(content))
	if err != nil {
		orchestratorEngineLog.Printf("Import processing failed: %v", err)
		var cycleErr *parser.ImportCycleError
		if errors.As(err, &cycleErr) {
			return nil, nil, parser.FormatImportCycleError(cycleErr)
		}
		return nil, nil, err
	}
	if err := scanImportedMarkdownFiles(importsResult.ImportedFiles, markdownDir, importCache); err != nil {
		return nil, nil, err
	}
	if importsResult.MergedNetwork != "" {
		orchestratorEngineLog.Printf("Merging network permissions from imports")
		networkPermissions, err = c.MergeNetworkPermissions(networkPermissions, importsResult.MergedNetwork)
		if err != nil {
			orchestratorEngineLog.Printf("Network permissions merge failed: %v", err)
			return nil, nil, fmt.Errorf("failed to merge network permissions: %w", err)
		}
	}
	if importsResult.MergedPermissions != "" {
		orchestratorEngineLog.Printf("Validating included permissions")
		topLevelPermissions := c.extractPermissions(result.Frontmatter)
		if err := c.ValidateIncludedPermissions(topLevelPermissions, importsResult.MergedPermissions); err != nil {
			orchestratorEngineLog.Printf("Included permissions validation failed: %v", err)
			return nil, nil, fmt.Errorf("permission validation failed: %w", err)
		}
	}
	return importsResult, networkPermissions, nil
}

func scanImportedMarkdownFiles(importedFiles []string, markdownDir string, importCache *parser.ImportCache) error {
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
			orchestratorEngineLog.Printf("Skipping security scan for unresolvable import: %s: %v", importedFile, resolveErr)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Skipping security scan for unresolvable import '%s': %v", importedFile, resolveErr)))
			continue
		}
		importContent, readErr := parser.ReadFile(fullPath)
		if readErr != nil {
			orchestratorEngineLog.Printf("Skipping security scan for unreadable import: %s: %v", fullPath, readErr)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessage(fmt.Sprintf("Skipping security scan for unreadable import '%s' (resolved path: %s): %v", importedFile, fullPath, readErr)))
			continue
		}
		if findings := scanImportedMarkdownSecurity(string(importContent)); len(findings) > 0 {
			orchestratorEngineLog.Printf("Security scan failed for imported file: %s (%d findings)", importedFile, len(findings))
			return fmt.Errorf("imported workflow '%s' failed security scan: %s", importedFile, FormatSecurityFindings(findings, importedFile))
		}
	}
	return nil
}

func (c *Compiler) resolveEngineFromIncludesAndImports(
	result *parser.FrontmatterResult,
	markdownDir string,
	importsResult *parser.ImportsResult,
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
	allEngines := append(importsResult.MergedEngines, includedEngines...)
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
		if err := c.registerNamedEngineDefinitionFromJSON(engineJSON); err != nil {
			return "", nil, "", nil, fmt.Errorf("failed to register engine definition from included file: %w", err)
		}
	}
	engineConfig, model, err = c.mergeImportedEngineConfig(result.Frontmatter, allEngines, engineConfig, model)
	if err != nil {
		return "", nil, "", nil, err
	}
	engineConfig = c.mergeImportedModelRoutingConfigs(engineConfig, allEngines, mainEngineDisablesModelRouting(result.Frontmatter))
	if engineSetting == "" {
		defaultEngine := c.engineRegistry.GetDefaultEngine()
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

// mainEngineDisablesModelRouting reports whether the main workflow sets the
// explicit `engine.model-routing: false` opt-out.
func mainEngineDisablesModelRouting(frontmatter map[string]any) bool {
	engineObj, ok := frontmatter["engine"].(map[string]any)
	if !ok {
		return false
	}
	disabled, ok := normalizedEngineObject(engineObj)["model-routing"].(bool)
	return ok && !disabled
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
func (c *Compiler) mergeImportedEngineConfig(
	frontmatter map[string]any,
	allEngines []string,
	engineConfig *EngineConfig,
	model string,
) (*EngineConfig, string, error) {
	var firstEngine string
	if len(allEngines) > 0 {
		firstEngine = allEngines[0]
	} else {
		return engineConfig, model, nil
	}
	overrideConfig := engineConfig
	if engineConfig != nil && frontmatterSelectsEngine(frontmatter) {
		overrideConfig = nil
	}
	if engineConfig != nil && overrideConfig == nil {
		// The main workflow selects its own engine, which wins. Only adopt
		// the model from the imported engine config when the main workflow does not
		// pin one, so that an engine.model pin in an import is not silently dropped.
		if model == "" {
			if _, extractedModel, extractErr := c.extractEngineConfigFromJSON(firstEngine); extractErr == nil && extractedModel != "" {
				model = extractedModel
				orchestratorEngineLog.Printf("Applied model from imported engine config: %s", model)
			}
		}
		return engineConfig, model, nil
	}
	orchestratorEngineLog.Printf("Extracting engine config from included file")
	importedConfig, extractedModel, err := c.extractEngineConfigFromJSON(firstEngine)
	if err != nil {
		orchestratorEngineLog.Printf("Failed to extract engine config: %v", err)
		return nil, "", fmt.Errorf("failed to extract engine config from included file: %w", err)
	}
	applyMainWorkflowEngineOverrides(importedConfig, overrideConfig)
	// Preserve the model from the main workflow frontmatter if already set; only fall
	// back to the imported/shared workflow's model when the main workflow does not
	// specify one (main workflow model takes precedence).
	if model == "" {
		model = extractedModel
	}
	if err := c.validateAndRegisterInlineEngineConfig(importedConfig); err != nil {
		return nil, "", err
	}
	return importedConfig, model, nil
}

// frontmatterSelectsEngine reports whether the main workflow frontmatter actually
// selects an engine. A string `engine:` value, or an object carrying `id` or
// `runtime`, is a selection. An absent `engine:` key, or a preference-only object
// (only `model`/`mcp` keys, mirroring isModelOnlyEngineJSON), is not: the engine
// then comes from an import and the frontmatter config only carries overrides.
func frontmatterSelectsEngine(frontmatter map[string]any) bool {
	engine, hasEngine := frontmatter["engine"]
	if !hasEngine {
		return false
	}
	engineObj, ok := engine.(map[string]any)
	if !ok {
		return true
	}
	return !isPreferenceOnlyEngineObject(engineObj)
}

// isPreferenceOnlyEngineObject reports whether an `engine:` object only expresses
// model/MCP preferences without selecting an engine. It mirrors the semantics of
// isModelOnlyEngineJSON used when validating included engine specifications.
func isPreferenceOnlyEngineObject(engineObj map[string]any) bool {
	if _, hasID := engineObj["id"]; hasID {
		return false
	}
	if _, hasRuntime := engineObj["runtime"]; hasRuntime {
		return false
	}
	hasPreference := false
	for k := range engineObj {
		switch k {
		case "model", "mcp":
			hasPreference = true
		default:
			return false
		}
	}
	return hasPreference
}

// applyMainWorkflowEngineOverrides copies the overrides declared by the main workflow
// (top-level max-turns and budgets, plus preference-only `engine.mcp` settings) onto an
// engine config extracted from an import, so that main-workflow keys keep taking
// precedence over imported engine values. The copied fields must stay in sync with the
// preference keys accepted by isPreferenceOnlyEngineObject (currently `model`, handled via
// the returned model, and `mcp`); adding a preference key there requires copying the
// corresponding EngineConfig fields here so the override is not silently dropped.
func applyMainWorkflowEngineOverrides(engineConfig, overrides *EngineConfig) {
	if engineConfig == nil || overrides == nil {
		return
	}
	if overrides.Cooldown != nil {
		engineConfig.Cooldown = overrides.Cooldown
	}
	if overrides.MaxTurns != "" {
		engineConfig.MaxTurns = overrides.MaxTurns
	}
	if overrides.MaxToolDenials != "" {
		engineConfig.MaxToolDenials = overrides.MaxToolDenials
	}
	if overrides.MaxToolCalls != "" {
		engineConfig.MaxToolCalls = overrides.MaxToolCalls
	}
	if overrides.MaxRuns > 0 {
		engineConfig.MaxRuns = overrides.MaxRuns
	}
	if overrides.MaxTurnCacheMisses > 0 {
		engineConfig.MaxTurnCacheMisses = overrides.MaxTurnCacheMisses
	}
	if overrides.MaxAICredits != 0 {
		engineConfig.MaxAICredits = overrides.MaxAICredits
	}
	if overrides.MCPSessionTimeout != "" {
		engineConfig.MCPSessionTimeout = overrides.MCPSessionTimeout
	}
	if overrides.MCPToolTimeout != "" {
		engineConfig.MCPToolTimeout = overrides.MCPToolTimeout
	}
}

type engineImportDefaultsOptions struct {
	engineConfig                *EngineConfig
	model                       string
	engineSetting               string
	importsResult               *parser.ImportsResult
	importedEngineDefinitions   []string
	preservedMaxTurns           string
	preservedMaxAICredits       int64
	preservedMaxRuns            int
	preservedMaxTurnCacheMisses int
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
	applyEngineBudgetImportDefaults(engineConfig, opts)
	if engineConfig.MCPToolTimeout == "" && opts.importsResult.MergedEngineMCPToolTimeout != "" {
		engineConfig.MCPToolTimeout = opts.importsResult.MergedEngineMCPToolTimeout
		orchestratorEngineLog.Printf("Applied engine.mcp.tool-timeout from import: %s", engineConfig.MCPToolTimeout)
	}
	if engineConfig.MCPSessionTimeout == "" && opts.importsResult.MergedEngineMCPSessionTimeout != "" {
		engineConfig.MCPSessionTimeout = opts.importsResult.MergedEngineMCPSessionTimeout
		orchestratorEngineLog.Printf("Applied engine.mcp.session-timeout from import: %s", engineConfig.MCPSessionTimeout)
	}
	if model == "" && opts.importsResult.MergedEngineModel != "" {
		model = opts.importsResult.MergedEngineModel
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

func applyEngineBudgetImportDefaults(engineConfig *EngineConfig, opts engineImportDefaultsOptions) {
	if opts.preservedMaxTurns != "" {
		engineConfig.MaxTurns = opts.preservedMaxTurns
	}
	if opts.preservedMaxAICredits != 0 {
		engineConfig.MaxAICredits = opts.preservedMaxAICredits
	}
	if opts.preservedMaxRuns > 0 {
		engineConfig.MaxRuns = opts.preservedMaxRuns
	}
	if opts.preservedMaxTurnCacheMisses > 0 {
		engineConfig.MaxTurnCacheMisses = opts.preservedMaxTurnCacheMisses
	}
	if engineConfig.MaxTurns == "" && opts.importsResult.MergedMaxTurns != "" {
		var importedMaxTurns any
		if err := json.Unmarshal([]byte(opts.importsResult.MergedMaxTurns), &importedMaxTurns); err == nil {
			if parsed := parseMaxTurnsValue(importedMaxTurns); parsed != "" {
				engineConfig.MaxTurns = parsed
				orchestratorEngineLog.Printf("Applied max-turns from import")
			}
		}
	}
	if engineConfig.MaxToolDenials == "" && opts.importsResult.MergedMaxToolDenials != "" {
		var importedMaxToolDenials any
		if err := json.Unmarshal([]byte(opts.importsResult.MergedMaxToolDenials), &importedMaxToolDenials); err == nil {
			if parsed := parseMaxToolDenialsValue(importedMaxToolDenials); parsed != "" {
				engineConfig.MaxToolDenials = parsed
				orchestratorEngineLog.Printf("Applied max-tool-denials from import")
			}
		}
	}
	applyImportedMaxToolCalls(engineConfig, opts.importsResult)
	if engineConfig.MaxRuns <= 0 && opts.importsResult.MergedMaxRuns != "" {
		var importedMaxRuns any
		if err := json.Unmarshal([]byte(opts.importsResult.MergedMaxRuns), &importedMaxRuns); err == nil {
			if parsed := parseMaxRunsValue(importedMaxRuns); parsed > 0 {
				engineConfig.MaxRuns = parsed
				orchestratorEngineLog.Printf("Applied max-runs from import")
			}
		}
	}
	if engineConfig.MaxAICredits == 0 && opts.importsResult.MergedMaxAICredits != "" {
		var importedMaxAICredits any
		if err := json.Unmarshal([]byte(opts.importsResult.MergedMaxAICredits), &importedMaxAICredits); err == nil {
			if parsed := parseMaxAICreditsValue(importedMaxAICredits); parsed != 0 {
				engineConfig.MaxAICredits = parsed
				orchestratorEngineLog.Printf("Applied max-ai-credits from import")
			}
		}
	}
	if engineConfig.MaxTurnCacheMisses <= 0 && opts.importsResult.MergedMaxTurnCacheMisses != "" {
		var importedMaxTurnCacheMisses any
		if err := json.Unmarshal([]byte(opts.importsResult.MergedMaxTurnCacheMisses), &importedMaxTurnCacheMisses); err == nil {
			if parsed := parseMaxTurnCacheMissesValue(importedMaxTurnCacheMisses); parsed > 0 {
				engineConfig.MaxTurnCacheMisses = parsed
				orchestratorEngineLog.Printf("Applied max-turn-cache-misses from import")
			}
		}
	}
}

func applyImportedMaxToolCalls(engineConfig *EngineConfig, importsResult *parser.ImportsResult) {
	if engineConfig.MaxToolCalls != "" || importsResult.MergedMaxToolCalls == "" {
		return
	}
	var importedMaxToolCalls any
	if err := json.Unmarshal([]byte(importsResult.MergedMaxToolCalls), &importedMaxToolCalls); err != nil {
		return
	}
	if parsed := parseMaxToolCallsValue(importedMaxToolCalls); parsed != "" {
		engineConfig.MaxToolCalls = parsed
		orchestratorEngineLog.Printf("Applied max-tool-calls from import")
	}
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

func (c *Compiler) resolveEngineRuntimeConfig(engineSetting string, engineConfig *EngineConfig) (CodingAgentEngine, []map[string]any, error) {
	orchestratorEngineLog.Printf("Resolving engine setting: %s", engineSetting)
	resolvedEngine, err := c.engineCatalog.Resolve(engineSetting, engineConfig)
	if err != nil {
		orchestratorEngineLog.Printf("Engine resolution failed: %v", err)
		return nil, nil, err
	}
	agenticEngine := resolvedEngine.Runtime
	if _, ok := agenticEngine.(*BehaviorDefinedEngine); ok && engineConfig != nil && engineConfig.Version == "" && parser.BuiltinVirtualFileExists(builtinEnginePath(agenticEngine.GetID())) {
		engineConfig.Version = resolvedEngine.Definition.Version
	}
	if agenticEngine.GetID() == string(constants.AgyEngine) {
		if err := validateAgyEngineConfig(engineConfig); err != nil {
			return nil, nil, err
		}
		if engineConfig != nil && engineConfig.Version == "" {
			engineConfig.Version = string(constants.DefaultAgyVersion)
		}
	}
	const noDefaultMaxTurns = ""
	if engineConfig != nil && engineConfig.MaxTurns == "" && agenticEngine.GetCapabilities().MaxTurns {
		engineConfig.MaxTurns = compilerenv.ResolveDefaultMaxTurns(noDefaultMaxTurns)
	}
	orchestratorEngineLog.Printf("Calling RenderConfig for engine: %s", engineSetting)
	configSteps, err := agenticEngine.RenderConfig(resolvedEngine)
	if err != nil {
		orchestratorEngineLog.Printf("RenderConfig failed for engine %s: %v", engineSetting, err)
		return nil, nil, fmt.Errorf("engine %s RenderConfig failed: %w", engineSetting, err)
	}
	workflowLog.Printf("AI engine: %s (%s)", agenticEngine.GetDisplayName(), engineSetting)
	if agenticEngine.GetID() == string(constants.AgyEngine) {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr("Using experimental engine: "+agenticEngine.GetDisplayName()+" (Gemini API key only; retain engine: gemini for WIF)"))
	} else if agenticEngine.IsExperimental() && c.verbose {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage("Using experimental engine: "+agenticEngine.GetDisplayName()))
		c.IncrementExperimentalWarningCount()
	}
	return agenticEngine, configSteps, nil
}

func (c *Compiler) runPostEngineValidations(
	frontmatter map[string]any,
	engineSetting string,
	engineConfig *EngineConfig,
	networkPermissions *NetworkPermissions,
	sandboxSlice sandbox.Config,
	agenticEngine CodingAgentEngine,
	importsResult *parser.ImportsResult,
) (sandbox.Config, error) {
	sandboxConfig := sandboxConfigFromSlice(sandboxSlice)
	enableFirewallByDefaultForCopilot(engineSetting, networkPermissions, sandboxConfig)
	enableFirewallByDefaultForClaude(engineSetting, networkPermissions, sandboxConfig)
	enableFirewallByDefaultForPi(engineSetting, networkPermissions, sandboxConfig)
	enableFirewallByDefaultForGemini(engineSetting, networkPermissions, sandboxConfig)
	if engineSetting == string(constants.AgyEngine) {
		enableFirewallByDefaultForEngine(engineSetting, networkPermissions, sandboxConfig)
	}
	if err := validateMaxToolCallsConfig(engineConfig, agenticEngine); err != nil {
		return sandboxSlice, err
	}
	if err := validateProtectedSessionCaptureSandbox(agenticEngine, &WorkflowData{SandboxConfig: sandboxConfig, NetworkPermissions: networkPermissions}); err != nil {
		return sandboxSlice, err
	}
	err := c.withEffectiveStrictMode(frontmatter, func() error {
		if err := validateEngineCooldown(engineConfig); err != nil {
			return err
		}
		orchestratorEngineLog.Printf("Validating strict firewall (strict=%v)", c.strictMode)
		if err := c.validateStrictFirewall(engineSetting, networkPermissions, sandboxConfig); err != nil {
			orchestratorEngineLog.Printf("Strict firewall validation failed: %v", err)
			return err
		}
		orchestratorEngineLog.Printf("Validating strict sandbox customization (strict=%v)", c.strictMode)
		if c.strictMode {
			if err := sandboxSlice.ValidateStrictCustomization(); err != nil {
				orchestratorEngineLog.Printf("Strict sandbox customization validation failed: %v", err)
				return err
			}
			// Persist the strict-mode bare-agent default (for example sandbox: awf
			// combined with imported mounts) onto the resolved slice.
			sandboxSlice = sandboxSlice.WithStrictAgentDefault()
		}
		if err := c.checkNetworkSupport(agenticEngine, networkPermissions); err != nil {
			orchestratorEngineLog.Printf("Network support check failed: %v", err)
			return err
		}
		orchestratorEngineLog.Printf("Validating imported steps for agentic secrets (strict=%v)", c.strictMode)
		if err := c.validateImportedStepsNoAgenticSecrets(engineConfig, engineSetting); err != nil {
			orchestratorEngineLog.Printf("Imported steps validation failed: %v", err)
			return err
		}
		orchestratorEngineLog.Printf("Validating checkout persist-credentials (strict=%v)", c.strictMode)
		if err := c.validateCheckoutPersistCredentials(frontmatter, importsResult.MergedSteps); err != nil {
			orchestratorEngineLog.Printf("Checkout persist-credentials validation failed: %v", err)
			return err
		}
		return nil
	})
	return sandboxSlice, err
}

func validateProtectedSessionCaptureSandbox(engine CodingAgentEngine, data *WorkflowData) error {
	behaviorEngine, ok := engine.(*BehaviorDefinedEngine)
	if !ok || !behaviorEngine.protectedSessionCaptureEnabled() {
		return nil
	}
	return validateNativeSessionCapture(data)
}

func validateNativeSessionCapture(data *WorkflowData) error {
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

// isStringFormEngine reports whether the "engine" field in the given frontmatter is a
// plain string (e.g. "engine: copilot"), as opposed to an object with an "id" or
// "runtime" sub-key.
func isStringFormEngine(frontmatter map[string]any) bool {
	engine, exists := frontmatter["engine"]
	if !exists {
		return false
	}
	_, isString := engine.(string)
	return isString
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
