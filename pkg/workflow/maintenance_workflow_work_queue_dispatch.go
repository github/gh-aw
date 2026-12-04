package workflow

import (
	stdcmp "cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workqueue"
)

const (
	// workQueueDispatchScheduleIdentifier seeds dispatcher scattering. It carries no pool
	// name so pools with the same frequency share one schedule entry per repository.
	workQueueDispatchScheduleIdentifier = "agentics-maintenance/work-queue-dispatch"
	// workQueueDispatchScatterAttempts bounds the salted re-scatters tried per fuzzy schedule.
	workQueueDispatchScatterAttempts = 256
)

// workQueueDispatcher is one generated agentics-maintenance job that claims and
// launches the Work of a pool on its own cron.
type workQueueDispatcher struct {
	pool            string
	parallel, retry int
	frequency       string // schedule expression from aw.json: fuzzy schedule or cron
	cron            string // set by scheduleWorkQueueDispatchers
	project         bool   // the pool projects Work onto a Projects v2 board
}

// collectWorkQueueDispatchers returns one dispatcher per work-queue pool, including the
// implicit "default" pool, in pool-name order. Pools without frequency use
// workqueue.DefaultFrequency. Without a compiled worker policy there is nothing to
// dispatch. Crons are assigned later by scheduleWorkQueueDispatchers.
func collectWorkQueueDispatchers(repoConfig *RepoConfig, policy string) ([]workQueueDispatcher, error) {
	if policy == "" {
		return nil, nil
	}
	var raw []byte
	if repoConfig != nil {
		raw = repoConfig.WorkQueue
	}
	settings, err := workqueue.ParseSettings(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", RepoConfigFileName, err)
	}
	pools := settings.ResolvedPools()
	dispatchers := make([]workQueueDispatcher, 0, len(pools))
	for _, name := range slices.Sorted(maps.Keys(pools)) {
		pool := pools[name]
		dispatchers = append(dispatchers, workQueueDispatcher{pool: name, parallel: pool.Concurrency, retry: pool.Retry.MaxAttempts, frequency: pool.Frequency, project: pool.Mode == workqueue.ModeProject})
	}
	return dispatchers, nil
}

// cronFieldMask returns the values in low..high a cron field matches, as bits: a
// comma-separated list of "*", "N", or "N-M", each optionally stepped with "/S".
func cronFieldMask(field string, low, high int) (uint64, error) {
	invalid := fmt.Errorf("unsupported cron field %q", field)
	var mask uint64
	for item := range strings.SplitSeq(field, ",") {
		span, stepText, stepped := strings.Cut(item, "/")
		step := 1
		if stepped {
			parsed, err := strconv.Atoi(stepText)
			if err != nil || parsed < 1 {
				return 0, invalid
			}
			step = parsed
		}
		first, last := low, high
		if span != "*" {
			startText, endText, ranged := strings.Cut(span, "-")
			start, err := strconv.Atoi(startText)
			if err != nil {
				return 0, invalid
			}
			first, last = start, start
			if ranged {
				if last, err = strconv.Atoi(endText); err != nil {
					return 0, invalid
				}
			} else if stepped {
				last = high
			}
		}
		if first < low || last > high || first > last {
			return 0, invalid
		}
		for value := first; value <= last; {
			mask |= 1 << value
			if step > last-value {
				break
			}
			value += step
		}
	}
	return mask, nil
}

