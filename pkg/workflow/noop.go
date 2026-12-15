package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var noopLog = logger.New("workflow:noop")

// NoOpConfig holds configuration for no-op safe output (logging only)
type NoOpConfig struct {
	BaseSafeOutputConfig `yaml:",inline"`
	ReportAsIssue        *string `yaml:"report-as-issue,omitempty"` // Controls whether noop runs are reported as issue comments (default: true)
	// Implicit is true when this configuration was injected by default because
	// `safe-outputs` was present but no `noop` entry was authored. Implicit noop
	// configurations do not require the agentics-maintenance workflow, so that
	// compilation stays lazy and does not add maintenance files to repositories
	// that never opted into expiring safe outputs.
	Implicit bool `yaml:"-"`
}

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

// parseNoOpConfig handles noop configuration
func (c *Compiler) parseNoOpConfig(outputMap map[string]any) *NoOpConfig {
	if configData, exists := outputMap["noop"]; exists {
		noopLog.Print("Parsing noop configuration from safe-outputs")

		// Handle the case where configData is false (explicitly disabled)
		if configBool, ok := configData.(bool); ok && !configBool {
			noopLog.Print("Noop explicitly disabled")
			return nil
		}

		noopConfig := &NoOpConfig{}

		// Handle the case where configData is nil (noop: with no value)
		if configData == nil {
			// Set default max for noop messages
			noopConfig.Max = defaultIntStr(2)
			// Set default report-as-issue to true
			trueVal := "true"
			noopConfig.ReportAsIssue = &trueVal
			noopLog.Print("Noop enabled with default max=2, report-as-issue=true")
			return noopConfig
		}

		if configMap, ok := configData.(map[string]any); ok {
			// Pre-process report-as-issue as a templatable bool
			if err := preprocessBoolFieldAsString(configMap, "report-as-issue", noopLog); err != nil {
				noopLog.Printf("Invalid report-as-issue value: %v", err)
				return nil
			}

			// Parse common base fields with default max of 2
			c.parseBaseSafeOutputConfig(configMap, &noopConfig.BaseSafeOutputConfig, 2)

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
