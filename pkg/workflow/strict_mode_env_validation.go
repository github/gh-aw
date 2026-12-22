// This file contains strict mode environment secrets validation functions.
//
// It validates that secrets are not exposed through the env section of workflows
// compiled with the --strict flag, and emits warnings in non-strict mode.

package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actionslanguageservice"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/engineconfig"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

// Keep credential classification separate from named-secret extraction, which
// also drives bindings for secrets but not github.token.
func credentialExpressionsFromMap(values map[string]string) ([]string, error) {
	result := make(map[string]struct{})
	for _, key := range sliceutil.SortedKeys(values) {
		value := values[key]
		spans, err := actionslanguageservice.ExtractExpressions(value)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", key, err)
		}
		for _, span := range spans {
			expression, err := actionslanguageservice.ParseSyntax(span.Content)
			if err != nil || expression == nil {
				if err == nil {
					err = errors.New("an expression was expected")
				}
				return nil, fmt.Errorf("%q: %w", key, err)
			}
			// Whole-context secrets serialization has its own validation pass.
			if expressionUsesCredentialReference(expression, true) {
				result[value[span.Start:span.End]] = struct{}{}
			}
		}
	}
	return sliceutil.SortedKeys(result), nil
}

// validateEnvSecrets detects secrets in the top-level env section and the engine.env section,
// raising an error in strict mode or a warning in non-strict mode. Secrets in env will be
// leaked to the agent container.
//
// For engine.env, env vars whose key matches a known agentic engine env var (returned by the
// engine's GetRequiredSecretNames) are allowed to carry secrets – this enables users to
// override the engine's default secret with an org-specific one, e.g.
//
//	COPILOT_GITHUB_TOKEN: ${{ secrets.MY_ORG_COPILOT_TOKEN }}
//
// No other engine.env var is allowed to have secrets.
func (c *Compiler) validateEnvSecrets(frontmatter map[string]any) error {
	return c.validateEnvSecretsWithModels(frontmatter, BuiltinModelAliases())
}

func (c *resolver) validateEarlyEnvSecrets(frontmatter map[string]any) error {
	mainEngine := c.decodeMainEngine(frontmatter, modelpolicy.DecodeTopLevelModel(frontmatter[modelpolicy.ModelFieldName]))
	return engineResolution{c, c.engineBinding}.validateEarlyEnvSecretsForEngine(c.effectiveStrictMode(), frontmatter, mainEngine)
}

func (c engineResolution) validateEarlyEnvSecretsForEngine(strict bool, frontmatter map[string]any, mainEngine engineconfig.Declaration) error {
	if frontmatterDeclaresImports(frontmatter) {
		// Validate the full top-level env after imported values have been merged.
		return nil
	}
	if mainEngine.Config != nil && len(mainEngine.Config.FallbackModels) > 0 {
		strictModeValidationLog.Printf("Fallback models configured (%d); deferring engine.env secret validation until imports are merged", len(mainEngine.Config.FallbackModels))
		// Provider aliases are not available until imports have been merged.
		return c.validateEnvSecretsSection(strict, frontmatter, "env", nil)
	}
	if err := c.validateEnvSecretsSection(strict, frontmatter, "env", nil); err != nil {
		return err
	}
	return c.validateEngineEnvSecrets(strict, mainEngine, BuiltinModelAliases())
}

func (c *resolver) validateEnvSecretsWithModels(frontmatter map[string]any, models map[string][]string) error {
	// Check top-level env section (no allowed overrides here)
	if err := c.validateEnvSecretsSection(c.effectiveStrictMode(), frontmatter, "env", nil); err != nil {
		return err
	}
	mainEngine := c.decodeMainEngine(frontmatter, modelpolicy.DecodeTopLevelModel(frontmatter[modelpolicy.ModelFieldName]))
	return engineResolution{c, c.engineBinding}.validateEngineEnvSecrets(c.effectiveStrictMode(), mainEngine, models)
}

