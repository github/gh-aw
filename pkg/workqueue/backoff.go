//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/robfig/cron/v3"
)

// Producer backoff (`gh aw work-queue step backoff`): a
// scheduled producer with too much pending Work produces only when its doubled
// schedule fired since its previous scheduled run.

// backoffDecision is whether a scheduled run produces, with its pending Work and level.
type backoffDecision struct {
	Produce bool `json:"produce"`
	Pending int  `json:"pending"`
	Level   int  `json:"level"`
}

const (
	maxBackoffCrons   = 16
	maxBackoffMinutes = 366 * 1440
)

// backoffCron matches doubled schedules `minute hour day month *`, each field a
// number, `*`, `*/n` or `a/n`; backoffCronStep is one step.
var (
	backoffCron     = regexp.MustCompile(`^(\*|\d+)(\/\d+)?( (\*|\d+)(\/\d+)?){3} \*$`)
	backoffCronStep = regexp.MustCompile(`/\d+`)
)

func backoffInvalid(message string) error { return queueError("backoff_invalid", "%s", message) }

// parseBackoffConfig parses GH_AW_WORK_QUEUE_BACKOFF; nil when unset or empty.
func parseBackoffConfig(raw string) (*BackoffConfig, error) {
	if raw == "" {
		return nil, nil
	}
	value, err := decodeStrict([]byte(raw))
	if err != nil {
		return nil, backoffInvalid("GH_AW_WORK_QUEUE_BACKOFF must be a JSON object; recompile the workflow")
	}
	record, err := closed(value, []string{"size", "schedules"}, []string{"step"}, "backoff config", "backoff_invalid")
	if err != nil {
		return nil, err
	}
	bounded := func(value any) (int, bool) {
		number, err := integer(value, 1, MaxBackoff, "")
		return int(number), err == nil
	}
	size, ok := bounded(record["size"])
	if !ok {
		return nil, backoffInvalid(fmt.Sprintf("size must be an integer in 1..%d; recompile the workflow", MaxBackoff))
	}
	config := &BackoffConfig{Size: size}
	if has(record, "step") {
		if config.Step, ok = bounded(record["step"]); !ok {
			return nil, backoffInvalid(fmt.Sprintf("step must be an integer in 1..%d; recompile the workflow", MaxBackoff))
		}
	}
	schedules, ok := record["schedules"].([]any)
	if ok && len(schedules) >= 1 && len(schedules) <= maxBackoffCrons {
		for _, schedule := range schedules {
			expression, isString := schedule.(string)
			if !isString || !backoffCron.MatchString(expression) {
				ok = false
				break
			}
			config.Schedules = append(config.Schedules, expression)
		}
	} else {
		ok = false
	}
	if !ok {
		return nil, backoffInvalid(fmt.Sprintf(`schedules must be 1..%d cron expressions of the form "minute hour day month *"; recompile the workflow`, maxBackoffCrons))
	}
	return config, nil
}

// backoffLevel is the backoff level of a pending Work count: 0 produces on the
// base schedule; level L ≥ 1 produces on config.Schedules[L-1].
func backoffLevel(pending int, config BackoffConfig) int {
	if pending < config.Size {
		return 0
	}
	level := 1
	if config.Step != 0 {
		level = 1 + (pending-config.Size)/config.Step
	}
	return min(level, len(config.Schedules))
}

// cronFiresWithin reports whether the UTC cron `minute hour day month *` fires
// at a minute boundary t with after < t ≤ until (Unix milliseconds); NaN never
// fires and windows over 366 days always do. Steps beyond int saturate, so
// they match only their start.
func cronFiresWithin(expression string, after, until float64) (bool, error) {
	if !backoffCron.MatchString(expression) {
		return false, backoffInvalid("cron \"" + expression + "\" must have the form \"minute hour day month *\"")
	}
	schedule, err := cron.ParseStandard(backoffCronStep.ReplaceAllStringFunc(expression, func(step string) string {
		if _, err := strconv.Atoi(step[1:]); err != nil {
			return "/" + strconv.Itoa(math.MaxInt32)
		}
		return step
	}))
	if err != nil {
		return false, backoffInvalid("cron \"" + expression + "\" is out of range: " + err.Error())
	}
	first, last := math.Floor(after/60000)+1, math.Floor(until/60000)
	if last-first+1 > maxBackoffMinutes {
		return true, nil
	}
	if !(last >= first) {
		return false, nil
	}
	next := schedule.Next(time.UnixMilli(int64(math.Floor(after))).UTC())
	return !next.IsZero() && float64(next.UnixMilli()) <= until, nil
}

// backoffTime is Date.parse of a GitHub timestamp, NaN when unparseable.
func backoffTime(value any) float64 {
	text, _ := value.(string)
	at, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return math.NaN()
	}
	return float64(at.UnixMilli())
}

// producerBackoff decides whether this scheduled producer run produces. Manual
// and delivery runs are never gated; any error reading the queue or run history
// fails open.
func producerBackoff(ctx context.Context, runtime *runtime, config BackoffConfig) backoffDecision {
	if runtime.Getenv("GITHUB_EVENT_NAME") != "schedule" {
		return backoffDecision{Produce: true}
	}
	decision, err := producerBackoffDecision(ctx, runtime, config)
	if err != nil {
		runtime.Warning("Work queue backoff check failed: " + err.Error() + "; producing")
		return backoffDecision{Produce: true}
	}
	return decision
}

