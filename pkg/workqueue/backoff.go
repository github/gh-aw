//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Producer backoff (`gh aw work-queue step backoff`): a
// scheduled producer with too much pending Work produces only when its doubled
// schedule fired since its previous scheduled run.

// backoffConfig is the compiled GH_AW_WORK_QUEUE_BACKOFF of a scheduled producer.
type backoffConfig struct {
	Size      int      `json:"size"`
	Step      int      `json:"step,omitempty"`
	Schedules []string `json:"schedules"`
}

// backoffDecision is whether a scheduled run produces, with its pending Work and level.
type backoffDecision struct {
	Produce bool `json:"produce"`
	Pending int  `json:"pending"`
	Level   int  `json:"level"`
}

const (
	maxBackoff        = 4096
	maxBackoffCrons   = 16
	maxBackoffMinutes = 366 * 1440
)

// backoffCron matches doubled schedules `minute hour day month *`, each field a
// number, `*`, `*/n` or `a/n`.
var (
	backoffCron       = regexp.MustCompile(`^(\*|\d+)(\/\d+)?( (\*|\d+)(\/\d+)?){3} \*$`)
	backoffCronField  = regexp.MustCompile(`^(\*|\d+)(?:/(\d+))?$`)
	denialTemplateKey = regexp.MustCompile(`\{(\w+)\}`)
)

var backoffCronFields = []struct {
	name     string
	min, max int64
}{{"minute", 0, 59}, {"hour", 0, 23}, {"day of month", 1, 31}, {"month", 1, 12}}

func backoffInvalid(message string) error { return queueError("backoff_invalid", "%s", message) }