// cronMasks returns the minute, hour, day-of-month, month, and day-of-week masks of cron.
func cronMasks(cron string) ([5]uint64, error) {
	var masks [5]uint64
	fields := strings.Fields(cron)
	if len(fields) != 5 {
		return masks, fmt.Errorf("unsupported cron expression %q", cron)
	}
	ranges := [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	for index, field := range fields {
		mask, err := cronFieldMask(field, ranges[index][0], ranges[index][1])
		if err != nil {
			return masks, err
		}
		masks[index] = mask
	}
	// Day of week 7 is Sunday.
	masks[4] = masks[4]&0x7f | masks[4]>>7
	// Cron fires on either day field when both are restricted; widening both to every
	// day keeps the coincidence check conservative.
	if fields[2] != "*" && fields[4] != "*" {
		masks[2], masks[4] = 0xfffffffe, 0x7f
	}
	return masks, nil
}

// cronMasksCoincide reports whether two crons can fire in the same minute.
func cronMasksCoincide(a, b [5]uint64) bool {
	for index := range a {
		if a[index]&b[index] == 0 {
			return false
		}
	}
	return true
}

// placeWorkQueueDispatchCron returns the cron for schedule, a ParseSchedule result, that
// coincides with no occupied cron: a fixed cron as is, a fuzzy schedule scattered from
// seed and re-scattered with a salted seed until it fits.
func placeWorkQueueDispatchCron(schedule, seed string, occupied [][5]uint64) (string, [5]uint64, error) {
	fuzzy := parser.IsFuzzyCron(schedule)
	attempts := 1
	if fuzzy {
		attempts = workQueueDispatchScatterAttempts
	}
	for attempt := range attempts {
		cron := schedule
		if fuzzy {
			attemptSeed := seed
			if attempt > 0 {
				attemptSeed += "#" + strconv.Itoa(attempt)
			}
			var err error
			if cron, err = parser.ScatterSchedule(schedule, attemptSeed); err != nil {
				return "", [5]uint64{}, err
			}
		}
		masks, err := cronMasks(cron)
		if err != nil {
			return "", [5]uint64{}, err
		}
		if !slices.ContainsFunc(occupied, func(other [5]uint64) bool { return cronMasksCoincide(masks, other) }) {
			return cron, masks, nil
		}
	}
	if fuzzy {
		return "", [5]uint64{}, errors.New("no scattered time avoids the other schedules in agentics-maintenance.yml; choose a different frequency")
	}
	return "", [5]uint64{}, errors.New("fires in the same minute as another schedule in agentics-maintenance.yml; choose a different frequency")
}

// scheduleWorkQueueDispatchers assigns every dispatcher a cron that never fires in the
// same minute as another distinct schedule entry of agentics-maintenance.yml, since jobs
// key on github.event.schedule. Frequencies that parse to the same schedule share one
// cron. Fixed crons are placed first, then fuzzy schedules in decreasing matching
// time density so frequent schedules are placed before schedules with room to move.
func scheduleWorkQueueDispatchers(dispatchers []workQueueDispatcher, seed, maintenanceCron string) error {
	if len(dispatchers) == 0 {
		return nil
	}
	maintenanceMasks, err := cronMasks(maintenanceCron)
	if err != nil {
		return err
	}
	occupied := [][5]uint64{maintenanceMasks}
	type candidate struct {
		index    int
		schedule string
		fuzzy    bool
		density  int
	}
	candidates := make([]candidate, len(dispatchers))
	for index, dispatcher := range dispatchers {
		schedule, _, err := parser.ParseSchedule(dispatcher.frequency)
		if err != nil {
			return fmt.Errorf("work_queue.pools.%s.frequency: %w", dispatcher.pool, err)
		}
		cron := schedule
		if parser.IsFuzzyCron(schedule) {
			if cron, err = parser.ScatterSchedule(schedule, seed); err != nil {
				return fmt.Errorf("work_queue.pools.%s.frequency: %w", dispatcher.pool, err)
			}
		}
		masks, err := cronMasks(cron)
		if err != nil {
			return fmt.Errorf("work_queue.pools.%s.frequency: %w", dispatcher.pool, err)
		}
		density := 1
		for _, mask := range masks {
			density *= bits.OnesCount64(mask)
		}
		candidates[index] = candidate{index, schedule, parser.IsFuzzyCron(schedule), density}
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if a.fuzzy != b.fuzzy {
			if a.fuzzy {
				return 1
			}
			return -1
		}
		if order := stdcmp.Compare(b.density, a.density); order != 0 {
			return order
		}
		return strings.Compare(a.schedule, b.schedule)
	})
	placed := map[string]string{} // ParseSchedule result -> cron
	for _, candidate := range candidates {
		dispatcher, schedule := &dispatchers[candidate.index], candidate.schedule
		if cron, ok := placed[schedule]; ok {
			dispatcher.cron = cron
			continue
		}
		cron, masks, err := placeWorkQueueDispatchCron(schedule, seed, occupied)
		if err != nil {
			return fmt.Errorf("work_queue.pools.%s.frequency %q: %w", dispatcher.pool, dispatcher.frequency, err)
		}
		placed[schedule] = cron
		occupied = append(occupied, masks)
		dispatcher.cron = cron
	}
	return nil
}

// scheduledCondition restricts a schedule-gated maintenance job to the maintenance
// cron once dispatcher crons share the workflow's schedule trigger.
func (opts buildMaintenanceWorkflowYAMLOptions) scheduledCondition(condition ConditionNode) ConditionNode {
	if len(opts.workQueueDispatchers) == 0 {
		return condition
	}
	return BuildAnd(condition, BuildOr(
		BuildNotEquals(BuildPropertyAccess("github.event_name"), BuildStringLiteral("schedule")),
		BuildEquals(BuildPropertyAccess("github.event.schedule"), BuildStringLiteral(opts.cronSchedule)),
	))
}

