package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/validationerror"
	"github.com/github/gh-aw/pkg/workflow/engineconfig"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/network"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var engineLog = logger.New("workflow:engine")

const WorkflowCallNetworkAllowedEnvVar = "GH_AW_WORKFLOW_CALL_NETWORK_ALLOWED"

func injectWorkflowCallNetworkAllowedEnv(env map[string]string, input engineInput) {
	workflowData := engineSettings(input)
	if shouldUseWorkflowCallNetworkAllowedInput(workflowData) {
		env[WorkflowCallNetworkAllowedEnvVar] = fmt.Sprintf("${{ inputs.%s }}", NetworkAllowedInputName)
	}
}

type (
	EngineConfig       = model.EngineConfig
	InlineEngineDriver = model.InlineEngineDriver
	EngineAuthConfig   = model.EngineAuthConfig
)

// NetworkPermissions represents network access permissions for workflow execution
// Controls which domains the workflow can access during execution.
//
// The Allowed field specifies which domains/ecosystems are permitted:
//   - nil/not set: Use default ecosystem domains (backwards compatibility)
//   - []: Empty list means deny all network access
//   - ["defaults"]: Use default ecosystem domains
//   - ["defaults", "github", "python"]: Expand and merge multiple ecosystems
//   - ["example.com"]: Allow specific domain only
//
// Examples:
//
//  1. String format - use default domains only:
//     network: defaults
//     Result: NetworkPermissions{Allowed: ["defaults"], ExplicitlyDefined: true}
//
//  2. Object format - specify allowed ecosystems/domains:
//     network:
//     allowed:
//     - defaults      # Expands to default ecosystem domains (certs, JSON schema, Ubuntu, etc.)
//     - github        # Expands to GitHub ecosystem domains (*.githubusercontent.com, etc.)
//     - example.com   # Literal domain
//     Result: NetworkPermissions{Allowed: ["defaults", "github", "example.com"], ExplicitlyDefined: true}
//
//  3. Empty object - deny all network access:
//     network: {}
//     Result: NetworkPermissions{Allowed: [], ExplicitlyDefined: true}
//
// Ecosystem identifiers in the Allowed list are expanded to their corresponding domain lists.
// See GetAllowedDomains() for the list of supported ecosystem identifiers.
// NetworkPermissions is an alias for network.Config kept for exported domain
// helper signatures and tests.
type NetworkPermissions = network.Config

// HostedWebPolicy is an alias for network.HostedWebPolicy.
type HostedWebPolicy = network.HostedWebPolicy

// EngineNetworkConfig combines engine configuration with top-level network permissions
type EngineNetworkConfig struct {
	Engine  *EngineConfig
	Network *NetworkPermissions
}

// importedEnginePrefFact records preference-only engine.model / choice facts
// for one imported Markdown workflow in original breadth-first import order.
type importedEnginePrefFact struct {
	model          string
	choiceDeclared bool
}

// importedEngineSummary holds engine specifications, MCP timeouts, and per-import
// preference facts extracted directly from ordered imported frontmatters.
type importedEngineSummary struct {
	engines           []string
	mcpToolTimeout    string
	mcpSessionTimeout string
	// perImportPrefs aligns 1:1 with ImportsResult.Frontmatters in BFS order.
	perImportPrefs []importedEnginePrefFact
}

// decodeStringEngineName extracts a plain string engine name for pre-schema
// typo diagnostics without exposing raw frontmatter["engine"] lookups to callers.
func decodeStringEngineName(frontmatter map[string]any) (string, bool) {
	if frontmatter == nil {
		return "", false
	}
	engineValue, ok := frontmatter["engine"].(string)
	return engineValue, ok
}

// decodeConnectorInferenceSelection extracts an authored engine.inference value
// at the pre-schema connector normalization boundary.
func decodeConnectorInferenceSelection(frontmatter map[string]any) (any, bool) {
	if frontmatter == nil {
		return nil, false
	}
	engine, ok := frontmatter["engine"].(map[string]any)
	if !ok {
		return nil, false
	}
	raw, selected := engine["inference"]
	return raw, selected
}

