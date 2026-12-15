package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"strconv"

	"github.com/github/gh-aw/pkg/logger"
)

var missingDataLog = logger.New("workflow:missing_data")
var missingToolLog = logger.New("workflow:missing_tool")
var reportIncompleteLog = logger.New("workflow:report_incomplete")

// IssueReportingConfig holds configuration shared by safe-output types that create GitHub issues
// (missing-data and missing-tool). Both types have identical fields; the yaml tags on the
// parent struct fields give them their distinct YAML keys.
type IssueReportingConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	CreateIssue          *string  `yaml:"create-issue,omitempty"`      // Whether to create/update issues. Defaults to false for missing-tool/missing-data (treated as agent failures), true for report-incomplete. Supports literal bool or GitHub Actions expression.
	ReportAsFailure      *string  `yaml:"report-as-failure,omitempty"` // Whether to surface these signals as agent failures (default: true). Set to false to revert to old behavior. Supports literal bool or GitHub Actions expression.
	TitlePrefix          string   `yaml:"title-prefix,omitempty"`      // Prefix for issue titles
	Labels               []string `yaml:"labels,omitempty"`            // Labels to add to created issues
	Implicit             bool     `yaml:"-"`                           // True when this config was auto-defaulted rather than authored by the user; recomputed after import merges (e.g. for report-incomplete's create-issue default)
}

// Type aliases so existing code (compiler_types.go, tests, etc.) continues to compile unchanged.
// Both resolve to IssueReportingConfig; the distinct names preserve semantic clarity at usage sites.
type MissingDataConfig = IssueReportingConfig
type MissingToolConfig = IssueReportingConfig

// ReportIncompleteConfig holds configuration for the report_incomplete safe output.
// report_incomplete is a structured signal that the agent could not complete its
// assigned task due to an infrastructure or tool failure (e.g., MCP server crash,
// missing authentication, inaccessible repository).
//
// When an agent emits report_incomplete, gh-aw activates failure handling even
// when the agent process exits 0 and other safe outputs were also emitted.
// This prevents semantically-empty outputs (e.g., a comment describing tool
// failures) from being classified as a successful result.
//
// ReportIncompleteConfig is a type alias for IssueReportingConfig so that it
// supports the same create-issue, title-prefix, and labels configuration fields
// as missing-tool and missing-data.
type ReportIncompleteConfig = IssueReportingConfig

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

func (c *Compiler) parseMissingDataConfig(outputMap map[string]any) *MissingDataConfig {
	return c.parseIssueReportingConfig(normalizeMissingReportKeys(outputMap), "report-missing-data", "[missing data]", false, true, missingDataLog)
}

func (c *Compiler) parseMissingToolConfig(outputMap map[string]any) *MissingToolConfig {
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
func (c *Compiler) parseReportIncompleteConfig(outputMap map[string]any) *ReportIncompleteConfig {
	return c.parseIssueReportingConfig(outputMap, "report-incomplete", "[incomplete]", true, false, reportIncompleteLog)
}

func (c *Compiler) parseIssueReportingConfig(outputMap map[string]any, yamlKey, defaultTitle string, defaultCreateIssue bool, parseReportAsFailure bool, debugLog *logger.Logger) *IssueReportingConfig {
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
		c.parseBaseSafeOutputConfig(configMap, &cfg.BaseSafeOutputConfig, 0)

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