func producerBackoffDecision(ctx context.Context, runtime *runtime, config BackoffConfig) (backoffDecision, error) {
	actor, err := runtime.Actor("observer")
	if err != nil {
		return backoffDecision{}, err
	}
	if actor.Workflow == "" {
		return backoffDecision{}, errors.New("this run's workflow path is unknown")
	}
	queue, err := runtime.OpenQueue("observer", nil)
	if err != nil {
		return backoffDecision{}, err
	}
	latest, err := queue.Load(ctx)
	if err != nil {
		return backoffDecision{}, err
	}
	pending := 0
	for _, work := range latest.State.Works {
		if work.State != "available" && work.State != "claimed" {
			continue
		}
		if creator, ok := latest.State.WorkCreators[work.WorkID]; ok && creator.Workflow == actor.Workflow && creator.Repository == actor.Repository {
			pending++
		}
	}
	level := backoffLevel(pending, config)
	runtime.Info(fmt.Sprintf("Work queue backoff: %d pending Work submitted by %s (backoff-size %d); level %d", pending, actor.Workflow, config.Size, level))
	if level == 0 {
		return backoffDecision{Produce: true, Pending: pending, Level: level}, nil
	}
	client, err := runtime.GitHub(tokenQueue)
	if err != nil {
		return backoffDecision{}, err
	}
	owner, repo, err := runtime.Repository()
	if err != nil {
		return backoffDecision{}, err
	}
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions"
	run := object{}
	runID, err := runtime.RunID()
	if err != nil {
		return backoffDecision{}, err
	}
	if _, err := restjson(ctx, client, http.MethodGet, base+"/runs/"+runID, nil, &run); err != nil {
		return backoffDecision{}, err
	}
	created := memberString(run, "created_at")
	workflowID, ok := memberInt(run, "workflow_id")
	if created == "" || !ok {
		return backoffDecision{}, queueError("request_invalid", "GitHub workflow run has no created_at or workflow_id")
	}
	query := url.Values{"event": {"schedule"}, "created": {"<=" + created}, "per_page": {"10"}}
	listing := object{}
	if _, err := restjson(ctx, client, http.MethodGet, base+"/workflows/"+strconv.FormatInt(workflowID, 10)+"/runs?"+query.Encode(), nil, &listing); err != nil {
		return backoffDecision{}, err
	}
	runs, ok := listing["workflow_runs"].([]any)
	if !ok {
		return backoffDecision{}, queueError("request_invalid", "GitHub response has no workflow_runs array")
	}
	var previous object
	currentID, hasCurrentID := memberInt(run, "id")
	for _, candidate := range runs {
		entry, _ := candidate.(object)
		if id, ok := memberInt(entry, "id"); ok && hasCurrentID && id < currentID {
			previous = entry
			break
		}
	}
	if previous == nil {
		runtime.Info("Work queue backoff: no earlier scheduled run; producing")
		return backoffDecision{Produce: true, Pending: pending, Level: level}, nil
	}
	cron := config.Schedules[level-1]
	produce, err := cronFiresWithin(cron, backoffTime(previous["created_at"]), backoffTime(run["created_at"]))
	if err != nil {
		return backoffDecision{}, err
	}
	id, _ := memberInt(previous, "id")
	previousID := strconv.FormatInt(id, 10)
	if produce {
		runtime.Info("Work queue backoff: schedule \"" + cron + "\" fired since scheduled run " + previousID + "; producing")
	} else {
		runtime.Info("Work queue backoff: schedule \"" + cron + "\" has not fired since scheduled run " + previousID + "; not producing")
	}
	return backoffDecision{Produce: produce, Pending: pending, Level: level}, nil
}

// writeDenialSummary is pre_activation_summary.cjs#writeDenialSummary: the
// pre_activation_skip.md prompt when it is installed, else the built-in notice.
func writeDenialSummary(runtime *runtime, reason, remediation string) error {
	content := ""
	if temp := runtime.Getenv("RUNNER_TEMP"); temp != "" {
		if template, err := os.ReadFile(filepath.Join(temp, "gh-aw", "prompts", "pre_activation_skip.md")); err == nil {
			values := map[string]string{"reason": reason, "remediation": remediation}
			content = templateKeyPattern.ReplaceAllStringFunc(string(template), func(match string) string {
				if value, ok := values[match[1:len(match)-1]]; ok {
					return value
				}
				return match
			})
		}
	}
	content = cmp.Or(content, "> [!NOTE]\n> **Workflow Activation Skipped**\n\n> "+reason+"\n\n**Remediation:** "+remediation+"\n\n---\n_See the `pre_activation` job log for full details._")
	return runtime.Summary(content)
}

// runBackoffStep is the pre-activation gate of a scheduled queue producer.
func runBackoffStep(ctx context.Context, runtime *runtime) error {
	config, err := parseBackoffConfig(runtime.Getenv("GH_AW_WORK_QUEUE_BACKOFF"))
	if err != nil {
		return err
	}
	if config == nil {
		return queueError("backoff_invalid", "GH_AW_WORK_QUEUE_BACKOFF is missing; recompile the workflow")
	}
	decision := producerBackoff(ctx, runtime, *config)
	if err := runtime.SetOutput("work_queue_backoff_ok", strconv.FormatBool(decision.Produce)); err != nil {
		return err
	}
	if decision.Produce {
		return nil
	}
	return writeDenialSummary(runtime,
		fmt.Sprintf("Work queue backoff: %d pending Work submitted by this workflow (backoff-size %d).", decision.Pending, config.Size),
		"Wait for the queue to drain, or raise `tools.work-queue.backoff-size` in the workflow frontmatter.")
}
