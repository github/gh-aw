package workflow

import (
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

func (c *Compiler) decodeSafeOutput(binding *safeOutputBinding, config *SafeOutputsConfig, raw map[string]any) {
	var decoder safeOutputDecoder
	binding.decode(&decoder, config, raw)
	for _, notice := range decoder.notices {
		if !notice.verboseWarning {
			c.emitDiagnostic(formatCompilerMessage(c.markdownPath, "info", notice.message))
		} else if c.verbose {
			c.emitDiagnostic(console.FormatWarningMessage(notice.message))
		}
	}
}

// extractSafeOutputsConfig extracts output configuration from frontmatter
func (c *Compiler) extractSafeOutputsConfig(frontmatter map[string]any) *SafeOutputsConfig {
	safeOutputsConfigLog.Print("Extracting safe-outputs configuration from frontmatter")

	var config *SafeOutputsConfig

	if output, exists := frontmatter["safe-outputs"]; exists {
		if outputMap, ok := output.(map[string]any); ok {
			authorizationAliasError := safeoutputs.ValidateSafeOutputAuthorizationAliases(outputMap)
			outputMap = safeoutputs.NormalizeMissingReportKeys(outputMap)
			safeOutputsConfigLog.Printf("Processing safe-outputs configuration with %d top-level keys", len(outputMap))
			config = &SafeOutputsConfig{Authored: safeoutputs.Authored(outputMap)}
			config.Authorization, config.AuthorizationParseError = safeoutputs.ParseAuthorization(outputMap["authorization"])
			if err := validateRawSafeOutputAuthorizations(outputMap); err != nil {
				config.AuthorizationParseError = err
			}
			if authorizationAliasError != nil {
				config.AuthorizationParseError = authorizationAliasError
			}
			if adapters, supplied := outputMap["claim-adapters"]; supplied {
				config.ClaimAdapters, config.ClaimAdaptersParseError = parseWorkQueueClaimAdapters(adapters)
			}

			// Handle create-issue
			if enabled, ok := outputMap["create-issue"].(bool); ok {
				config.CreateIssuesDisabled = !enabled
			}
			for _, handler := range safeOutputHandlers {
				if handler.Key != reportIncompleteHandler.Key {
					c.decodeSafeOutput(handler.typed, config, outputMap)
				}
			}
			c.extractGlobalConfigFields(outputMap, config)
			// The implicit report-incomplete policy depends on connectors and routed continuations.
			c.decodeSafeOutput(reportIncompleteHandler.typed, config, outputMap)
		}
	}

	// Apply default threat detection whenever safe-outputs are configured and threat-detection
	// is not explicitly disabled. Detection is always on unless threat-detection is false.
	if config != nil && config.ThreatDetection == nil {
		if output, exists := frontmatter["safe-outputs"]; exists {
			if outputMap, ok := output.(map[string]any); ok {
				if _, exists := outputMap["threat-detection"]; !exists {
					// Only apply default if threat-detection key doesn't exist
					safeOutputsConfigLog.Print("Applying default threat-detection configuration")
					config.ThreatDetection = &ThreatDetectionConfig{}
				}
			}
		}
	}

	if config != nil {
		safeOutputsConfigLog.Print("Successfully extracted safe-outputs configuration")
	} else {
		safeOutputsConfigLog.Print("No safe-outputs configuration found in frontmatter")
	}

	return config
}
