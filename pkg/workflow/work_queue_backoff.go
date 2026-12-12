package workflow

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/typeutil"
)

var workQueueBackoffLog = logger.New("workflow:work_queue_backoff")

const maxWorkQueueBackoff = 4096

// workQueueBackoff is the compiled producer backoff; env is its JSON, GH_AW_WORK_QUEUE_BACKOFF.
type workQueueBackoff struct {
	Size      int      `json:"size"`
	Step      int      `json:"step,omitempty"`
	Schedules []string `json:"schedules"` // scattered crons of DoubleSchedule applied 1, 2, … times
	env       string
}

// isScheduledWorkQueueProducer reports whether scheduled runs of this workflow submit
// Work: a scheduled worker, or a scheduled dispatcher.
func isScheduledWorkQueueProducer(data *WorkflowData) bool {
	if isScheduledWorkQueueWorker(data) {
		return true
	}
	if workQueueRuntimeRole(data) != "dispatcher" {
		return false
	}
	events, parsed := activationEventSet(data.On)
	return parsed && setutil.Contains(events, "schedule")
}

// usesPreActivationWorkQueueBackoff reports whether the backoff gate runs in
// pre_activation. Scheduled workers gate inside their work_queue_schedule job.
func usesPreActivationWorkQueueBackoff(data *WorkflowData) bool {
	return data.workQueueBackoff != nil && !isScheduledWorkQueueWorker(data)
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

// configureWorkQueueBackoff validates tools.work-queue.backoff-size and backoff-step
// and compiles the backoff ladder into data.workQueueBackoff.
func configureWorkQueueBackoff(data *WorkflowData, config map[string]any) error {
	rawSize, hasSize := config["backoff-size"]
	rawStep, hasStep := config["backoff-step"]
	if !hasSize && !hasStep {
		return nil
	}
	if !hasSize {
		return errors.New("tools.work-queue.backoff-step: requires backoff-size")
	}
	size, ok := typeutil.ParseIntValue(rawSize)
	if !ok || size < 1 || size > maxWorkQueueBackoff {
		return errors.New("tools.work-queue.backoff-size: must be an integer in 1..4096")
	}
	step := 0
	if hasStep {
		step, ok = typeutil.ParseIntValue(rawStep)
		if !ok || step < 1 || step > maxWorkQueueBackoff {
			return errors.New("tools.work-queue.backoff-step: must be an integer in 1..4096")
		}
	}
	if !isScheduledWorkQueueProducer(data) {
		return errors.New("tools.work-queue.backoff-size: requires on.schedule and a workflow that submits Work: worker: true, or a dispatcher with safe-outputs.dispatch-workflow.workflows")
	}
	if len(data.scheduleSources) != 1 {
		return fmt.Errorf("tools.work-queue.backoff-size: requires exactly one on.schedule entry, got %d", len(data.scheduleSources))
	}
	source := data.scheduleSources[0]
	if source.fuzzyCron == "" {
		return errors.New(`tools.work-queue.backoff-size: on.schedule must be a fuzzy schedule such as "daily" or "every 30m"; a cron expression cannot be doubled`)
	}
	schedules, err := workQueueBackoffSchedules(source)
	if err != nil {
		return fmt.Errorf("tools.work-queue.backoff-size: %w", err)
	}
	if len(schedules) == 0 {
		return errors.New("tools.work-queue.backoff-size: on.schedule interval cannot be doubled")
	}
	workQueueBackoffLog.Printf("Compiled work queue backoff: size=%d, step=%d, schedules=%v", size, step, schedules)
	backoff := &workQueueBackoff{Size: size, Step: step, Schedules: schedules}
	encoded, err := json.Marshal(backoff)
	if err != nil {
		return fmt.Errorf("tools.work-queue.backoff-size: %w", err)
	}
	backoff.env = string(encoded)
	data.workQueueBackoff = backoff
	return nil
}

// generateWorkQueueBackoffCheck adds the pre_activation step that skips a scheduled
// dispatcher run while its backed-off schedule has not fired.
func (c *Compiler) generateWorkQueueBackoffCheck(data *WorkflowData, steps []string) []string {
	workQueueBackoffLog.Print("Adding work queue backoff check step")
	steps = append(steps, "      - name: Check work queue backoff\n")
	steps = append(steps, fmt.Sprintf("        id: %s\n", constants.CheckWorkQueueBackoffStepID))
	steps = append(steps, fmt.Sprintf("        uses: %s\n", c.getCachedActionPin("actions/github-script", data)))
	steps = append(steps, "        env:\n")
	steps = append(steps, formatYAMLEnv("          ", "GH_AW_WORK_QUEUE_BACKOFF", data.workQueueBackoff.env))
	steps = append(steps, "        with:\n")
	steps = append(steps, "          github-token: ${{ secrets.GITHUB_TOKEN }}\n")
	steps = append(steps, "          script: |\n")
	return append(steps, generateGitHubScriptWithRequire("check_work_queue_backoff.cjs"))
}
