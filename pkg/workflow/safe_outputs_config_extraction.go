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

// ========================================
// Safe Output Configuration Extraction
// ========================================
//
// ## Schema Generation Architecture
//
// MCP tool schemas for Safe Outputs are managed through a hybrid approach:
//
// ### Static Schemas (30+ built-in safe output types)
// Defined in: actions/setup/js/safe_outputs_tools.json
// - Embedded at compile time as setup.SafeOutputsTools
// - Contains complete MCP tool definitions with inputSchema for all built-in types
// - Examples: create_issue, create_pull_request, add_comment, update_project, etc.
// - Accessed via GetSafeOutputsToolsJSON() function
//
// ### Dynamic Schema Generation (custom safe-jobs)
// Implemented in: pkg/workflow/safe_outputs_config_generation.go
// - generateCustomJobToolDefinition() builds MCP tool schemas from SafeJobConfig
// - Converts job input definitions to JSON Schema format
// - Supports type mapping (string, boolean, number, choice/enum)
// - Enforces required fields and additionalProperties: false
// - Custom job tools are merged with static tools at runtime
//
// ### Schema Filtering
// Implemented in: pkg/workflow/safe_outputs_config_generation.go
// - generateFilteredToolsJSON() filters tools based on enabled safe-outputs
// - Only includes tools that are configured in the workflow frontmatter
// - Reduces MCP gateway overhead by exposing only necessary tools
//
// ### Validation
// Implemented in: pkg/workflow/safe_outputs_tools_schema_test.go
// - TestSafeOutputsToolsJSONCompliesWithMCPSchema validates against MCP spec
// - TestEachToolHasRequiredMCPFields checks name, description, inputSchema
// - TestNoTopLevelOneOfAllOfAnyOf prevents unsupported schema constructs
//
// This architecture ensures schema consistency by:
// 1. Using embedded JSON for static schemas (single source of truth)
// 2. Programmatic generation for dynamic schemas (type-safe)
// 3. Automated validation in CI (regression prevention)
//

// extractSafeOutputsConfig extracts output configuration from frontmatter
func (c *Compiler) extractSafeOutputsConfig(frontmatter map[string]any) *SafeOutputsConfig {
	safeOutputsConfigLog.Print("Extracting safe-outputs configuration from frontmatter")

	var config *SafeOutputsConfig

	if output, exists := frontmatter["safe-outputs"]; exists {
		if outputMap, ok := output.(map[string]any); ok {
			authorizationAliasError := validateSafeOutputAuthorizationAliases(outputMap)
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