// ExtractEngineNames collects sorted unique engine names referenced by a workflow's
// frontmatter engine section (including canonical string, id, runtime.id, pi, and
// multi-engine forecast fallback entries).
func ExtractEngineNames(frontmatter map[string]any) []string {
	if frontmatter == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var names []string
	addName := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" {
			return
		}
		if _, exists := seen[name]; exists {
			return
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	setting, config, _ := (&Compiler{}).ExtractEngineConfig(frontmatter)
	addName(setting)
	if config != nil {
		addName(config.ID)
	}
	var collect func(any)
	collect = func(value any) {
		switch typed := value.(type) {
		case string:
			addName(typed)
		case []any:
			for _, entry := range typed {
				collect(entry)
			}
		case map[string]any:
			for _, key := range []string{"id", "engine", "fallback", "fallbacks", "engines"} {
				if v, ok := typed[key]; ok {
					collect(v)
				}
			}
		}
	}
	collect(frontmatter["engine"])
	slices.Sort(names)
	return names
}

// ExtractEngineConfig extracts engine configuration from frontmatter, supporting both string and object formats.
// It returns the resolved engine setting, the parsed engine configuration, and the resolved model string.
func (c *Compiler) ExtractEngineConfig(frontmatter map[string]any) (string, *EngineConfig, string) {
	decoded := c.decodeMainEngine(frontmatter, modelpolicy.DecodeTopLevelModel(frontmatter[modelpolicy.ModelFieldName]))
	return decoded.Setting, decoded.Config, decoded.Model
}

func (c *Compiler) decodeMainEngine(frontmatter map[string]any, topLevelModel string) engineconfig.Declaration {
	d := engineconfig.DecodeMain(frontmatter, topLevelModel)
	restoreCooldownError(d.Config)
	return d
}

// Preserve the public error type without reporting the error before validation.
func restoreCooldownError(config *EngineConfig) {
	if config == nil {
		return
	}
	if err, ok := errors.AsType[validationerror.ValidationError](config.CooldownError); ok {
		config.CooldownError = NewValidationError(err.ValidationField(), err.ValidationValue(), err.ValidationReason(), err.ValidationSuggestion())
	}
}

// extractImportedEngineSummary extracts engine specifications, first-wins MCP
// timeouts, and per-import preference-only engine facts from ordered imported
// frontmatters in breadth-first order.
func extractImportedEngineSummary(frontmatters []parser.ImportedFrontmatter) importedEngineSummary {
	summary := importedEngineSummary{
		perImportPrefs: make([]importedEnginePrefFact, len(frontmatters)),
	}
	for i, imported := range frontmatters {
		engineVal, hasEngine := imported.Frontmatter["engine"]
		if !hasEngine {
			continue
		}
		engineLog.Printf("Found engine config in import: %s", imported.Path)
		switch v := engineVal.(type) {
		case string:
			if engineJSON, err := json.Marshal(v); err == nil {
				summary.engines = append(summary.engines, string(engineJSON))
			}
		case map[string]any:
			if mcpVal, hasMCP := v["mcp"]; hasMCP {
				extractImportedEngineMCPTimeouts(mcpVal, imported.Path, &summary.mcpToolTimeout, &summary.mcpSessionTimeout)
			}
			_, hasID := v["id"]
			_, hasRuntime := v["runtime"]
			if hasID || hasRuntime {
				if engineJSON, err := json.Marshal(v); err == nil {
					summary.engines = append(summary.engines, string(engineJSON))
				}
			} else {
				var pref importedEnginePrefFact
				for _, key := range []string{"model", "model-routing", "fallback-models"} {
					if _, ok := v[key]; ok {
						pref.choiceDeclared = true
					}
				}
				if modelStr, ok := v["model"].(string); ok && modelStr != "" {
					pref.model = modelStr
				}
				summary.perImportPrefs[i] = pref
			}
		default:
			if engineJSON, err := json.Marshal(engineVal); err == nil {
				summary.engines = append(summary.engines, string(engineJSON))
			}
		}
	}
	return summary
}

