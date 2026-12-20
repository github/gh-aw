package safeoutputs

import (
	"strconv"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
)

var missingDataLog = logger.New("workflow:missing_data")

var missingToolLog = logger.New("workflow:missing_tool")

var reportIncompleteLog = logger.New("workflow:report_incomplete")

func (c *safeOutputDecoder) parseMissingDataConfig(outputMap map[string]any) *model.MissingDataConfig {
	return c.parseIssueReportingConfig(NormalizeMissingReportKeys(outputMap), "report-missing-data", "[missing data]", false, true, missingDataLog)
}

func (c *safeOutputDecoder) parseMissingToolConfig(outputMap map[string]any) *model.MissingToolConfig {
	return c.parseIssueReportingConfig(NormalizeMissingReportKeys(outputMap), "report-missing-tool", "[missing tool]", false, true, missingToolLog)
}

// parseReportIncompleteConfig handles report_incomplete configuration.
func (c *safeOutputDecoder) parseReportIncompleteConfig(outputMap map[string]any) *model.ReportIncompleteConfig {
	return c.parseIssueReportingConfig(outputMap, "report-incomplete", "[incomplete]", true, false, reportIncompleteLog)
}

func (c *safeOutputDecoder) parseIssueReportingConfig(outputMap map[string]any, yamlKey, defaultTitle string, defaultCreateIssue bool, parseReportAsFailure bool, debugLog *logger.Logger) *model.IssueReportingConfig {
	configData, exists := outputMap[yamlKey]
	if !exists {
		return nil
	}

	// Explicitly disabled: missing-data: false
	if configBool, ok := configData.(bool); ok && !configBool {
		debugLog.Printf("%s configuration explicitly disabled", yamlKey)
		return nil
	}

	cfg := &model.IssueReportingConfig{}

	// Enabled with no value: missing-data: (nil)
	if configData == nil {
		debugLog.Printf("%s configuration enabled with defaults", yamlKey)
		createIssueStr := strconv.FormatBool(defaultCreateIssue)
		cfg.CreateIssue = &createIssueStr
		if parseReportAsFailure {
			trueVal := "true"
			cfg.ReportAsFailure = &trueVal
		}
		cfg.TitlePrefix = defaultTitle
		cfg.Labels = []string{}
		return cfg
	}

	if configMap, ok := configData.(map[string]any); ok {
		debugLog.Printf("Parsing %s configuration from map", yamlKey)
		ParseBase(configMap, &cfg.BaseSafeOutputConfig, 0)

		// Pre-process create-issue to support literal booleans and GitHub Actions expressions.
		if err := PreprocessBoolFieldAsString(configMap, "create-issue", debugLog); err != nil {
			debugLog.Printf("Invalid create-issue value for %s: %v", yamlKey, err)
			return nil
		}

		if createIssueVal, exists := configMap["create-issue"]; exists {
			if createIssueStr, ok := createIssueVal.(string); ok {
				cfg.CreateIssue = &createIssueStr
				debugLog.Printf("create-issue: %s", createIssueStr)
			}
		} else {
			createIssueStr := strconv.FormatBool(defaultCreateIssue)
			cfg.CreateIssue = &createIssueStr
		}

		// Parse report-as-failure field (only for missing-tool and missing-data, not report-incomplete)
		if parseReportAsFailure {
			if err := PreprocessBoolFieldAsString(configMap, "report-as-failure", debugLog); err != nil {
				debugLog.Printf("Invalid report-as-failure value for %s: %v", yamlKey, err)
				return nil
			}
			if reportAsFailureVal, exists := configMap["report-as-failure"]; exists {
				if reportAsFailureStr, ok := reportAsFailureVal.(string); ok {
					cfg.ReportAsFailure = &reportAsFailureStr
					debugLog.Printf("report-as-failure: %s", reportAsFailureStr)
				}
			} else {
				trueVal := "true"
				cfg.ReportAsFailure = &trueVal
			}
		}

		if titlePrefix, exists := configMap["title-prefix"]; exists {
			if titlePrefixStr, ok := titlePrefix.(string); ok {
				cfg.TitlePrefix = titlePrefixStr
				debugLog.Printf("title-prefix: %s", titlePrefixStr)
			}
		} else {
			cfg.TitlePrefix = defaultTitle
		}

		if _, exists := configMap["labels"]; exists {
			cfg.Labels = ParseStringArrayFromConfig(configMap, "labels", debugLog)
			debugLog.Printf("labels: %v", cfg.Labels)
		} else {
			cfg.Labels = []string{}
		}
	}

	return cfg
}