func (c engineResolution) validateEngineEnvSecrets(strict bool, mainEngine engineconfig.Declaration, models map[string][]string) error {
	if len(mainEngine.AuthoredEnv) == 0 {
		return nil
	}
	// Determine which env var keys may carry secrets: those that the engine itself
	// requires (e.g. COPILOT_GITHUB_TOKEN for the copilot engine).
	allowedEnvVarKeys := c.engines.getEngineBaseEnvVarKeys(mainEngine.Setting)
	if mainEngine.Config != nil && len(mainEngine.Config.FallbackModels) > 0 {
		// Snapshot EngineConfig with the authored engine setting so post-resolution
		// defaulting of engineConfig.ID does not alter the authored allowlist lookup.
		authoredConfig := *mainEngine.Config
		authoredConfig.ID = mainEngine.Setting
		data := &WorkflowData{
			Engine:            &authoredConfig,
			Model:             mainEngine.Model,
			EngineDefinitions: EngineDefinitions{ByID: c.engines.engineCatalog.definitions},
			ModelPolicy:       modelpolicy.Resolved{Aliases: models},
		}
		strictModeValidationLog.Printf("Adding fallback provider secret keys to engine.env allowlist for engine=%s", mainEngine.Setting)
		for _, name := range fallbackProviderSecretNames(c.enginePins().settings(data)) {
			if allowedEnvVarKeys == nil {
				allowedEnvVarKeys = make(map[string]struct{})
			}
			allowedEnvVarKeys[name] = struct{}{}
		}
	}
	return c.validateEnvSecretsMap(strict, mainEngine.AuthoredEnv, "engine.env", allowedEnvVarKeys)
}

func (c engineResolution) validateResolvedEngineEnvSecrets(ctx *workflowBuildContext) error {
	strict := c.workflowStrict(ctx.workflowData)
	cfg := ctx.workflowData.Engine
	if frontmatterDeclaresImports(ctx.frontmatter.Frontmatter) || (cfg != nil && len(cfg.FallbackModels) > 0) {
		// Top-level env was already checked before imports were merged.
		if err := c.validateEngineEnvSecrets(strict, ctx.engineSetup.mainEngine, ctx.workflowData.ModelPolicy.Aliases); err != nil {
			return err
		}
	}
	if cfg != nil {
		credentialRefs, err := credentialExpressionsFromMap(cfg.Env)
		if err != nil {
			return fmt.Errorf("invalid expression in 'engine.env' section: %w", err)
		}
		if strict && len(credentialRefs) > 0 && !awfSupportsExcludeEnv(getFirewallConfig(ctx.workflowData)) {
			return fmt.Errorf("strict mode: secret configuration in 'engine.env' requires AWF %s or newer to keep secrets out of the agent container. Set sandbox.agent.version to %s or newer", constants.AWFExcludeEnvMinVersion, constants.AWFExcludeEnvMinVersion)
		}
	}
	return nil
}

// getEngineBaseEnvVarKeys returns the set of env var key names that the named engine
// supports as defined in the AWF specification. These keys are allowed to carry secrets
// in engine.env overrides.
func (c engineBinding) getEngineBaseEnvVarKeys(engineID string) map[string]struct {
} {
	if engineID == "" {
		return nil
	}
	engine, err := c.engineRegistry.GetEngine(c.engineRuntimeID(engineID))
	if err != nil {
		strictModeValidationLog.Printf("Could not look up engine '%s' for env-key allowlist: %v", engineID, err)
		return nil
	}
	keys := make(map[string]struct {
	})
	for _, name := range engine.GetSupportedEnvVarKeys() {
		keys[name] = struct {
		}{}
	}

	// Also include secrets declared in the AuthDefinition for inline engine definitions.
	// This allows workflows to pass auth secrets through engine.env without triggering the
	// "secret in env" strict-mode check.
	if def := c.engineCatalog.Get(engineID); def != nil && def.Provider.Auth != nil {
		for _, name := range def.Provider.Auth.RequiredSecretNames() {
			strictModeValidationLog.Printf("Adding auth-definition secret key to allowlist: %s", name)
			keys[name] = struct {
			}{}
		}
	}

	return keys
}

