package workflow

import (
	"slices"
	"strings"
)

// Same-engine overrides retain provider/runtime defaults. Task state and budgets
// are deliberately absent; the detector resolves those independently. Authored
// empty/false settings override defaults just as nonempty settings do.
func inheritDetectionEngineRuntime(config, main *EngineConfig, fields map[string]any) {
	for _, field := range []struct {
		key   string
		dst   *string
		value string
	}{
		{"version", &config.Version, main.Version},
		{"permission-mode", &config.PermissionMode, main.PermissionMode},
		{"user-agent", &config.UserAgent, main.UserAgent},
		{"command", &config.Command, main.Command},
		{"config", &config.Config, main.Config},
		{"api-target", &config.APITarget, main.APITarget},
		{"driver", &config.Driver, main.Driver},
		{"harness-script", &config.HarnessScript, main.HarnessScript},
		{"harness.max-retries", &config.HarnessMaxRetries, main.HarnessMaxRetries},
		{"harness.initial-delay-ms", &config.HarnessInitialDelayMs, main.HarnessInitialDelayMs},
		{"harness.backoff-multiplier", &config.HarnessBackoffMultiplier, main.HarnessBackoffMultiplier},
		{"harness.max-delay-ms", &config.HarnessMaxDelayMs, main.HarnessMaxDelayMs},
		{"harness.watchdog-timeout", &config.HarnessWatchdogTimeoutMs, main.HarnessWatchdogTimeoutMs},
	} {
		if !detectionEngineFieldDeclared(fields, field.key) && *field.dst == "" {
			*field.dst = field.value
		}
	}
	if !detectionEngineFieldDeclared(fields, "checksums-sha256") && config.Version == main.Version && config.ChecksumsSHA256 == "" {
		config.ChecksumsSHA256 = main.ChecksumsSHA256
	}
	inheritDetectionProviderSettings(config, main, fields)
}

func detectionEngineFieldDeclared(fields map[string]any, key string) bool {
	if parent, nested, ok := strings.Cut(key, "."); ok {
		value, exists := fields[parent]
		if !exists {
			return false
		}
		nestedFields, ok := value.(map[string]any)
		if !ok {
			return false
		}
		_, exists = nestedFields[nested]
		return exists
	}
	_, exists := fields[key]
	return exists
}

func inheritDetectionProviderSettings(config, main *EngineConfig, fields map[string]any) {
	if _, declared := fields["model-provider"]; !declared && config.LLMProvider == "" {
		if _, providerDeclared := fields["provider"]; !providerDeclared {
			config.LLMProvider = main.LLMProvider
		}
	}
	if _, declared := fields["args"]; !declared && config.Args == nil {
		config.Args = main.Args
	}
	if _, declared := fields["auth"]; !declared && config.Auth == nil {
		config.Auth = main.Auth
	}
	if _, declared := fields["driver"]; !declared && config.InlineDriver == nil {
		config.InlineDriver = main.InlineDriver
	}
	if _, declared := fields["context-window"]; !declared && config.ContextWindow == 0 {
		config.ContextWindow = main.ContextWindow
	}
	if config.Cooldown == nil {
		config.Cooldown = main.Cooldown
	}
	if !detectionEngineFieldDeclared(fields, "fallback-models") && config.FallbackModels == nil {
		config.FallbackModels = slices.Clone(main.FallbackModels)
	}
	if _, declared := fields["model-catalog"]; !declared && !config.ModelCatalogDisabled {
		config.ModelCatalogDisabled = main.ModelCatalogDisabled
	}
	if _, declared := fields["bare"]; !declared && !config.Bare {
		config.Bare = main.Bare
	}
}
