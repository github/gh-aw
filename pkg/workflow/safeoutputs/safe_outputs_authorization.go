package safeoutputs

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var safeOutputAuthorizationLog = logger.New("workflow:safe_outputs_authorization")

func ValidateSafeOutputAuthorizationAliases(raw map[string]any) error {
	for _, handler := range safeOutputHandlers {
		var requirement *model.SafeOutputAuthorization
		keys := append([]string{handler.Key}, handler.Aliases...)
		configured := 0
		for _, key := range keys {
			if _, exists := raw[key]; exists {
				configured++
			}
			config, ok := raw[key].(map[string]any)
			if !ok {
				continue
			}
			auth, err := ParseAuthorization(config["authorization"])
			if err != nil {
				return err
			}
			if !CompatibleAuthorities(requirement, auth) {
				return fmt.Errorf("conflicting authorization authorities for safe-output aliases of %q", handler.Key)
			}
			if auth != nil {
				requirement = auth
			}
		}
		if configured > 1 && (requirement != nil || raw["authorization"] != nil) {
			return fmt.Errorf("safe-output %q authorization is configured through multiple aliases; use one canonical configuration", handler.Key)
		}
	}
	return nil
}

func nativeSafeOutputAuthorization(config *model.SafeOutputsConfig, handler safeOutputHandlerDescriptor) *model.SafeOutputAuthorization {
	if auth := handler.typed.authorization(config); auth != nil {
		return *auth
	}
	return nil
}

func setNativeSafeOutputAuthorization(config *model.SafeOutputsConfig, handler safeOutputHandlerDescriptor, value *model.SafeOutputAuthorization) {
	if auth := handler.typed.authorization(config); auth != nil {
		*auth = value
	}
}

func MergeSafeOutputAuthorizations(result, imported *model.SafeOutputsConfig) error {
	safeOutputAuthorizationLog.Printf("Merging imported authorization: global=%t scripts=%d actions=%d jobs=%d", imported.Authorization != nil, len(imported.Scripts), len(imported.Actions), len(imported.Jobs))
	if imported.AuthorizationParseError != nil {
		safeOutputAuthorizationLog.Print("Imported authorization rejected: invalid_configuration")
		return imported.AuthorizationParseError
	}
	if !CompatibleAuthorities(result.Authorization, imported.Authorization) {
		safeOutputAuthorizationLog.Print("Imported authorization rejected: conflicting_authorities")
		return errors.New("conflicting safe-outputs authorization authorities across imports")
	}
	if result.Authorization == nil {
		result.Authorization = imported.Authorization
	}
	for _, handler := range safeOutputHandlers {
		a, b := nativeSafeOutputAuthorization(result, handler), nativeSafeOutputAuthorization(imported, handler)
		if !CompatibleAuthorities(a, b) {
			return fmt.Errorf("conflicting authorization authorities for safe-output %q across imports", handler.Key)
		}
		if a == nil && b != nil {
			setNativeSafeOutputAuthorization(result, handler, b)
		}
	}
	if imported.DispatchRepository != nil {
		for name, tool := range imported.DispatchRepository.Tools {
			if err := mergeImportedCustomAuthorization(result, name, tool.Authorization); err != nil {
				return err
			}
		}
	}
	for name, script := range imported.Scripts {
		if err := mergeImportedCustomAuthorization(result, name, script.Authorization); err != nil {
			return err
		}
	}
	for name, action := range imported.Actions {
		if err := mergeImportedCustomAuthorization(result, name, action.Authorization); err != nil {
			return err
		}
	}
	for name, job := range imported.Jobs {
		if err := mergeImportedCustomAuthorization(result, name, job.Authorization); err != nil {
			return err
		}
	}
	for name, authority := range imported.ImportedCustomAuthorizations {
		if err := mergeImportedCustomAuthorization(result, name, authority); err != nil {
			return err
		}
	}
	return nil
}