// validateEnvSecretsSection checks a single config map's "env" key for secrets.
// sectionName is used in log and error messages (e.g. "env" or "engine.env").
// allowedEnvVarKeys is an optional set of env var key names whose secret values are
// permitted (used for engine.env to allow overriding engine env vars).
func (c *resolver) validateEnvSecretsSection(strict bool, config map[string]any, sectionName string, allowedEnvVarKeys map[string]struct {
}) error {
	envValue, exists := config["env"]
	if !exists {
		strictModeValidationLog.Printf("No %s section found, validation passed", sectionName)
		return nil
	}

	// Check if env is a map[string]any
	envMap, ok := envValue.(map[string]any)
	if !ok {
		strictModeValidationLog.Printf("%s section is not a map, skipping validation", sectionName)
		return nil
	}

	// Convert to map[string]string for secret extraction.
	envStrings := make(map[string]string)
	for key, value := range envMap {
		if strValue, ok := value.(string); ok {
			envStrings[key] = strValue
		}
	}
	return c.validateEnvSecretsMap(envStrings, sectionName, allowedEnvVarKeys)
}

func (c *resolver) validateEnvSecretsMap(strict bool, envStrings map[string]string, sectionName string, allowedEnvVarKeys map[string]struct {
}) error {
	filtered := make(map[string]string, len(envStrings))
	for key, value := range envStrings {
		if allowedEnvVarKeys != nil && setutil.Contains(allowedEnvVarKeys, key) {
			strictModeValidationLog.Printf("Skipping allowed engine env var key in %s: %s", sectionName, key)
			continue
		}
		filtered[key] = value
	}

	secretRefs, err := credentialExpressionsFromMap(filtered)
	if err != nil {
		return fmt.Errorf("invalid expression in '%s' section: %w", sectionName, err)
	}
	if len(secretRefs) == 0 {
		strictModeValidationLog.Printf("No secrets found in %s section", sectionName)
		return nil
	}

	strictModeValidationLog.Printf("Found %d credential expression(s) in %s section: %v", len(secretRefs), sectionName, secretRefs)

	// In strict mode, this is an error
	if c.effectiveStrictMode() {
		if sectionName == "engine.env" {
			// engine.env secrets are excluded from the agent sandbox via awf --exclude-env
			// (requires AWF v0.25.3+), so they are not leaked, but strict mode still requires
			// engine-specific configuration.
			return fmt.Errorf("strict mode: secrets detected in 'engine.env' section are excluded from the agent sandbox via awf --exclude-env (requires AWF %s+) and are not accessible to the agent when that version is in use. Found: %s. Use engine-specific secret configuration instead. See: https://github.github.com/gh-aw/reference/engines/", constants.AWFExcludeEnvMinVersion, strings.Join(secretRefs, ", "))
		}
		return fmt.Errorf("strict mode: secrets detected in '%s' section will be leaked to the agent container. Found: %s. Use engine-specific secret configuration instead. See: https://github.github.com/gh-aw/reference/engines/", sectionName, strings.Join(secretRefs, ", "))
	}

	warnEnvSecrets(&c.report, sectionName, secretRefs)
	return nil
}

func warnEnvSecrets(report *diagnostics.Reporter, sectionName string, secretRefs []string) {
	var warningMsg string
	if sectionName == "engine.env" {
		// engine.env secrets are excluded from the agent sandbox via awf --exclude-env
		// (requires AWF v0.25.3+). On older AWF versions this protection is not applied and
		// the values will reach the agent container.
		warningMsg = fmt.Sprintf("secrets detected in 'engine.env' section will be excluded from the agent sandbox via awf --exclude-env (requires AWF %s+); on older AWF versions the agent process will see these values. Found: %s. Consider using engine-specific secret configuration instead.", constants.AWFExcludeEnvMinVersion, strings.Join(secretRefs, ", "))
	} else {
		warningMsg = fmt.Sprintf("secrets detected in '%s' section will be leaked to the agent container. Found: %s. Consider using engine-specific secret configuration instead.", sectionName, strings.Join(secretRefs, ", "))
	}
	report.Warning(console.FormatWarningMessage(warningMsg))
}
