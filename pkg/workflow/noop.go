package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/model"
)

type NoOpConfig = model.NoOpConfig

type noopConclusionFacts struct {
	mainJob, workflowID        string
	metadata                   []string
	detection, evals, steering bool
}

func noopConclusion(config *NoOpConfig, facts noopConclusionFacts) conclusionReport {
	if config == nil {
		return conclusionReport{commentEnv: []string{"          GH_AW_NOOP_COMMENT_BODY: \"\"\n"}}
	}
	var envVars []string
	envVars = append(envVars, buildTemplatableIntEnvVar("GH_AW_NOOP_MAX", config.Max)...)
	envVars = append(envVars, facts.metadata...)
	envVars = append(envVars, "          GH_AW_RUN_URL: ${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}\n")
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AGENT_CONCLUSION: ${{ needs.%s.result }}\n", facts.mainJob))
	envVars = append(envVars, buildTemplatableBoolEnvVar("GH_AW_NOOP_REPORT_AS_ISSUE", config.ReportAsIssue)...)
	if config.ReportAsIssue == nil {
		envVars = append(envVars, "          GH_AW_NOOP_REPORT_AS_ISSUE: \"true\"\n")
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AIC: ${{ needs.%s.outputs.aic }}\n", facts.mainJob))
	if facts.detection {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_THREAT_DETECTION_AIC: ${{ needs.%s.outputs.aic }}\n", constants.DetectionJobName))
	}
	if facts.evals {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_EVALS_AIC: ${{ needs.%s.outputs.aic }}\n", constants.EvalsJobName))
	}
	envVars = append(envVars, fmt.Sprintf("          GH_AW_AMBIENT_CONTEXT: ${{ needs.%s.outputs.ambient_context }}\n", facts.mainJob))
	if facts.workflowID != "" {
		envVars = append(envVars, fmt.Sprintf("          GH_AW_WORKFLOW_ID: %q\n", facts.workflowID))
		if facts.steering {
			envVars = append(envVars,
				"          GH_AW_STEERING_ISSUE_NUMBER: ${{ needs.activation.outputs.steering_issue_number }}\n",
				"          GH_AW_STEERING_ISSUE_URL: ${{ needs.activation.outputs.steering_issue_url }}\n",
			)
		}
	}
	return conclusionReport{
		step: &GitHubScriptStepConfig{
			StepName:      "Process no-op messages",
			StepID:        "noop",
			CustomEnvVars: envVars,
			ScriptFile:    "handle_noop_message.cjs",
			CustomToken:   config.GitHubToken,
		},
		outputs: map[string]string{
			"noop_message":      "${{ steps.noop.outputs.noop_message }}",
			"noop_comment_body": "${{ steps.noop.outputs.noop_comment_body }}",
		},
		commentEnv: []string{"          GH_AW_NOOP_COMMENT_BODY: ${{ steps.noop.outputs.noop_comment_body }}\n"},
	}
}