func extractImportedEngineMCPTimeouts(mcpVal any, importPath string, toolTimeout, sessionTimeout *string) {
	mcpMap, ok := mcpVal.(map[string]any)
	if !ok {
		return
	}
	if *toolTimeout == "" {
		if ttStr, ok := mcpMap["tool-timeout"].(string); ok && ttStr != "" {
			*toolTimeout = ttStr
			engineLog.Printf("Extracted engine.mcp.tool-timeout from import %s: %s", importPath, ttStr)
		}
	}
	if *sessionTimeout == "" {
		if stStr, ok := mcpMap["session-timeout"].(string); ok && stStr != "" {
			*sessionTimeout = stStr
			engineLog.Printf("Extracted engine.mcp.session-timeout from import %s: %s", importPath, stStr)
		}
	}
}

// foldImportedEngineModelPreferences combines per-import top-level model and
// explicit model-routing: false facts from modelpolicy with preference-only
// engine facts in the original shared breadth-first import order.
func foldImportedEngineModelPreferences(prefs []importedEnginePrefFact, facts []modelpolicy.ImportFact) (string, bool) {
	var mergedModel string
	var choiceDeclared bool
	n := max(len(prefs), len(facts))
	for i := range n {
		if i < len(facts) {
			fact := facts[i]
			if fact.RouterDisabled || fact.ModelDeclared {
				choiceDeclared = true
			}
			if fact.Model != "" && mergedModel == "" {
				mergedModel = fact.Model
			}
		}
		if i < len(prefs) {
			pref := prefs[i]
			if pref.choiceDeclared {
				choiceDeclared = true
			}
			if pref.model != "" && mergedModel == "" {
				mergedModel = pref.model
			}
		}
	}
	return mergedModel, choiceDeclared
}

// getAgenticEngine returns the agentic engine for the given engine setting
func (c engineBinding) getAgenticEngine(engineSetting string) (CodingAgentEngine, error) {
	if engineSetting == "" {
		defaultEngine := c.engineRegistry.GetDefaultEngine()
		engineLog.Printf("Using default engine: %s", defaultEngine.GetID())
		return defaultEngine, nil
	}

	engineLog.Printf("Getting agentic engine for setting: %s", engineSetting)

	if c.engineCatalog != nil {
		if def := c.engineCatalog.Get(engineSetting); def != nil && def.RuntimeID != "" {
			return c.engineRegistry.GetEngine(def.RuntimeID)
		}
	}

	// First try exact match
	if c.engineRegistry.IsValidEngine(engineSetting) {
		engine, err := c.engineRegistry.GetEngine(engineSetting)
		if err == nil {
			engineLog.Printf("Found engine by exact match: %s", engine.GetID())
		}
		return engine, err
	}

	// Try prefix match for backward compatibility
	engine, err := c.engineRegistry.GetEngineByPrefix(engineSetting)
	if err == nil {
		engineLog.Printf("Found engine by prefix match: %s", engine.GetID())
		return engine, nil
	}

	engineLog.Printf("Failed to find engine for setting %s: %v", engineSetting, err)

	validEngines := c.engineRegistry.GetSupportedEngines()
	suggestions := parser.FindClosestMatches(engineSetting, validEngines, 1)
	enginesStr := strings.Join(validEngines, ", ")

	errMsg := fmt.Sprintf("invalid engine: %s. Valid engines are: %s.\n\nExample:\nengine: copilot\n\nSee: %s",
		engineSetting, enginesStr, constants.DocsEnginesURL)
	if len(suggestions) > 0 {
		errMsg = fmt.Sprintf("invalid engine: %s. Valid engines are: %s.\n\nDid you mean: %s?\n\nExample:\nengine: copilot\n\nSee: %s",
			engineSetting, enginesStr, suggestions[0], constants.DocsEnginesURL)
	}

	return nil, errors.New(errMsg)
}

// extractEngineConfigFromJSON parses engine configuration from JSON string (from included files).
func (c *Compiler) extractEngineConfigFromJSON(engineJSON string) (*EngineConfig, string, error) {
	if engineJSON == "" {
		return nil, "", nil
	}

	var engineData any
	if err := json.Unmarshal([]byte(engineJSON), &engineData); err != nil {
		return nil, "", fmt.Errorf("engine configuration must contain valid JSON: %w", err)
	}

	_, config, model := engineconfig.Decode(engineData, "")
	restoreCooldownError(config)
	// Strict policy is validated after merging, using the main workflow's mode.
	if err := validateEngineCooldown(config); err != nil {
		return nil, "", err
	}
	return config, model, nil
}