// Imported requirements must survive implementation overrides without enabling
// author code that the ordinary import merge does not select. The normalized tool
// identity remains protected even when the selected executor kind changes.
func mergeImportedCustomAuthorization(result *model.SafeOutputsConfig, name string, authority *model.SafeOutputAuthorization) error {
	if authority == nil {
		return nil
	}
	if authority.ParseError != nil {
		return authority.ParseError
	}
	if result.ImportedCustomAuthorizations == nil {
		result.ImportedCustomAuthorizations = make(map[string]*model.SafeOutputAuthorization)
	}
	key := stringutil.NormalizeSafeOutputIdentifier(name)
	if !CompatibleAuthorities(result.ImportedCustomAuthorizations[key], authority) {
		return fmt.Errorf("conflicting authorization authorities for custom safe-output %q across imports", name)
	}
	result.ImportedCustomAuthorizations[key] = authority
	return nil
}

func importedCustomAuthorization(config *model.SafeOutputsConfig, name string, local *model.SafeOutputAuthorization) (*model.SafeOutputAuthorization, error) {
	imported := config.ImportedCustomAuthorizations[stringutil.NormalizeSafeOutputIdentifier(name)]
	if !CompatibleAuthorities(imported, local) {
		return nil, fmt.Errorf("conflicting authorization authorities for custom safe-output %q across imports", name)
	}
	if local != nil {
		return local, nil
	}
	return imported, nil
}

func ResolveSafeOutputAuthorizations(config *model.SafeOutputsConfig) error {
	return ResolveSafeOutputAuthorizationsForMode(config, false)
}

func ResolveSafeOutputAuthorizationsForMode(config *model.SafeOutputsConfig, dryRun bool) error {
	if config == nil {
		return nil
	}
	if config.AuthorizationParseError != nil {
		return config.AuthorizationParseError
	}
	config.AuthorizationRequirements = make(map[string]*model.SafeOutputAuthorization)
	seen, err := resolveNativeSafeOutputAuthorizations(config)
	if err != nil {
		return err
	}
	if err := resolveCustomSafeOutputAuthorizations(config, seen); err != nil {
		return err
	}
	if SafeOutputAuthorizationEnabled(config) && len(config.Steps) != 0 {
		return errors.New("safe-outputs.steps pre-output hooks are not supported with authorization; move reviewed steps into an authorized safe-output job")
	}
	if !dryRun && ExplicitlyDisablesAuthorizationOIDC(config) {
		return errors.New("safe-output authorization requires id-token: write; remove safe-outputs.id-token: none")
	}
	if err := buildSafeOutputAuthorizationCoverage(config); err != nil {
		return err
	}
	safeOutputAuthorizationLog.Printf("Resolved authorization: global=%t outputs=%d coverage=%d", config.Authorization != nil, len(config.AuthorizationRequirements), len(config.AuthorizationCoverage))
	return nil
}

// These settings share the safe-outputs namespace but are not handlers.
var safeOutputMetadataKeys = []string{
	"authorization", "steer", "threat-detection", "jobs", "scripts",
	"claim-adapters", "github-app", "token-broker", "urls", "data",
	"allowed-domains", "allowed-github-references", "staged", "require-agent-success", "env",
	"github-token", "max-patch-size", "max-patch-files", "runs-on", "messages",
	"mentions", "footer", "body-footer", "group-reports", "report-issues",
	"report-failure-as-issue", "report-failed-jobs", "failure-issue-repo", "failure-issue-omit-incomplete-reason", "max-bot-mentions", "steps",
	"id-token", "concurrency-group", "needs", "environment", "actions",
	"timeout-minutes",
}

func resolveNativeSafeOutputAuthorizations(config *model.SafeOutputsConfig) (map[string]string, error) {
	seen := map[string]string{"": "threat-detection"}
	for _, key := range safeOutputMetadataKeys {
		seen[stringutil.NormalizeSafeOutputIdentifier(key)] = key
	}
	for _, name := range []string{CommentMemoryHandlerKey, LedgerMutationHandlerKey, "ledger_append", LedgerRequestCompactionHandlerKey, "_token_broker", "raw_steps", "max_bot_mentions"} {
		seen[name] = name
	}
	for _, handler := range safeOutputHandlers {
		for _, name := range append([]string{handler.Key, handler.ToolName}, handler.Aliases...) {
			seen[stringutil.NormalizeSafeOutputIdentifier(name)] = handler.Key
		}
		if !handler.typed.enabled(config) {
			continue
		}
		requirement, err := EffectiveAuthorization(config.Authorization, nativeSafeOutputAuthorization(config, handler), safeOutputHandlerBuiltin(config, handler))
		if err != nil {
			return nil, fmt.Errorf("safe-output %q: %w", handler.Key, err)
		}
		config.AuthorizationRequirements[handler.ToolName] = requirement
	}
	return seen, nil
}

