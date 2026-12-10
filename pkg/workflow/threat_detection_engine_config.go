package workflow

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
		{"checksums-sha256", &config.ChecksumsSHA256, main.ChecksumsSHA256},
		{"permission-mode", &config.PermissionMode, main.PermissionMode},
		{"user-agent", &config.UserAgent, main.UserAgent},
		{"command", &config.Command, main.Command},
		{"config", &config.Config, main.Config},
		{"api-target", &config.APITarget, main.APITarget},
		{"driver", &config.Driver, main.Driver},
		{"harness-script", &config.HarnessScript, main.HarnessScript},
		{"harness", &config.HarnessMaxRetries, main.HarnessMaxRetries},
		{"harness", &config.HarnessInitialDelayMs, main.HarnessInitialDelayMs},
		{"harness", &config.HarnessBackoffMultiplier, main.HarnessBackoffMultiplier},
		{"harness", &config.HarnessMaxDelayMs, main.HarnessMaxDelayMs},
		{"harness", &config.HarnessWatchdogTimeoutMs, main.HarnessWatchdogTimeoutMs},
	} {
		if _, declared := fields[field.key]; !declared && *field.dst == "" {
			*field.dst = field.value
		}
	}
	inheritDetectionProviderSettings(config, main, fields)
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
	if _, declared := fields["model-catalog"]; !declared && !config.ModelCatalogDisabled {
		config.ModelCatalogDisabled = main.ModelCatalogDisabled
	}
	if _, declared := fields["bare"]; !declared && !config.Bare {
		config.Bare = main.Bare
	}
}
