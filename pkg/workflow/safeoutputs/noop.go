package safeoutputs

import (
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var noopLog = logger.New("workflow:noop")

// parseNoOpConfig handles noop configuration
func (c *safeOutputDecoder) parseNoOpConfig(outputMap map[string]any) *model.NoOpConfig {
	if configData, exists := outputMap["noop"]; exists {
		noopLog.Print("Parsing noop configuration from safe-outputs")

		// Handle the case where configData is false (explicitly disabled)
		if configBool, ok := configData.(bool); ok && !configBool {
			noopLog.Print("Noop explicitly disabled")
			return nil
		}

		noopConfig := &model.NoOpConfig{}

		// Handle the case where configData is nil (noop: with no value)
		if configData == nil {
			// Set default max for noop messages
			noopConfig.Max = DefaultIntStr(2)
			// Set default report-as-issue to true
			trueVal := "true"
			noopConfig.ReportAsIssue = &trueVal
			noopLog.Print("Noop enabled with default max=2, report-as-issue=true")
			return noopConfig
		}

		if configMap, ok := configData.(map[string]any); ok {
			// Pre-process report-as-issue as a templatable bool
			if err := PreprocessBoolFieldAsString(configMap, "report-as-issue", noopLog); err != nil {
				noopLog.Printf("Invalid report-as-issue value: %v", err)
				return nil
			}

			// Parse common base fields with default max of 2
			ParseBase(configMap, &noopConfig.BaseSafeOutputConfig, 2)

			// Parse report-as-issue field with default of true
			if reportAsIssue, ok := configMap["report-as-issue"].(string); ok {
				noopConfig.ReportAsIssue = &reportAsIssue
				noopLog.Printf("report-as-issue explicitly set to: %s", reportAsIssue)
			} else {
				// Default to true
				trueVal := "true"
				noopConfig.ReportAsIssue = &trueVal
				noopLog.Print("report-as-issue not specified, defaulting to true")
			}

			if noopConfig.Max != nil {
				noopLog.Printf("Parsed noop configuration: max=%s, report-as-issue=%s", *noopConfig.Max, *noopConfig.ReportAsIssue)
			}
		}

		return noopConfig
	}

	noopLog.Print("No noop configuration found")
	return nil
}