func resolveCustomSafeOutputAuthorizations(config *model.SafeOutputsConfig, seen map[string]string) error {
	add := func(name string, local *model.SafeOutputAuthorization) error {
		normalized := stringutil.NormalizeSafeOutputIdentifier(name)
		if previous, exists := seen[normalized]; exists {
			return fmt.Errorf("custom safe-output %q collides with reserved or normalized name %q", name, previous)
		}
		seen[normalized] = name
		local, err := importedCustomAuthorization(config, name, local)
		if err != nil {
			return err
		}
		requirement, err := EffectiveAuthorization(config.Authorization, local, false)
		if err != nil {
			return fmt.Errorf("safe-output %q: %w", name, err)
		}
		config.AuthorizationRequirements[normalized] = requirement
		return nil
	}
	for name, script := range config.Scripts {
		if err := add(name, script.Authorization); err != nil {
			return err
		}
	}
	for name, action := range config.Actions {
		if err := add(name, action.Authorization); err != nil {
			return err
		}
	}
	for name, job := range config.Jobs {
		if err := add(name, job.Authorization); err != nil {
			return err
		}
	}
	if config.DispatchRepository != nil {
		parent := config.AuthorizationRequirements["dispatch_repository"]
		for name, tool := range config.DispatchRepository.Tools {
			normalized := stringutil.NormalizeSafeOutputIdentifier(name)
			if previous, exists := seen[normalized]; exists {
				return fmt.Errorf("repository dispatch tool %q collides with reserved or normalized name %q", name, previous)
			}
			seen[normalized] = name
			local, err := importedCustomAuthorization(config, name, tool.Authorization)
			if err != nil {
				return err
			}
			requirement, err := EffectiveAuthorization(parent, local, false)
			if err != nil {
				return fmt.Errorf("repository dispatch tool %q: %w", name, err)
			}
			config.AuthorizationRequirements[normalized] = requirement
		}
	}
	return nil
}

const (
	AuthorizationExecutorManager    = "manager"
	AuthorizationExecutorStandalone = "standalone"
	AuthorizationExecutorWorkflow   = "workflow"
	AuthorizationExecutorScript     = "script"
	AuthorizationExecutorAction     = "action"
	AuthorizationExecutorJob        = "job"
	AuthorizationExecutorQueue      = "queue"
)

func buildSafeOutputAuthorizationCoverage(config *model.SafeOutputsConfig) error {
	config.AuthorizationCoverage = make(map[string]string)
	add := func(name, executor string, builtin bool, staged *model.TemplatableBool) {
		config.AuthorizationCoverage[name] = AuthorizationCoverage(
			config.AuthorizationRequirements[name] != nil, IsHandlerStaged(TemplatableBoolIsTrue(config.Staged), staged),
			config.Authorization != nil && builtin, executor)
	}
	for _, handler := range safeOutputHandlers {
		if staged, enabled := handlerStaging(config, handler.StructField); enabled {
			add(handler.ToolName, SafeOutputAuthorizationExecutor(handler.ToolName), safeOutputHandlerBuiltin(config, handler), staged)
		}
	}
	for name, script := range config.Scripts {
		add(stringutil.NormalizeSafeOutputIdentifier(name), AuthorizationExecutorScript, false, SafeScriptAuthorizationStaged(script))
	}
	for name, action := range config.Actions {
		add(stringutil.NormalizeSafeOutputIdentifier(name), AuthorizationExecutorAction, false, action.Staged)
	}
	for name, job := range config.Jobs {
		add(stringutil.NormalizeSafeOutputIdentifier(name), AuthorizationExecutorJob, false, job.Staged)
	}
	if config.DispatchRepository != nil {
		for name, tool := range config.DispatchRepository.Tools {
			add(stringutil.NormalizeSafeOutputIdentifier(name), AuthorizationExecutorManager, false, tool.Staged)
		}
	}
	for name, requirement := range config.AuthorizationRequirements {
		if requirement != nil && config.AuthorizationCoverage[name] == "" {
			return fmt.Errorf("safe-output %q has authorization but no authorization-capable executor", name)
		}
	}
	return nil
}

