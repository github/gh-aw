package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var compilerDevelopmentLog = logger.New("workflow:compiler_development")

func (c *compilation) disableDryRunPushJobs(jobs *JobManager) {
	if !c.settings.dryRunEffects().DisablePushJobs {
		return
	}
	for name, job := range jobs.ordered {
		if strings.HasPrefix(name, "push_") || name == "update_cache_memory" || name == "update_drive_memory" || name == workQueueScheduleJobName {
			if job.If != "${{ !always() }}" {
				job.If = "${{ !always() }}"
				compilerDevelopmentLog.Printf("Dry-run mutation: disable job %q", name)
			}
		}
	}
}

func (c *compilation) dryRunWorkflowData(data *WorkflowData) *WorkflowData {
	if !c.settings.dryRun {
		return data
	}
	result := applyDryRunSemanticNarrowing(data)
	logDryRunWorkflowChanges(data, result)
	return result
}

// applyDryRunSemanticNarrowing applies all feature-slice dry-run narrowings and
// value-copy restrictions in one pure pass without mutating data.
func applyDryRunSemanticNarrowing(data *WorkflowData) *WorkflowData {
	result := *data
	result.Triggers.TriggerAccess = data.Triggers.TriggerAccess.DryRun()
	result.Triggers.Commands = data.Triggers.Commands.DryRun()
	result.Triggers.ActivationChecks = data.Triggers.ActivationChecks.DryRun()
	result.ModelPolicy.AdaptiveSetting.Enabled = false
	tools := *data.EffectiveTools()
	tools.Memory = tools.Memory.DryRun()
	result.Tools = &tools
	result.Experiments = data.Experiments.DryRun()
	applyDryRunWorkQueue(&result)
	// Suppress telemetry generation here; final YAML filtering also covers
	// environment entries introduced by job builders.
	result.Observability = data.Observability.DryRun()
	result.Triggers.ActivationFeedback = data.Triggers.ActivationFeedback.DryRun()
	result.Triggers.RunGating = data.Triggers.RunGating.DryRun()
	applyDryRunDailyAICredits(&result, data)
	applyDryRunBudgets(&result, data)
	if tools.GitHub != nil {
		github := *tools.GitHub
		github.ReadOnly = true
		tools.GitHub = &github
	}
	if data.SafeOutputs != nil {
		outputs := *data.SafeOutputs
		staged := TemplatableBool("true")
		outputs.Staged = &staged
		outputs.AuthorizationCoverage = maps.Clone(outputs.AuthorizationCoverage)
		for name, coverage := range outputs.AuthorizationCoverage {
			switch coverage {
			case "", "unconfigured", "builtin-exempt", "staged":
			default:
				outputs.AuthorizationCoverage[name] = "staged"
			}
		}
		disableConclusionIssueReporting(&outputs)
		result.SafeOutputs = &outputs
	}
	return &result
}

func disableConclusionIssueCreation(config *IssueReportingConfig) *IssueReportingConfig {
	if config == nil {
		return nil
	}
	result := *config
	value := "false"
	result.CreateIssue = &value
	return &result
}
