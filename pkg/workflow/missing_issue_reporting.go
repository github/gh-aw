package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/model"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
)

var missingDataLog = logger.New("workflow:missing_data")
var missingToolLog = logger.New("workflow:missing_tool")
var reportIncompleteLog = logger.New("workflow:report_incomplete")

type IssueReportingConfig = model.IssueReportingConfig

type MissingDataConfig = model.MissingDataConfig
type MissingToolConfig = model.MissingToolConfig

type ReportIncompleteConfig = model.ReportIncompleteConfig

func issueReportEnv(config *IssueReportingConfig, prefix string, metadata []string) []string {
	env := buildTemplatableIntEnvVar(prefix+"_MAX", config.Max)
	env = append(env, buildTemplatableBoolEnvVar(prefix+"_CREATE_ISSUE", config.CreateIssue)...)
	if config.TitlePrefix != "" {
		env = append(env, fmt.Sprintf("          %s_TITLE_PREFIX: %q\n", prefix, config.TitlePrefix))
	}
	if len(config.Labels) > 0 {
		labels, err := json.Marshal(config.Labels)
		if err != nil {
			panic(fmt.Sprintf("BUG: failed to marshal issue labels: %v", err))
		}
		env = append(env, fmt.Sprintf("          %s_LABELS: %q\n", prefix, labels))
	}
	return append(env, metadata...)
}

func missingToolConclusion(config *IssueReportingConfig, metadata []string) conclusionReport {
	if config == nil {
		return conclusionReport{}
	}
	return conclusionReport{
		step: &GitHubScriptStepConfig{
			StepName:      "Record missing tool",
			StepID:        "missing_tool",
			CustomEnvVars: issueReportEnv(config, "GH_AW_MISSING_TOOL", metadata),
			Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/missing_tool.cjs'); await main();",
			ScriptFile:    "missing_tool.cjs",
			CustomToken:   config.GitHubToken,
		},
		outputs: map[string]string{
			"tools_reported": "${{ steps.missing_tool.outputs.tools_reported }}",
			"total_count":    "${{ steps.missing_tool.outputs.total_count }}",
		},
	}
}

func incompleteConclusion(config *IssueReportingConfig, metadata []string) conclusionReport {
	if config == nil {
		return conclusionReport{}
	}
	return conclusionReport{
		step: &GitHubScriptStepConfig{
			StepName:      "Record incomplete",
			StepID:        "report_incomplete",
			CustomEnvVars: issueReportEnv(config, "GH_AW_REPORT_INCOMPLETE", metadata),
			Script:        "const { main } = require('${{ runner.temp }}/gh-aw/actions/report_incomplete_handler.cjs'); await main();",
			ScriptFile:    "report_incomplete_handler.cjs",
			CustomToken:   config.GitHubToken,
		},
		outputs: map[string]string{
			"incomplete_count": "${{ steps.report_incomplete.outputs.incomplete_count }}",
		},
	}
}

func (c *safeOutputDecoder) parseMissingDataConfig(outputMap map[string]any) *MissingDataConfig {
	return c.parseIssueReportingConfig(normalizeMissingReportKeys(outputMap), "report-missing-data", "[missing data]", false, true, missingDataLog)
}

func (c *safeOutputDecoder) parseMissingToolConfig(outputMap map[string]any) *MissingToolConfig {
	return c.parseIssueReportingConfig(normalizeMissingReportKeys(outputMap), "report-missing-tool", "[missing tool]", false, true, missingToolLog)
}

func normalizeMissingReportKeys(outputMap map[string]any) map[string]any {
	if outputMap == nil {
		return nil
	}
	normalized := maps.Clone(outputMap)
	for _, kind := range []string{"tool", "data"} {
		legacy, canonical := "missing-"+kind, "report-missing-"+kind
		if value, exists := normalized[legacy]; exists {
			if _, canonicalExists := normalized[canonical]; !canonicalExists {
				normalized[canonical] = value
			}
			delete(normalized, legacy)
		}
	}
	return normalized
}

// parseReportIncompleteConfig handles report_incomplete configuration.
func (c *safeOutputDecoder) parseReportIncompleteConfig(outputMap map[string]any) *ReportIncompleteConfig {
	return c.parseIssueReportingConfig(outputMap, "report-incomplete", "[incomplete]", true, false, reportIncompleteLog)
}

func (c *safeOutputDecoder) parseIssueReportingConfig(outputMap map[string]any, yamlKey, defaultTitle string, defaultCreateIssue bool, parseReportAsFailure bool, debugLog *logger.Logger) *IssueReportingConfig {
	configData, exists := outputMap[yamlKey]
	if !exists {
		return nil
	}

	// Explicitly disabled: missing-data: false
	if configBool, ok := configData.(bool); ok && !configBool {
		debugLog.Printf("%s configuration explicitly disabled", yamlKey)
		return nil
	}

	cfg := &IssueReportingConfig{}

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
		safeoutputs.ParseBase(configMap, &cfg.BaseSafeOutputConfig, 0)

		// Pre-process create-issue to support literal booleans and GitHub Actions expressions.
		if err := preprocessBoolFieldAsString(configMap, "create-issue", debugLog); err != nil {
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
			if err := preprocessBoolFieldAsString(configMap, "report-as-failure", debugLog); err != nil {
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
