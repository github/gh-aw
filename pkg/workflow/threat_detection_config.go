// Package workflow - data model and config parsing for threat detection.
package workflow

import (
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type ThreatDetectionConfig = model.ThreatDetectionConfig

// parseThreatDetectionConfig handles threat-detection configuration
func (c *Compiler) parseThreatDetectionConfig(outputMap map[string]any) *ThreatDetectionConfig {
	if configData, exists := outputMap["threat-detection"]; exists {
		threatLog.Print("Found threat-detection configuration")
		// Handle boolean values
		if boolVal, ok := configData.(bool); ok {
			if !boolVal {
				threatLog.Print("Threat detection explicitly disabled")
				// When explicitly disabled, return nil
				return nil
			}
			threatLog.Print("Threat detection enabled with default settings")
			// When enabled as boolean, return empty config
			return &ThreatDetectionConfig{}
		}

		// Handle expression string values (e.g. "${{ inputs.enable-threat-detection }}")
		if strVal, ok := configData.(string); ok {
			if conditions.IsExpression(strVal) {
				threatLog.Printf("Threat detection controlled by runtime expression: %s", strVal)
				// Detection is conditionally enabled at runtime; always compile the detection job.
				return &ThreatDetectionConfig{EnabledExpr: &strVal}
			}
			// Non-expression strings are rejected by the JSON schema validator; log and fall through.
			threatLog.Printf("Ignoring invalid non-expression string for threat-detection: %s", strVal)
		}

		// Handle object configuration
		if configMap, ok := configData.(map[string]any); ok {
			// Check for enabled field – supports both literal bool and expression string.
			if enabled, exists := configMap["enabled"]; exists {
				switch v := enabled.(type) {
				case bool:
					if !v {
						threatLog.Print("Threat detection disabled via enabled field")
						// When explicitly disabled, return nil
						return nil
					}
				case string:
					if conditions.IsExpression(v) {
						threatLog.Printf("Threat detection enabled field is a runtime expression: %s", v)
						// Parse remaining fields but record the expression for runtime evaluation.
						config := c.parseThreatDetectionObjectConfig(configMap)
						config.EnabledExpr = &v
						return config
					}
					// Non-expression strings are invalid; fall through to parse remaining fields.
					threatLog.Printf("Ignoring invalid non-expression string for enabled: %s", v)
				}
			}

			return c.parseThreatDetectionObjectConfig(configMap)
		}
	}

	// Default behavior: enabled if any safe-outputs are configured
	threatLog.Print("Using default threat detection configuration")
	return &ThreatDetectionConfig{}
}

// parseThreatDetectionObjectConfig parses the object form of threat-detection config,
// assuming enabled has already been checked and is truthy. It extracts prompt, steps,
// post-steps, runs-on, continue-on-error, and engine fields.
func (c *Compiler) parseThreatDetectionObjectConfig(configMap map[string]any) *ThreatDetectionConfig {
	threatConfig := &ThreatDetectionConfig{}

	parseThreatDetectionScalarFields(configMap, threatConfig)
	c.parseThreatDetectionEngineField(configMap, threatConfig)

	threatLog.Printf("Threat detection configured with custom prompt: %v, custom pre-steps: %v, custom post-steps: %v", threatConfig.Prompt != "", len(threatConfig.Steps) > 0, len(threatConfig.PostSteps) > 0)
	return threatConfig
}

// parseThreatDetectionScalarFields parses the non-engine fields of the threat-detection
// object configuration (prompt, model, steps, post-steps, budgets, runner, and reporting flags)
// into threatConfig.
func parseThreatDetectionScalarFields(configMap map[string]any, threatConfig *ThreatDetectionConfig) {
	threatConfig.NpmLockfilePackages = extractStringSlice(configMap["npm-lockfile-packages"])
	// Parse prompt field
	if prompt, exists := configMap["prompt"]; exists {
		if promptStr, ok := prompt.(string); ok {
			threatConfig.Prompt = promptStr
		}
	}

	parseThreatDetectionModel(configMap, threatConfig)

	// Parse steps field (pre-execution steps, run before engine execution)
	if steps, exists := configMap["steps"]; exists {
		if stepsArray, ok := steps.([]any); ok {
			threatConfig.Steps = stepsArray
		}
	}

	// Parse post-steps field (run after engine execution)
	if postSteps, exists := configMap["post-steps"]; exists {
		if postStepsArray, ok := postSteps.([]any); ok {
			threatConfig.PostSteps = postStepsArray
		}
	}

	// Parse max-ai-credits field
	if maxAICredits, exists := configMap["max-ai-credits"]; exists {
		if limit, err := budgets.DecodeCreditLimit(maxAICredits); err == nil {
			threatConfig.MaxAICredits = limit.Numeric
		}
	}

	// Parse engine-timeout field
	if rawEngineTimeout, exists := configMap["engine-timeout"]; exists {
		if parsedEngineTimeout := parseThreatDetectionEngineTimeout(rawEngineTimeout); parsedEngineTimeout != nil {
			threatConfig.EngineTimeout = parsedEngineTimeout
		}
	}

	// Parse max-turns field
	if rawMaxTurns, exists := configMap["max-turns"]; exists {
		if parsedMaxTurns := parseThreatDetectionNonNegativeInt(rawMaxTurns); parsedMaxTurns != nil {
			threatConfig.MaxTurns = parsedMaxTurns
		}
	}

	// Parse retries field
	if rawRetries, exists := configMap["retries"]; exists {
		if parsedRetries := parseThreatDetectionNonNegativeInt(rawRetries); parsedRetries != nil {
			threatConfig.Retries = parsedRetries
		}
	}

	// Parse runs-on field
	if runOn, exists := configMap["runs-on"]; exists {
		threatConfig.RunsOn = renderRunsOnSnippet(runOn)
	}

	parseThreatDetectionNetworkFields(configMap, threatConfig)
	parseThreatDetectionReportingFields(configMap, threatConfig)
}

func parseThreatDetectionNetworkFields(configMap map[string]any, threatConfig *ThreatDetectionConfig) {
	if caCert, ok := configMap["ca-cert"].(string); ok {
		threatConfig.CACert = strings.TrimSpace(caCert)
	} else if caCert, ok := configMap["ca-cert"].(bool); ok {
		threatConfig.DisableCACert = !caCert
	}
}

func parseThreatDetectionModel(configMap map[string]any, threatConfig *ThreatDetectionConfig) {
	// Parse model override
	if model, exists := configMap["model"]; exists {
		if modelStr, ok := model.(string); ok {
			threatConfig.Model = modelStr
		}
	}
}

// parseThreatDetectionReportingFields parses the fields that control how detection
// results are enforced and reported (continue-on-error and report-as-issue) into
// threatConfig.
func parseThreatDetectionReportingFields(configMap map[string]any, threatConfig *ThreatDetectionConfig) {
	// Parse continue-on-error field (default: true).
	// Accepts a literal bool or a GitHub Actions expression string.
	if coe, exists := configMap["continue-on-error"]; exists {
		switch v := coe.(type) {
		case bool:
			threatConfig.ContinueOnError = &v
			threatLog.Printf("Threat detection continue-on-error set to: %v", v)
		case string:
			if conditions.IsExpression(v) {
				threatLog.Printf("Threat detection continue-on-error is a runtime expression: %s", v)
				threatConfig.ContinueOnErrorExpr = &v
			}
		}
	}

	// Parse report-as-issue field (default: true).
	if reportAsIssue, exists := configMap["report-as-issue"]; exists {
		if boolVal, ok := reportAsIssue.(bool); ok {
			threatConfig.ReportAsIssue = &boolVal
			threatLog.Printf("Threat detection report-as-issue set to: %v", boolVal)
		}
	}
}

// parseThreatDetectionEngineField parses the engine field (supports string, object, and
// boolean false formats) into threatConfig.
func (c *Compiler) parseThreatDetectionEngineField(configMap map[string]any, threatConfig *ThreatDetectionConfig) {
	engine, exists := configMap["engine"]
	if !exists {
		engine, exists = configMap["engine-config"]
	}
	if !exists {
		return
	}
	// Handle boolean false to disable AI engine
	if engineBool, ok := engine.(bool); ok {
		if !engineBool {
			threatLog.Print("Threat detection AI engine disabled")
			// engine: false means no AI engine steps
			threatConfig.EngineConfig = nil
			threatConfig.EngineDisabled = true
		}
	} else if engineStr, ok := engine.(string); ok {
		threatLog.Printf("Threat detection engine set to: %s", engineStr)
		// Handle string format
		threatConfig.EngineConfig = &EngineConfig{ID: engineStr}
	} else if engineObj, ok := engine.(map[string]any); ok {
		threatConfig.EngineFields = engineObj
		if piConfig, ok := engineObj["pi"].(map[string]any); ok {
			threatConfig.EngineFields = piConfig
		}
		threatLog.Print("Parsing threat detection engine configuration")
		// Handle object format - use extractEngineConfig logic
		_, engineConfig, model := c.ExtractEngineConfig(map[string]any{"engine": engineObj})
		threatConfig.EngineConfig = engineConfig
		if model != "" {
			threatConfig.Model = model
		}
	}
}

// extractRawExpression strips the "${{" prefix and "}}" suffix from a GitHub Actions
// expression string (e.g. "${{ inputs.flag }}" → "inputs.flag"). The result can be
// embedded directly into a YAML if: condition expression tree.
// Callers must ensure the input is a valid expression (verified by isExpression()) before
// calling this function; non-expression strings are returned with no modification.
func extractRawExpression(expr string) string {
	return conditions.StripExpressionWrapper(expr)
}

func parseThreatDetectionEngineTimeout(raw any) *string {
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		return &trimmed
	case int:
		if v != 0 {
			threatLog.Printf("Ignoring invalid numeric threat-detection.engine-timeout value %d; use a Go duration string such as '10m' or 0", v)
			return nil
		}
		zero := "0"
		return &zero
	case int64:
		if v != 0 {
			threatLog.Printf("Ignoring invalid numeric threat-detection.engine-timeout value %d; use a Go duration string such as '10m' or 0", v)
			return nil
		}
		zero := "0"
		return &zero
	case uint64:
		if v != 0 {
			threatLog.Printf("Ignoring invalid numeric threat-detection.engine-timeout value %d; use a Go duration string such as '10m' or 0", v)
			return nil
		}
		zero := "0"
		return &zero
	case float64:
		if v != 0 {
			threatLog.Printf("Ignoring invalid numeric threat-detection.engine-timeout value %v; use a Go duration string such as '10m' or 0", v)
			return nil
		}
		zero := "0"
		return &zero
	default:
		return nil
	}
}

func parseThreatDetectionNonNegativeInt(raw any) *int {
	switch v := raw.(type) {
	case int:
		if v < 0 {
			return nil
		}
		value := v
		return &value
	case int64:
		if v < 0 {
			return nil
		}
		value := int(v)
		return &value
	case uint64:
		// Guard conversion on 32-bit platforms where int max is smaller than uint64.
		if v > uint64(^uint(0)>>1) {
			return nil
		}
		value := int(v)
		return &value
	case float64:
		if v < 0 || v != float64(int(v)) {
			return nil
		}
		value := int(v)
		return &value
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		parsed, err := strconv.Atoi(trimmed)
		if err != nil || parsed < 0 {
			return nil
		}
		value := parsed
		return &value
	default:
		return nil
	}
}
