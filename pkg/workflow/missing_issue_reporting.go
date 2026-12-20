package workflow

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/model"
)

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