func SafeOutputAuthorizationEnabled(config *model.SafeOutputsConfig) bool {
	if config == nil {
		return false
	}
	if config.Authorization != nil {
		return true
	}
	for _, requirement := range config.AuthorizationRequirements {
		if requirement != nil {
			return true
		}
	}
	return false
}

func SafeScriptAuthorizationStaged(script *model.SafeScriptConfig) *model.TemplatableBool {
	if script.Staged != nil {
		return script.Staged
	}
	if script.ConnectorOptions != nil {
		return script.ConnectorOptions.Staged
	}
	return nil
}

func SafeOutputsAuthorizationNeedsOIDC(config *model.SafeOutputsConfig) bool {
	return safeOutputsAuthorizationNeedsOIDCForExecutor(config, true)
}

func SafeOutputsAnyAuthorizationNeedsOIDC(config *model.SafeOutputsConfig) bool {
	return safeOutputsAuthorizationNeedsOIDCForExecutor(config, false)
}

func ExplicitlyDisablesAuthorizationOIDC(config *model.SafeOutputsConfig) bool {
	return config != nil && config.IDToken != nil && *config.IDToken == "none" && SafeOutputsAnyAuthorizationNeedsOIDC(config)
}

func safeOutputsAuthorizationNeedsOIDCForExecutor(config *model.SafeOutputsConfig, consolidated bool) bool {
	if config == nil || TemplatableBoolIsTrue(config.Staged) {
		return false
	}
	for _, handler := range safeOutputHandlers {
		if handler.ToolName == "dispatch_repository" {
			continue
		}
		if consolidated && (handler.ToolName == "upload_asset" || handler.ToolName == "upload_code_coverage") {
			continue
		}
		if config.AuthorizationRequirements[handler.ToolName] != nil && IsSafeOutputHandlerEnabledAndUnstaged(config, handler.StructField) {
			return true
		}
	}
	for name, script := range config.Scripts {
		if config.AuthorizationRequirements[stringutil.NormalizeSafeOutputIdentifier(name)] != nil && !TemplatableBoolIsTrue(SafeScriptAuthorizationStaged(script)) {
			return true
		}
	}
	for name, action := range config.Actions {
		if config.AuthorizationRequirements[stringutil.NormalizeSafeOutputIdentifier(name)] != nil && !TemplatableBoolIsTrue(action.Staged) {
			return true
		}
	}
	if !consolidated {
		for name, job := range config.Jobs {
			if config.AuthorizationRequirements[stringutil.NormalizeSafeOutputIdentifier(name)] != nil && !TemplatableBoolIsTrue(job.Staged) {
				return true
			}
		}
	}
	if config.DispatchRepository != nil {
		for name, tool := range config.DispatchRepository.Tools {
			if config.AuthorizationRequirements[stringutil.NormalizeSafeOutputIdentifier(name)] != nil && !TemplatableBoolIsTrue(tool.Staged) {
				return true
			}
		}
	}
	for _, name := range []string{CommentMemoryHandlerKey, LedgerMutationHandlerKey, "ledger_append", LedgerRequestCompactionHandlerKey} {
		if config.AuthorizationRequirements[name] != nil && config.AuthorizationCoverage[name] != "staged" {
			return true
		}
	}
	return false
}

func SafeOutputAuthorizationExecutor(name string) string {
	switch name {
	case "upload_asset", "upload_artifact", "upload_code_coverage":
		return AuthorizationExecutorStandalone
	case "call_workflow":
		return AuthorizationExecutorWorkflow
	case RequestContinuationAdmitAuthorization:
		return AuthorizationExecutorQueue
	default:
		return AuthorizationExecutorManager
	}
}

