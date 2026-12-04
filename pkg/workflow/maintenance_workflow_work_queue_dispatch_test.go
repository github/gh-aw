//go:build !integration

package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func TestMaintenanceWorkQueueDispatchJobs(t *testing.T) {
	generated, err := buildMaintenanceWorkflowYAML(context.Background(), buildMaintenanceWorkflowYAMLOptions{
		cronSchedule: "37 0 * * *", scheduleDesc: "Daily", runsOnValue: "ubuntu-slim",
		actionMode: ActionModeDev, version: "dev", defaultBranch: "main",
		hasWorkQueue: true, workQueuePolicy: `{"version":5}`,
		workQueueDispatchers: []workQueueDispatcher{
			{pool: "reports", parallel: 2, retry: 4, frequency: "every 10m", cron: "3/10 * * * *"},
			{pool: "reports-next", parallel: 1, retry: 2, frequency: "every 10m", cron: "3/10 * * * *"},
			{pool: "nightly", parallel: 8, retry: 2, frequency: "daily", cron: "41 4 * * *"},
			{pool: "smoke", parallel: 1, retry: 3, frequency: "every 10m", cron: "3/10 * * * *"},
		},
	})
	require.NoError(t, err)

	var doc struct {
		On struct {
			Schedule []struct {
				Cron string `yaml:"cron"`
			} `yaml:"schedule"`
		} `yaml:"on"`
		Concurrency struct {
			Group string `yaml:"group"`
		} `yaml:"concurrency"`
		Jobs map[string]struct {
			If          string            `yaml:"if"`
			Needs       string            `yaml:"needs"`
			Permissions map[string]string `yaml:"permissions"`
			Steps       []struct {
				Env  map[string]string `yaml:"env"`
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(generated), &doc))
	crons := make([]string, 0, len(doc.On.Schedule))
	for _, entry := range doc.On.Schedule {
		crons = append(crons, entry.Cron)
	}
	require.Equal(t, []string{"37 0 * * *", "3/10 * * * *", "41 4 * * *"}, crons)
	require.Contains(t, generated, `- cron: "3/10 * * * *"  # Work queue dispatcher: every 10m (pools: reports, reports-next, smoke)`)

	for pool, cron := range map[string]string{"reports": "3/10 * * * *", "smoke": "3/10 * * * *", "nightly": "41 4 * * *"} {
		job, ok := doc.Jobs["work_queue_dispatch_"+pool]
		require.True(t, ok, "missing dispatcher job for %s", pool)
		require.Contains(t, job.If, "github.event.schedule == '"+cron+"'")
		if pool == "smoke" {
			require.Equal(t, "work_queue_dispatch_reports_next", job.Needs)
			require.Contains(t, job.If, "!cancelled()")
		} else {
			require.Empty(t, job.Needs)
		}
		require.Equal(t, map[string]string{"actions": "write", "contents": "write", "issues": "read", "pull-requests": "read"}, job.Permissions)
		step := job.Steps[len(job.Steps)-1]
		require.Contains(t, step.With["script"], "workqueue.cjs")
		require.Contains(t, step.Env, "GH_AW_WORK_QUEUE_DISPATCHER")
		require.Contains(t, step.Env, "GH_AW_WORK_QUEUE_POLICY")
	}
	require.Empty(t, doc.Jobs["work_queue_dispatch_reports"].Needs)
	require.NotContains(t, doc.Jobs["work_queue_dispatch_reports"].If, "always()")
	require.Equal(t, "work_queue_dispatch_reports_next", doc.Jobs["work_queue_dispatch_smoke"].Needs)
	require.Contains(t, doc.Jobs["work_queue_dispatch_smoke"].If, "!cancelled() && (")
	require.Empty(t, doc.Jobs["work_queue_dispatch_nightly"].Needs)
	require.NotContains(t, doc.Jobs["work_queue_dispatch_nightly"].If, "always()")
	require.Equal(t, "work_queue_dispatch_reports", doc.Jobs["work_queue_dispatch_reports_next"].Needs)
	require.Contains(t, doc.Jobs["work_queue_dispatch_reports_next"].If, "!cancelled() && (")
	require.Contains(t, doc.Jobs["work_queue_dispatch_reports_next"].If, "github.event.schedule == '3/10 * * * *'")
	require.JSONEq(t, `{"pool":"reports-next","parallel":1,"retry":2,"frequency":"every 10m"}`, doc.Jobs["work_queue_dispatch_reports_next"].Steps[len(doc.Jobs["work_queue_dispatch_reports_next"].Steps)-1].Env["GH_AW_WORK_QUEUE_DISPATCHER"])
	require.JSONEq(t, `{"pool":"reports","parallel":2,"retry":4,"frequency":"every 10m"}`, doc.Jobs["work_queue_dispatch_reports"].Steps[len(doc.Jobs["work_queue_dispatch_reports"].Steps)-1].Env["GH_AW_WORK_QUEUE_DISPATCHER"])
	require.Contains(t, doc.Jobs["work_queue_compaction"].If, "github.event.schedule == '37 0 * * *'")
	require.Contains(t, doc.Concurrency.Group, "format('-work-queue-dispatch-{0}', github.event.schedule)")
}

func TestMaintenanceWorkQueueDispatchIssuesPermission(t *testing.T) {
	for _, mirroring := range []bool{false, true} {
		generated, err := buildMaintenanceWorkflowYAML(context.Background(), buildMaintenanceWorkflowYAMLOptions{
			cronSchedule: "37 0 * * *", scheduleDesc: "Daily", runsOnValue: "ubuntu-slim",
			actionMode: ActionModeDev, version: "dev", defaultBranch: "main",
			hasWorkQueue: true, workQueuePolicy: `{"version":5}`, workQueueIssues: mirroring,
			workQueueDispatchers: []workQueueDispatcher{{pool: "reports", parallel: 1, retry: 3, frequency: "every 10m", cron: "3/10 * * * *"}},
		})
		require.NoError(t, err)
		var doc struct {
			Jobs map[string]struct {
				Permissions map[string]string `yaml:"permissions"`
			} `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(generated), &doc))
		want := "read"
		if mirroring {
			want = "write"
		}
		require.Equal(t, want, doc.Jobs["work_queue_dispatch_reports"].Permissions["issues"], "Issue mirroring %v", mirroring)
	}
}

func generateWorkQueueMaintenance(t *testing.T, workQueue string, policy *WorkQueuePolicyConfig) string {
	t.Helper()
	directory := t.TempDir()
	data := &WorkflowData{Name: "worker", WorkflowID: "worker", Tools: map[string]any{"work-queue": map[string]any{"worker": true}}, WorkQueuePolicy: policy}
	require.NoError(t, GenerateMaintenanceWorkflow(context.Background(), GenerateMaintenanceWorkflowOptions{
		WorkflowDataList: []*WorkflowData{data},
		WorkflowDir:      directory,
		Version:          "v1.0.0",
		ActionMode:       ActionModeRelease,
		RepoConfig:       &RepoConfig{WorkQueue: json.RawMessage(workQueue)},
	}))
	content, err := os.ReadFile(filepath.Join(directory, "agentics-maintenance.yml"))
	require.NoError(t, err)
	return string(content)
}

func TestMaintenanceWorkQueueDispatchGeneratedFromRepoConfig(t *testing.T) {
	workQueue := `{"pools":{"reports":{"concurrency":2,"retry":{"max_attempts":4},"frequency":"every 5m"},"nightly":{"frequency":"daily"}}}`
	policy := &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`}
	content := generateWorkQueueMaintenance(t, workQueue, policy)
	match := regexp.MustCompile(`cron: "([0134]/5 \* \* \* \*)"  # Work queue dispatcher: every 5m \(pools: reports\)`).FindStringSubmatch(content)
	require.NotNil(t, match, "5m dispatcher cron must avoid the maintenance minute 37")
	require.Contains(t, content, "github.event.schedule == '"+match[1]+"'")
	require.Contains(t, content, `GH_AW_WORK_QUEUE_DISPATCHER: "{\"pool\":\"reports\",\"parallel\":2,\"retry\":4,\"frequency\":\"every 5m\"}"`)
	daily := regexp.MustCompile(`cron: "(\d+ \d+ \* \* \*)"  # Work queue dispatcher: daily \(pools: nightly\)`).FindStringSubmatch(content)
	require.NotNil(t, daily, "daily frequency must scatter to a daily cron")
	require.Contains(t, content, "github.event.schedule == '"+daily[1]+"'")
	require.Contains(t, content, `# Work queue dispatcher: every 1h (pools: default)`, "the implicit default pool dispatches hourly")
	require.Equal(t, content, generateWorkQueueMaintenance(t, workQueue, policy), "scattering must be deterministic")
}

func TestMaintenanceWorkQueueDispatchCronCoincidence(t *testing.T) {
	cases := []struct {
		a, b     string
		coincide bool
	}{
		{"1/5 * * * *", "37 */2 * * *", false},
		{"2/5 * * * *", "37 0 * * *", true},
		{"7 */3 * * *", "7 */2 * * *", true},
		{"7 */3 * * *", "8 */2 * * *", false},
		{"20 4 */2 * *", "20 4 * * 3", true},
		{"20 4 * * 1", "20 4 * * 3", false},
		{"0,30 9-17 * * 1-5", "30 12 * * 3", true},
		{"0,30 9-17 * * 1-5", "30 12 * * 6", false},
		{"0 9 * * 7", "0 9 * * 0", true},
		{"0 9 1 * 1", "0 9 * * 3", true},
		{"1/" + strconv.Itoa(int(^uint(0)>>1)) + " * * * *", "1 * * * *", true},
		{"1/" + strconv.Itoa(int(^uint(0)>>1)) + " * * * *", "2 * * * *", false},
	}
	for _, tc := range cases {
		a, err := cronMasks(tc.a)
		require.NoError(t, err, tc.a)
		b, err := cronMasks(tc.b)
		require.NoError(t, err, tc.b)
		require.Equal(t, tc.coincide, cronMasksCoincide(a, b), "%s vs %s", tc.a, tc.b)
	}
	for _, cron := range []string{"0 9 * * MON", "60 * * * *", "5-1 * * * *", "0 0 * *"} {
		_, err := cronMasks(cron)
		require.Error(t, err, cron)
	}
}

// cronFieldMatches supports comma lists of "*", "N", and "N-M", each optionally
// stepped with "/S". first and last are the field's value range.
func cronFieldMatches(t *testing.T, field string, value, first, last int) bool {
	t.Helper()
	for item := range strings.SplitSeq(field, ",") {
		span, stepText, stepped := strings.Cut(item, "/")
		step := 1
		if stepped {
			var err error
			step, err = strconv.Atoi(stepText)
			require.NoError(t, err, field)
		}
		low, high := first, last
		if span != "*" {
			startText, endText, ranged := strings.Cut(span, "-")
			var err error
			low, err = strconv.Atoi(startText)
			require.NoError(t, err, field)
			high = low
			if ranged {
				high, err = strconv.Atoi(endText)
				require.NoError(t, err, field)
			} else if stepped {
				high = last
			}
		}
		if value >= low && value <= high && (value-low)%step == 0 {
			return true
		}
	}
	return false
}

// cronCalendar evaluates a cron independently of cronMasks: which minutes of a day it
// matches, and which of the 400 days from 2027-01-01 UTC it matches.
type cronCalendar struct {
	time [1440]bool
	day  [400]bool
}

func newCronCalendar(t *testing.T, cron string) cronCalendar {
	t.Helper()
	fields := strings.Fields(cron)
	require.Len(t, fields, 5, cron)
	var calendar cronCalendar
	for minute := range calendar.time {
		calendar.time[minute] = cronFieldMatches(t, fields[0], minute%60, 0, 59) && cronFieldMatches(t, fields[1], minute/60, 0, 23)
	}
	start := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	for offset := range calendar.day {
		date := start.AddDate(0, 0, offset)
		calendar.day[offset] = cronFieldMatches(t, fields[2], date.Day(), 1, 31) && cronFieldMatches(t, fields[3], int(date.Month()), 1, 12) && cronFieldMatches(t, fields[4], int(date.Weekday()), 0, 6)
	}
	return calendar
}

func (c cronCalendar) coincides(other cronCalendar) bool {
	sameTime, sameDay := false, false
	for minute := range c.time {
		sameTime = sameTime || (c.time[minute] && other.time[minute])
	}
	for day := range c.day {
		sameDay = sameDay || (c.day[day] && other.day[day])
	}
	return sameTime && sameDay
}

// dispatchFrequencies covers every fuzzy schedule shape plus fixed crons that avoid the
// maintenance minute 37.
var dispatchFrequencies = []string{
	"every 5m", "every 10m", "every 15m", "every 20m", "every 30m",
	"hourly", "every 2h", "every 3h", "every 6h", "every 12h",
	"daily", "daily on weekdays", "daily around 9:00", "daily around 9:00 utc+9", "daily between 9:00 and 17:00",
	"weekly", "weekly on monday", "weekly on friday around 17:00", "every 2d", "every 2w", "every 1mo", "every 2mo",
	"0 */3 * * *", "30 6 * * 1-5",
}

func TestMaintenanceWorkQueueDispatchSchedulesNeverCoincide(t *testing.T) {
	scatteredFiveMinutes := map[string]bool{}
	for i := range 25 {
		seed := fmt.Sprintf("owner/repo-%d/agentics-maintenance/work-queue-dispatch", i)
		for _, maintenance := range []string{"37 */2 * * *", "37 */6 * * *", "37 */12 * * *", "37 0 * * *"} {
			dispatchers := make([]workQueueDispatcher, 0, len(dispatchFrequencies))
			for index, frequency := range dispatchFrequencies {
				dispatchers = append(dispatchers, workQueueDispatcher{pool: fmt.Sprintf("p%02d", index), frequency: frequency})
			}
			require.NoError(t, scheduleWorkQueueDispatchers(dispatchers, seed, maintenance), seed)

			crons := map[string]bool{maintenance: true}
			for _, dispatcher := range dispatchers {
				require.NotEmpty(t, dispatcher.cron, dispatcher.frequency)
				require.False(t, crons[dispatcher.cron], "%s: %q reuses another schedule's cron %q", seed, dispatcher.frequency, dispatcher.cron)
				crons[dispatcher.cron] = true
			}
			require.Equal(t, "0 */3 * * *", dispatchers[len(dispatchers)-2].cron, "a cron frequency is used as written")
			scatteredFiveMinutes[dispatchers[0].cron] = true

			calendars := map[string]cronCalendar{}
			for cron := range crons {
				calendars[cron] = newCronCalendar(t, cron)
			}
			for a, calendarA := range calendars {
				for b, calendarB := range calendars {
					if a < b {
						require.False(t, calendarA.coincides(calendarB), "%s with maintenance %s: %q and %q fire in the same minute", seed, maintenance, a, b)
					}
				}
			}
		}
	}
	require.GreaterOrEqual(t, len(scatteredFiveMinutes), 2, "the every 5m cron must vary with the seed")
}

func TestMaintenanceWorkQueueDispatchSharedAndConflictingSchedules(t *testing.T) {
	const seed = "owner/repo/agentics-maintenance/work-queue-dispatch"
	dispatchers := []workQueueDispatcher{
		{pool: "a", frequency: "daily"},
		{pool: "b", frequency: "daily"},
		{pool: "c", frequency: "0 * * * *"},
		{pool: "d", frequency: "0 * * * *"},
	}
	require.NoError(t, scheduleWorkQueueDispatchers(dispatchers, seed, "37 0 * * *"))
	require.Equal(t, dispatchers[0].cron, dispatchers[1].cron)
	require.Equal(t, "0 * * * *", dispatchers[2].cron)
	require.Equal(t, "0 * * * *", dispatchers[3].cron)

	for _, frequencies := range [][]string{{"37 * * * *"}, {"0 * * * *", "0 */2 * * *"}} {
		var conflicting []workQueueDispatcher
		for index, frequency := range frequencies {
			conflicting = append(conflicting, workQueueDispatcher{pool: fmt.Sprintf("p%d", index), frequency: frequency})
		}
		err := scheduleWorkQueueDispatchers(conflicting, seed, "37 0 * * *")
		require.Error(t, err, frequencies)
		require.Contains(t, err.Error(), "fires in the same minute as another schedule", frequencies)
	}
}

func TestMaintenanceWorkQueueDispatchConstrainedSchedulesFirst(t *testing.T) {
	const seed = "owner/repo-13/agentics-maintenance/work-queue-dispatch"
	const maintenance = "37 0 * * *"
	frequencies := []string{"daily", "hourly", "every 2h", "every 3h", "every 5m", "every 5m"}
	poolNames := []string{"a", "b", "c", "d", "z", "zz"}
	var expected map[string]string
	for _, order := range [][]int{{0, 1, 2, 3, 4, 5}, {5, 4, 3, 2, 1, 0}, {2, 0, 4, 1, 5, 3}} {
		dispatchers := make([]workQueueDispatcher, len(order))
		for index, frequencyIndex := range order {
			// Renaming pools changes their alphabetical order without changing schedules.
			dispatchers[index] = workQueueDispatcher{pool: poolNames[index], frequency: frequencies[frequencyIndex]}
		}
		require.NoError(t, scheduleWorkQueueDispatchers(dispatchers, seed, maintenance))
		crons := make(map[string]string, len(frequencies))
		for _, dispatcher := range dispatchers {
			require.NotEmpty(t, dispatcher.cron)
			if shared, ok := crons[dispatcher.frequency]; ok {
				require.Equal(t, shared, dispatcher.cron, "identical frequencies must share exactly one cron")
			}
			crons[dispatcher.frequency] = dispatcher.cron
		}
		if expected == nil {
			expected = crons
		} else {
			require.Equal(t, expected, crons, "pool names and input order must not affect placement")
		}
		calendars := map[string]cronCalendar{maintenance: newCronCalendar(t, maintenance)}
		for frequency, cron := range crons {
			calendar := newCronCalendar(t, cron)
			for other, occupied := range calendars {
				require.False(t, calendar.coincides(occupied), "%s overlaps %s", frequency, other)
			}
			calendars[cron] = calendar
		}
	}
}

func TestMaintenanceWorkQueueDispatchDefaultsToHourly(t *testing.T) {
	content := generateWorkQueueMaintenance(t, `{"pools":{"reports":{"concurrency":2}}}`, &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`})
	require.Contains(t, content, `# Work queue dispatcher: every 1h (pools: default, reports)`)
	require.Contains(t, content, `GH_AW_WORK_QUEUE_DISPATCHER: "{\"pool\":\"reports\",\"parallel\":2,\"retry\":1,\"frequency\":\"every 1h\"}"`)
	require.Contains(t, content, `GH_AW_WORK_QUEUE_DISPATCHER: "{\"pool\":\"default\",\"parallel\":1,\"retry\":1,\"frequency\":\"every 1h\"}"`)
}

func TestMaintenanceWorkQueueDispatchRequiresCompiledPolicy(t *testing.T) {
	content := generateWorkQueueMaintenance(t, `{"pools":{"reports":{"frequency":"every 10m"}}}`, nil)
	require.NotContains(t, content, "work_queue_dispatch_")
}

func TestMaintenanceWorkQueueDispatchRepoConfigValidation(t *testing.T) {
	for frequency, valid := range map[string]bool{"every 10m": true, "daily": true, "10m": false} {
		dir := t.TempDir()
		writeAWJSON(t, dir, `{"work_queue":{"pools":{"reports":{"frequency":"`+frequency+`"}}}}`)
		_, err := LoadRepoConfig(dir)
		if valid {
			require.NoError(t, err, frequency)
		} else {
			require.Error(t, err, frequency)
			require.Contains(t, err.Error(), "frequency", "error should name frequency")
		}
	}
}

func TestMaintenanceWorkQueueProjectTokenOnlyForProjectPools(t *testing.T) {
	const token = "GH_AW_PROJECT_GITHUB_TOKEN: ${{ secrets.GH_AW_PROJECT_GITHUB_TOKEN }}"
	opts := buildMaintenanceWorkflowYAMLOptions{runsOnValue: "ubuntu-latest", workQueuePolicy: `{"version":5}`, workQueueDispatchers: []workQueueDispatcher{
		{pool: "board", parallel: 1, retry: 1, frequency: "hourly", cron: "1 * * * *", project: true},
		{pool: "plain", parallel: 1, retry: 1, frequency: "hourly", cron: "2 * * * *"},
	}}
	jobs, err := buildMaintenanceWorkQueueDispatchJobs(opts, "./actions/setup")
	require.NoError(t, err)
	board, plain, found := strings.Cut(jobs, "work_queue_dispatch_plain:")
	require.True(t, found)
	require.Equal(t, 1, strings.Count(board, token))
	require.NotContains(t, plain, "GH_AW_PROJECT_GITHUB_TOKEN")
	require.Contains(t, buildMaintenanceWorkQueueCompactionJobs(opts, "./actions/setup"), token)

	opts.workQueueDispatchers = opts.workQueueDispatchers[1:]
	require.NotContains(t, buildMaintenanceWorkQueueCompactionJobs(opts, "./actions/setup"), "GH_AW_PROJECT_GITHUB_TOKEN")
}

func TestCollectWorkQueueDispatchersProjectMode(t *testing.T) {
	content := generateWorkQueueMaintenance(t, `{"mode":"project","pools":{"plain":{"mode":"issue"}}}`, &WorkQueuePolicyConfig{PolicyJSON: `{"version":5}`})
	_, plain, found := strings.Cut(content, "work_queue_dispatch_plain:")
	require.True(t, found)
	plainJob, _, _ := strings.Cut(plain, "\n  work_queue_")
	require.NotContains(t, plainJob, "GH_AW_PROJECT_GITHUB_TOKEN")
	_, defaultJob, found := strings.Cut(content, "work_queue_dispatch_default:")
	require.True(t, found)
	defaultJob, _, _ = strings.Cut(defaultJob, "\n  work_queue_")
	require.Contains(t, defaultJob, "GH_AW_PROJECT_GITHUB_TOKEN: ${{ secrets.GH_AW_PROJECT_GITHUB_TOKEN }}")
}
