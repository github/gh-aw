package workflow

import (
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
)

var workQueueBackoffLog = logger.New("workflow:work_queue_backoff")

// usesPreActivationWorkQueueBackoff reports whether the backoff gate runs in
// pre_activation. Scheduled workers gate inside their work_queue_schedule job.
func usesPreActivationWorkQueueBackoff(data *WorkflowData) bool {
	return data != nil && data.effectiveTools().WorkQueue.HasBackoff() && !isScheduledWorkQueueWorker(data)
}

// workQueueBackoffSchedules returns the ladder of doubled schedules for one
// on.schedule entry, each scattered with the entry's seed, until the interval
// cannot be doubled again.
func workQueueBackoffSchedules(source scheduleSource) ([]string, error) {
	var schedules []string
	fuzzy := source.fuzzyCron
	for {
		doubled, err := parser.DoubleSchedule(fuzzy)
		if errors.Is(err, parser.ErrScheduleNotDoublable) {
			return schedules, nil
		}
		if err != nil {
			return nil, err
		}
		cron, err := parser.ScatterSchedule(doubled, source.seed)
		if err != nil {
			return nil, err
		}
		schedules = append(schedules, cron)
		fuzzy = doubled
	}
}

// generateWorkQueueBackoffCheck adds the pre_activation step that skips a scheduled
// dispatcher run while its backed-off schedule has not fired.
func (c *Compiler) generateWorkQueueBackoffCheck(data *WorkflowData, steps []string) []string {
	workQueueBackoffLog.Print("Adding work queue backoff check step")
	steps = append(steps, "      - name: Check work queue backoff\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckWorkQueueBackoffStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, formatYAMLEnv("          ", "GH_AW_WORK_QUEUE_BACKOFF", data.effectiveTools().WorkQueue.Backoff.Env))
	steps = append(steps, "        with:\n")
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_work_queue_backoff.cjs"))
}