func AddSafeOutputAuthorizationRuntimeConfig(target map[string]any, config *model.SafeOutputsConfig) {
	if config == nil {
		return
	}
	if config.Authorization != nil {
		target["authorization"] = config.Authorization
	}
	for _, handler := range safeOutputHandlers {
		if entry, ok := target[handler.ToolName].(map[string]any); ok && SafeOutputAuthorizationEnabled(config) {
			entry["builtin"] = safeOutputHandlerBuiltin(config, handler)
			entry["authorization_executor"] = SafeOutputAuthorizationExecutor(handler.ToolName)
			if requirement := config.AuthorizationRequirements[handler.ToolName]; requirement != nil {
				entry["authorization"] = requirement
			}
		}
	}
	for name, script := range config.Scripts {
		addCustomAuthorizationRuntimeConfig(target, config, name, "script", SafeScriptAuthorizationStaged(script))
	}
	for name, action := range config.Actions {
		addCustomAuthorizationRuntimeConfig(target, config, name, "action", action.Staged)
	}
	for name, job := range config.Jobs {
		addCustomAuthorizationRuntimeConfig(target, config, name, "job", job.Staged)
	}
	if dispatch, ok := target["dispatch_repository"].(map[string]any); ok && config.DispatchRepository != nil && SafeOutputAuthorizationEnabled(config) {
		if tools, ok := dispatch["tools"].(map[string]any); ok {
			for name := range config.DispatchRepository.Tools {
				if entry, ok := tools[name].(map[string]any); ok {
					entry["builtin"] = false
					entry["authorization_executor"] = "manager"
					if requirement := config.AuthorizationRequirements[stringutil.NormalizeSafeOutputIdentifier(name)]; requirement != nil {
						entry["authorization"] = requirement
					}
				}
			}
		}
	}
	addWorkflowLaunchAuthorizationConfig(target, config)
	for _, name := range []string{CommentMemoryHandlerKey, LedgerMutationHandlerKey, "ledger_append", LedgerRequestCompactionHandlerKey} {
		if entry, ok := target[name].(map[string]any); ok && config.Authorization != nil {
			requirement := *config.Authorization
			requirement.Source = "global"
			entry["authorization"] = &requirement
			entry["builtin"] = false
			entry["authorization_executor"] = "manager"
		}
	}
}

func addWorkflowLaunchAuthorizationConfig(target map[string]any, config *model.SafeOutputsConfig) {
	if entry, ok := target["call_workflow"].(map[string]any); ok && config.CallWorkflow != nil && config.AuthorizationRequirements["call_workflow"] != nil {
		implementations := make(map[string]any)
		for _, name := range config.CallWorkflow.Workflows {
			path := config.CallWorkflow.WorkflowFiles[name]
			if path == "" {
				path = "./.github/workflows/" + name + ".lock.yml"
			}
			implementations[name] = map[string]any{
				"path":          path,
				"revision":      "${{ github.workflow_sha }}",
				"repository_id": "${{ github.repository_id }}",
			}
		}
		entry["workflow-implementations"] = implementations
	}
}

func addCustomAuthorizationRuntimeConfig(target map[string]any, config *model.SafeOutputsConfig, name, executor string, staged *model.TemplatableBool) {
	if !SafeOutputAuthorizationEnabled(config) && staged == nil {
		return
	}
	normalized := stringutil.NormalizeSafeOutputIdentifier(name)
	entry, ok := target[name].(map[string]any)
	if !ok {
		entry, ok = target[normalized].(map[string]any)
		if !ok {
			entry = make(map[string]any)
			target[normalized] = entry
		}
	}
	entry["builtin"] = false
	entry["authorization_executor"] = executor
	if requirement := config.AuthorizationRequirements[normalized]; requirement != nil {
		entry["authorization"] = requirement
	}
	if staged != nil {
		entry["staged"] = AuthorizationStagedValue(staged)
	}
}

func AuthorizationStagedValue(staged *model.TemplatableBool) any {
	if staged == nil {
		return false
	}
	if conditions.IsExpression(string(*staged)) {
		return "${{ format('{0}', " + conditions.StripExpressionWrapper(string(*staged)) + ") == 'true' }}"
	}
	return TemplatableBoolIsTrue(staged)
}