// buildMaintenanceWorkQueueDispatchScheduleYAML emits one schedule entry per distinct
// dispatcher cron, in pool-name order of its first pool.
func buildMaintenanceWorkQueueDispatchScheduleYAML(dispatchers []workQueueDispatcher) string {
	pools := map[string][]string{}
	var schedules []workQueueDispatcher
	for _, dispatcher := range dispatchers {
		if _, seen := pools[dispatcher.cron]; !seen {
			schedules = append(schedules, dispatcher)
		}
		pools[dispatcher.cron] = append(pools[dispatcher.cron], dispatcher.pool)
	}
	var b strings.Builder
	for _, schedule := range schedules {
		b.WriteString(`    - cron: "` + schedule.cron + `"  # Work queue dispatcher: ` + schedule.frequency + ` (pools: ` + strings.Join(pools[schedule.cron], ", ") + ")\n")
	}
	return b.String()
}

// buildMaintenanceWorkQueueDispatchJobs emits one job per dispatcher. Each runs only
// on its own cron, launches workers and, with Issue mirroring, refreshes the task cards and boards.
func buildMaintenanceWorkQueueDispatchJobs(opts buildMaintenanceWorkflowYAMLOptions, setupActionRef string) (string, error) {
	var b strings.Builder
	previousByCron := make(map[string]string)
	for _, dispatcher := range opts.workQueueDispatchers {
		config, err := json.Marshal(struct {
			Pool      string `json:"pool"`
			Parallel  int    `json:"parallel"`
			Retry     int    `json:"retry"`
			Frequency string `json:"frequency"`
		}{dispatcher.pool, dispatcher.parallel, dispatcher.retry, dispatcher.frequency})
		if err != nil {
			return "", fmt.Errorf("work queue dispatcher %s: %w", dispatcher.pool, err)
		}
		condition := BuildAnd(buildNotForkCondition(), BuildAnd(
			BuildEventTypeEquals("schedule"),
			BuildEquals(BuildPropertyAccess("github.event.schedule"), BuildStringLiteral(dispatcher.cron)),
		))
		jobID := "work_queue_dispatch_" + strings.ReplaceAll(dispatcher.pool, "-", "_")
		previousJob := previousByCron[dispatcher.cron]
		b.WriteString("\n  " + jobID + ":\n")
		if previousJob != "" {
			b.WriteString("    needs: " + previousJob + "\n")
		}
		b.WriteString("    name: Dispatch work queue pool " + dispatcher.pool + "\n")
		if previousJob != "" {
			b.WriteString("    if: ${{ !cancelled() && (" + RenderCondition(condition) + ") }}\n")
		} else {
			b.WriteString("    if: ${{ " + RenderCondition(condition) + " }}\n")
		}
		b.WriteString("    runs-on: " + opts.runsOnValue + "\n")
		issuesPermission := "read"
		if opts.workQueueIssues {
			issuesPermission = "write"
		}
		b.WriteString(`    # Launching workers needs actions: write, the queue ledger contents: write; dependency refresh reads Issues
    # and pull requests, and Issue mirroring rewrites task cards and boards (issues: write).
    permissions:
      actions: write
      contents: write
      issues: ` + issuesPermission + `
      pull-requests: read
    steps:
`)
		writeMaintenanceConditionalActionsCheckoutStep(&b, opts)
		writeMaintenanceSetupScriptsStep(&b, setupActionRef)
		b.WriteString(`      - name: Dispatch work queue pool ` + dispatcher.pool + `
        uses: ` + getCachedActionPinFromResolver("actions/github-script", opts.resolver) + `
        env:
          GH_AW_JOB_CHECK_RUN_ID: ${{ job.check_run_id }}
          GH_AW_WORKFLOW_ID: "agentics-maintenance"
`)
		for _, line := range workQueuePolicyJSONEnvironment(opts.workQueuePolicy) {
			b.WriteString(line)
		}
		if dispatcher.project {
			b.WriteString("          GH_AW_PROJECT_GITHUB_TOKEN: " + getEffectiveProjectGitHubToken("") + "\n")
		}
		b.WriteString(`          GH_AW_WORK_QUEUE_DISPATCHER: ` + fmt.Sprintf("%q", config) + `
        with:
          script: |
            const { setupGlobals } = require('${{ runner.temp }}/gh-aw/actions/setup_globals.cjs');
            setupGlobals(core, github, context, exec, io, getOctokit);
            const { main } = require('${{ runner.temp }}/gh-aw/actions/workqueue.cjs');
            await main();
`)
		previousByCron[dispatcher.cron] = jobID
	}
	return b.String(), nil
}
