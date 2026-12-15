package workflow

import (
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var compilerDevelopmentLog = logger.New("workflow:compiler_development")

func (c *Compiler) disableDryRunPushJobs() {
	if !c.dryRunEffects().DisablePushJobs {
		return
	}
	for name, job := range c.jobManager.GetAllJobs() {
		if strings.HasPrefix(name, "push_") || name == "update_cache_memory" || name == "update_drive_memory" || name == workQueueScheduleJobName {
			if job.If != "${{ !always() }}" {
				job.If = "${{ !always() }}"
				compilerDevelopmentLog.Printf("Dry-run mutation: disable job %q", name)
			}
		}
	}
}

func (c *Compiler) dryRunWorkflowData(data *WorkflowData) *WorkflowData {
	if !c.activePolicy(data).DryRun {
		return data
	}
	result := c.applyDryRunSemanticNarrowing(data)
	logDryRunWorkflowChanges(data, result)
	return result
}

// applyDryRunSemanticNarrowing applies all feature-slice dry-run narrowings and
// value-copy restrictions in one pure pass without mutating data.
func (c *Compiler) applyDryRunSemanticNarrowing(data *WorkflowData) *WorkflowData {
	result := *data
	result.Slices.TriggerAccess = data.Slices.TriggerAccess.DryRun()
	result.Slices.Commands = data.Slices.Commands.DryRun()
	result.Slices.ActivationChecks = data.Slices.ActivationChecks.DryRun()
	result.Slices.ModelPolicy.AdaptiveSetting.Enabled = false
	result.Slices.Memory = data.Slices.Memory.DryRun()
	result.Slices.Experiments = data.Slices.Experiments.DryRun()
	applyDryRunWorkQueue(&result)
	result.Slices.Observability = c.compileState.features.telemetry
	if !c.compileState.active {
		result.Slices.Observability = data.Slices.Observability.DryRun()
	}
	result.Slices.ActivationFeedback = data.Slices.ActivationFeedback.DryRun()
	// Budget overrides are suppressed, but activation and conclusion still
	// record admission metadata from the bound gate.
	result.Slices.RunGating.Admission = false
	applyDryRunDailyAICredits(&result, data)
	applyDryRunBudgets(&result, data)
	tools := *data.effectiveTools()
	if tools.GitHub != nil {
		github := *tools.GitHub
		github.ReadOnly = true
		tools.GitHub = &github
	}
	result.Tools = &tools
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
