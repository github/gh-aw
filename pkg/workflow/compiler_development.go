package workflow

import (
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

func disableConclusionIssueCreation(config *IssueReportingConfig) *IssueReportingConfig {
	if config == nil {
		return nil
	}
	result := *config
	value := "false"
	result.CreateIssue = &value
	return &result
}
