package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/workflow/model"
)

type NoOpConfig = model.NoOpConfig

type noopConclusionFacts struct {
	mainJob, workflowID        string
	metadata                   scriptEnv
	detection, evals, steering bool
}

func noopConclusion(config *NoOpConfig, facts noopConclusionFacts) conclusionReport {
	if config == nil {
		return conclusionReport{commentEnv: scriptEnv{{"GH_AW_NOOP_COMMENT_BODY", ""}}}
	}
	var envVars scriptEnv
	envVars.optional("GH_AW_NOOP_MAX", config.Max)
	envVars = append(envVars, facts.metadata...)
	envVars.add("GH_AW_RUN_URL", workflowRunURL)
	envVars.add("GH_AW_AGENT_CONCLUSION", fmt.Sprintf("${{ needs.%s.result }}", facts.mainJob))
	envVars.defaultTrue("GH_AW_NOOP_REPORT_AS_ISSUE", config.ReportAsIssue)
	envVars.output("GH_AW_AIC", facts.mainJob, "aic")
	if facts.detection {
		envVars.output("GH_AW_THREAT_DETECTION_AIC", "detection", "aic")
	}
	if facts.evals {
		envVars.output("GH_AW_EVALS_AIC", "evals", "aic")
	}
	envVars.output("GH_AW_AMBIENT_CONTEXT", facts.mainJob, "ambient_context")
	if facts.workflowID != "" {
		envVars.add("GH_AW_WORKFLOW_ID", facts.workflowID)
		if facts.steering {
			envVars.output("GH_AW_STEERING_ISSUE_NUMBER", "activation", "steering_issue_number")
			envVars.output("GH_AW_STEERING_ISSUE_URL", "activation", "steering_issue_url")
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
		commentEnv: scriptEnv{{"GH_AW_NOOP_COMMENT_BODY", "${{ steps.noop.outputs.noop_comment_body }}"}},
	}
}
