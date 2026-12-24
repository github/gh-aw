package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

var workQueueBackoffLog = logger.New("workflow:work_queue_backoff")

// usesPreActivationWorkQueueBackoff reports whether the backoff gate runs in
// pre_activation. Scheduled workers gate inside their work_queue_schedule job.
func usesPreActivationWorkQueueBackoff(data *WorkflowData) bool {
	return data != nil && data.EffectiveTools().WorkQueue.HasBackoff() && !isScheduledWorkQueueWorker(data)
}

// workQueueBackoffSchedules returns the ladder of doubled schedules for one
// on.schedule entry, each scattered with the entry's seed, until the interval
// cannot be doubled again.
func workQueueBackoffSchedules(source scheduleSource) ([]string, error) {
	var schedules []string
	fuzzy := source.FuzzyCron
	for {
		doubled, err := parser.DoubleSchedule(fuzzy)
		if errors.Is(err, parser.ErrScheduleNotDoublable) {
			return schedules, nil
		}
		if err != nil {
			return nil, err
		}
		cron, err := parser.ScatterSchedule(doubled, source.Seed)
		if err != nil {
			return nil, err
		}
		schedules = append(schedules, cron)
		fuzzy = doubled
	}
}

// generateWorkQueueBackoffCheck adds the pre_activation step that skips a scheduled
// dispatcher run while its backed-off schedule has not fired.
func generateWorkQueueBackoffCheck(uses, backoff string) actions.Step {
	workQueueBackoffLog.Print("Adding work queue backoff check step")
	return workQueueStep{
		Name:  "Check work queue backoff",
		ID:    string(constants.CheckWorkQueueBackoffStepID),
		Uses:  uses,
		Token: "${{ secrets.GITHUB_TOKEN }}",
		Env:   []workQueueEnv{{Key: "GH_AW_WORK_QUEUE_BACKOFF", Value: backoff}},
		Step:  "backoff",
	}.Action()
}