// parseBackoffConfig parses GH_AW_WORK_QUEUE_BACKOFF; nil when unset or empty.
func parseBackoffConfig(raw string) (*backoffConfig, error) {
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
		number, err := integer(value, 1, maxBackoff, "")
		return int(number), err == nil
	}
	size, ok := bounded(record["size"])
	if !ok {
		return nil, backoffInvalid(fmt.Sprintf("size must be an integer in 1..%d; recompile the workflow", maxBackoff))
	}
	config := &backoffConfig{Size: size}
	if has(record, "step") {
		if config.Step, ok = bounded(record["step"]); !ok {
			return nil, backoffInvalid(fmt.Sprintf("step must be an integer in 1..%d; recompile the workflow", maxBackoff))
		}
	}
	schedules, ok := record["schedules"].([]any)
	if ok && len(schedules) >= 1 && len(schedules) <= maxBackoffCrons {
		for _, schedule := range schedules {
			cron, isString := schedule.(string)
			if !isString || !backoffCron.MatchString(cron) {
				ok = false
				break
			}
			config.Schedules = append(config.Schedules, cron)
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
func backoffLevel(pending int, config backoffConfig) int {
	if pending < config.Size {
		return 0
	}
	level := 1
	if config.Step != 0 {
		level = 1 + (pending-config.Size)/config.Step
	}
	return min(level, len(config.Schedules))
}

// parseBackoffCronField is the set of values one cron field matches.
func parseBackoffCronField(field, name string, minimum, maximum int64) (map[int64]bool, error) {
	match := backoffCronField.FindStringSubmatch(field)
	if match == nil {
		return nil, backoffInvalid("cron " + name + " field \"" + field + "\" is not supported")
	}
	from := minimum
	if match[1] != "*" {
		from = backoffCronNumber(match[1])
	}
	to := from
	if match[1] == "*" || match[2] != "" {
		to = maximum
	}
	stride := int64(1)
	if match[2] != "" {
		stride = backoffCronNumber(match[2])
	}
	if from < minimum || from > maximum || stride < 1 {
		return nil, backoffInvalid("cron " + name + " field \"" + field + "\" is out of range")
	}
	values := map[int64]bool{}
	for value := from; value <= to; value += stride {
		values[value] = true
		if stride > maximum {
			break
		}
	}
	return values, nil
}

// backoffCronNumber is Number(digits), saturating beyond every field bound.
func backoffCronNumber(digits string) int64 {
	value, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return math.MaxInt32
	}
	return min(value, math.MaxInt32)
}

// cronFiresWithin reports whether the UTC cron `minute hour day month *` fires
// at a minute boundary t with after < t ≤ until (Unix milliseconds); NaN never
// fires and windows over 366 days always do.
func cronFiresWithin(cron string, after, until float64) (bool, error) {
	fields := strings.Split(cron, " ")
	if len(fields) != 5 || fields[4] != "*" {
		return false, backoffInvalid("cron \"" + cron + "\" must have the form \"minute hour day month *\"")
	}
	sets := make([]map[int64]bool, 4)
	for index, bounds := range backoffCronFields {
		set, err := parseBackoffCronField(fields[index], bounds.name, bounds.min, bounds.max)
		if err != nil {
			return false, err
		}
		sets[index] = set
	}
	minutes, hours, days, months := sets[0], sets[1], sets[2], sets[3]
	first := math.Floor(after/60000) + 1
	minute := math.Floor(until / 60000)
	if minute-first+1 > maxBackoffMinutes {
		return true, nil
	}
	for minute >= first {
		at := time.UnixMilli(int64(minute) * 60000).UTC()
		if !months[int64(at.Month())] || !days[int64(at.Day())] {
			minute = math.Floor(minute/1440)*1440 - 1
			continue
		}
		if !hours[int64(at.Hour())] {
			minute = math.Floor(minute/60)*60 - 1
			continue
		}
		if minutes[int64(at.Minute())] {
			return true, nil
		}
		minute--
	}
	return false, nil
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

// backoffNumber is a JSON number as a JavaScript number (NaN otherwise).
func backoffNumber(value any) float64 {
	number, ok := value.(json.Number)
	if !ok {
		return math.NaN()
	}
	parsed, err := strconv.ParseFloat(number.String(), 64)
	if err != nil {
		return math.NaN()
	}
	return parsed
}

// producerBackoff decides whether this scheduled producer run produces. Manual
// and delivery runs are never gated; any error reading the queue or run history
// fails open.
func producerBackoff(ctx context.Context, runtime *runtime, config backoffConfig) backoffDecision {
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

func producerBackoffDecision(ctx context.Context, runtime *runtime, config backoffConfig) (backoffDecision, error) {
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
	if _, err := restjson(ctx, client, http.MethodGet, base+"/runs/"+url.PathEscape(contextRunID(runtime)), nil, &run); err != nil {
		return backoffDecision{}, err
	}
	created, hasCreated := run["created_at"]
	workflowID, hasWorkflow := run["workflow_id"]
	query := url.Values{"event": {"schedule"}, "created": {"<=" + jsStringValue(created, hasCreated)}, "per_page": {"10"}}
	listing := object{}
	if _, err := restjson(ctx, client, http.MethodGet, base+"/workflows/"+url.PathEscape(jsStringValue(workflowID, hasWorkflow))+"/runs?"+query.Encode(), nil, &listing); err != nil {
		return backoffDecision{}, err
	}
	runs, ok := listing["workflow_runs"].([]any)
	if !ok {
		//nolint:staticcheck // ST1005: message is byte-identical to the former JavaScript TypeError, pinned by goldens.
		return backoffDecision{}, errors.New("Cannot read properties of undefined (reading 'find')")
	}
	var previous object
	for _, candidate := range runs {
		entry, _ := candidate.(object)
		if backoffNumber(entry["id"]) < backoffNumber(run["id"]) {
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
	previousID := jsStringValue(previous["id"], has(previous, "id"))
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
			content = denialTemplateKey.ReplaceAllStringFunc(string(template), func(match string) string {
				if value, ok := values[match[1:len(match)-1]]; ok {
					return value
				}
				return match
			})
		}
	}
	if content == "" {
		content = "> [!NOTE]\n> **Workflow Activation Skipped**\n\n> " + reason + "\n\n**Remediation:** " + remediation + "\n\n---\n_See the `pre_activation` job log for full details._"
	}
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
