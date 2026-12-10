package cli

// gh aw routing status and reset read and fence a workflow's adaptive routing
// history on memory/adaptive-routing/<workflow>, the branch the push_routing_history
// job writes (actions/setup/js/push_routing_history.cjs). They read and write the
// history's schema; applying runs is the writer's job alone.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/errorutil"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/repoutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/spf13/cobra"
)

var routingLog = logger.New("cli:routing_command")

const (
	routingStateVersion          = 3
	routingRecentRuns            = 20
	routingUnexplainedWindowSize = 50
	routingObserveOnlyNote       = "Last recorded run used legacy observe mode and did not change model selection. Set adaptive: true under model-routing to enable adaptive routing."

	RoutingVerdictWin                = "win"
	RoutingVerdictLoss               = "loss"
	RoutingVerdictExcusedEnvironment = "excused_environment"
	RoutingVerdictOtherUncounted     = "other_uncounted"
)

// routingHistoryState is state.json, version 3 (also read for legacy v2 detection). Fields keep the history's order.
type routingHistoryState struct {
	V                 int                             `json:"v"`
	Workflow          string                          `json:"workflow"`
	Generation        *routingGeneration              `json:"generation"`
	ResetAfterRun     int64                           `json:"reset_after_run"`
	LastRun           int64                           `json:"last_run"`
	ReconciledThrough *int64                          `json:"reconciled_through,omitempty"`
	UnresolvedRuns    *[]int64                        `json:"unresolved_runs,omitempty"`
	Unexplained       int64                           `json:"unexplained"`
	UnexplainedWindow *routingUnexplainedWindow       `json:"unexplained_window,omitempty"`
	Scopes            map[string]*routingHistoryScope `json:"scopes"`
	Updated           *routingUpdated                 `json:"updated"`
}

// Runs tracks the newest 50 eligible first-attempt runs above reset_after_run.
// Unverified is read only to normalize legacy v3 states and is omitted on output.
type routingUnexplainedWindow struct {
	Runs       []int64 `json:"runs"`
	Charged    []int64 `json:"charged"`
	Unverified []int64 `json:"unverified,omitempty"`
}

type routingGeneration struct {
	Hash     string `json:"hash"`
	SinceRun int64  `json:"since_run"`
}

type routingUpdated struct {
	Run *string `json:"run"`
	At  string  `json:"at"`
}

type routingHistoryScope struct {
	Incumbent *string                        `json:"incumbent"`
	Seq       int64                          `json:"seq"`
	Pairs     map[string]*routingHistoryPair `json:"pairs"`
}

type routingHistoryPair struct {
	History      []json.RawMessage `json:"history"`
	Credits      *float64          `json:"credits"`
	ModelCredits *float64          `json:"model_credits"`
	Bills        int64             `json:"bills"`
	Tests        int64             `json:"tests"`
	Seen         string            `json:"seen"`
	Summary      *routingSummary   `json:"summary"`
}

type routingSummary struct {
	Runs    int64   `json:"runs"`
	Rate    float64 `json:"rate"`
	Hopeful float64 `json:"hopeful"`
	LastOK  *bool   `json:"last_ok,omitempty"`
}

// RoutingRunLine is one runs.jsonl line.
type RoutingRunLine struct {
	Run         string   `json:"run"`
	Number      int64    `json:"number"`
	Attempt     *int64   `json:"attempt,omitempty"`
	At          string   `json:"at"`
	Generation  *string  `json:"generation,omitempty"`
	Scope       *string  `json:"scope"`
	Mode        *string  `json:"mode"`
	Role        *string  `json:"role"`
	Pair        *string  `json:"pair"`
	Outcome     *string  `json:"outcome"`
	Credits     *float64 `json:"credits"`
	Counted     bool     `json:"counted"`
	Unexplained *bool    `json:"unexplained,omitempty"`
	Note        *string  `json:"note"`
	Reason      *string  `json:"reason,omitempty"`
	Capacity    *int64   `json:"capacity,omitempty"`
	Quality     *string  `json:"quality,omitempty"`
	Environment *string  `json:"environment,omitempty"`
	Errors      []string `json:"errors,omitempty"`
}

// RoutingStatus is the JSON output of gh aw routing status <workflow>.
type RoutingStatus struct {
	StateVersion          int                       `json:"state_version,omitempty"`
	Workflow              string                    `json:"workflow"`
	Branch                string                    `json:"branch"`
	Head                  string                    `json:"head"`
	Generation            *routingGeneration        `json:"generation"`
	Mode                  string                    `json:"mode"`
	LastRun               int64                     `json:"last_run"`
	ResetAfterRun         int64                     `json:"reset_after_run"`
	ReconciledThrough     *int64                    `json:"reconciled_through,omitempty"`
	UnresolvedRuns        *[]int64                  `json:"unresolved_runs,omitempty"`
	Unexplained           int64                     `json:"unexplained"`
	UnexplainedWindow     *routingUnexplainedWindow `json:"unexplained_window,omitempty"`
	UnexplainedPaused     bool                      `json:"unexplained_paused"`
	SaveCoveragePending   bool                      `json:"save_coverage_pending"`
	LatestSelectionReason string                    `json:"latest_selection_reason,omitempty"`
	Updated               *routingUpdated           `json:"updated"`
	Recommendation        *string                   `json:"recommendation"`
	Note                  string                    `json:"note"`
	NoTurnSkips           int                       `json:"no_turn_skips,omitempty"`
	NoTurnCapacities      map[string]int            `json:"no_turn_capacities,omitempty"`
	Scopes                []RoutingScopeStatus      `json:"scopes"`
	Window                *RoutingWindowStatus      `json:"window,omitempty"`
	Recent                RoutingRecentRuns         `json:"recent"`
}

// RoutingVerdictCounts holds effective verdict totals for a window or pair.
type RoutingVerdictCounts struct {
	Runs                 int      `json:"runs"`
	Counted              int      `json:"counted"`
	Wins                 int      `json:"wins"`
	Losses               int      `json:"losses"`
	EffectiveSuccessRate *float64 `json:"effective_success_rate"`
	ExcusedEnvironment   int      `json:"excused_environment"`
	OtherUncounted       int      `json:"other_uncounted"`
}

func (c *RoutingVerdictCounts) record(verdict string) {
	c.Runs++
	switch verdict {
	case RoutingVerdictWin:
		c.Wins++
		c.Counted++
	case RoutingVerdictLoss:
		c.Losses++
		c.Counted++
	case RoutingVerdictExcusedEnvironment:
		c.ExcusedEnvironment++
	default:
		c.OtherUncounted++
	}
}

func (c *RoutingVerdictCounts) finalize() {
	if c.Counted > 0 {
		rate := float64(c.Wins) / float64(c.Counted)
		c.EffectiveSuccessRate = &rate
	}
}

// RoutingWindowStatus summarizes effective verdicts for runs in the current
// generation above reset_after_run, optionally filtered by --since.
type RoutingWindowStatus struct {
	Since *string `json:"since,omitempty"`
	RoutingVerdictCounts
	Pairs   []RoutingWindowPairStatus `json:"pairs"`
	Records []RoutingWindowRun        `json:"records"`
}

// RoutingWindowPairStatus is one pair's effective verdict tally within the window.
type RoutingWindowPairStatus struct {
	Pair string `json:"pair"`
	RoutingVerdictCounts
}

// RoutingWindowRun is one run record in the status window with its effective verdict.
type RoutingWindowRun struct {
	RoutingRunLine
	EffectiveVerdict string `json:"effective_verdict"`
}

// RoutingScopeStatus is one scope's evidence.
type RoutingScopeStatus struct {
	Scope      string              `json:"scope"`
	Incumbent  *string             `json:"incumbent"`
	NextAction string              `json:"next_action,omitempty"`
	Pairs      []RoutingPairStatus `json:"pairs"`
}

// RoutingPairStatus is one pair's evidence, with its rates as of the last write.
type RoutingPairStatus struct {
	Pair         string   `json:"pair"`
	Runs         int64    `json:"runs"`
	Rate         *float64 `json:"rate"`
	Hopeful      *float64 `json:"hopeful"`
	LastOK       *bool    `json:"last_ok,omitempty"`
	Credits      *float64 `json:"credits"`
	ModelCredits *float64 `json:"model_credits"`
	Bills        int64    `json:"bills"`
	Tests        int64    `json:"tests"`
}

// RoutingRecentRuns summarizes the newest runs.jsonl lines.
type RoutingRecentRuns struct {
	Runs       int              `json:"runs"`
	Counted    int              `json:"counted"`
	NotCounted map[string]int   `json:"not_counted"`
	Lines      []RoutingRunLine `json:"lines"`
}

type routingStatusOptions struct {
	JSON  bool
	Since *time.Time
}

// RoutingHistoryListEntry is one workflow's history in gh aw routing status without a workflow.
type RoutingHistoryListEntry struct {
	Workflow     string `json:"workflow"`
	Branch       string `json:"branch"`
	StateVersion int    `json:"state_version,omitempty"`
	Scopes       int    `json:"scopes"`
	Pairs        int    `json:"pairs"`
	LastRun      int64  `json:"last_run"`
	Unexplained  int64  `json:"unexplained"`
	UpdatedAt    string `json:"updated_at"`
}

type routingFileChange struct {
	Path    string
	Content []byte
}

// routingAPI is the GitHub access the commands need.
type routingAPI interface {
	// BranchHead returns the branch's head commit, or "" when the branch does not exist.
	BranchHead(ctx context.Context, branch string) (string, error)
	// ReadFile returns a file at a commit, or os.ErrNotExist.
	ReadFile(ctx context.Context, ref, path string) ([]byte, error)
	// HistoryBranches lists the branches under memory/adaptive-routing/.
	HistoryBranches(ctx context.Context) ([]string, error)
	// LatestRunNumber returns the workflow's newest run number, or 0 without runs.
	LatestRunNumber(ctx context.Context, workflowFile string) (int64, error)
	// CommitFiles commits one or more files on the branch only while its head is still expectedHead.
	CommitFiles(ctx context.Context, branch, expectedHead string, files []routingFileChange, headline string) (string, error)
}

// NewRoutingCommand creates the routing command with its subcommands.
func NewRoutingCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "routing",
		Short: "Show or reset a workflow's adaptive routing history",
		Long: `Show or reset a workflow's adaptive routing history.

Set adaptive: true under model-routing to record eligible runs' models, efforts,
verdicts and costs on the workflow's memory/adaptive-routing/<workflow> branch.
The firewall uses that evidence to keep reliable incumbents, test promising
rivals and switch when warranted.

Available subcommands:
  - status - Show a workflow's adaptive routing evidence
  - reset  - Start a workflow's adaptive routing history afresh`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing status                  # List the routing histories in this repository
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef     # Show one workflow's evidence
  ` + string(constants.CLIExtensionPrefix) + ` routing reset pr-sous-chef      # Start that workflow's history afresh`,
	}
	cmd.AddCommand(newRoutingStatusSubcommand(), newRoutingResetSubcommand())
	return cmd
}

func newRoutingStatusSubcommand() *cobra.Command {
	var since string
	cmd := &cobra.Command{
		Use:   "status [workflow]",
		Short: "Show a workflow's adaptive routing evidence",
		Long: `Show a workflow's adaptive routing evidence.

For each scope, status shows the incumbent. For each model and effort, it shows
the runs, expected and hopeful success rates as of the last write, last outcome,
average credits, and tests. It also
counts recent runs that did not count, by reason. Without a workflow it lists
every routing history in the repository. Historical observe-mode runs are still
shown; they recorded evidence without changing model selection.

With --since <RFC3339>, status filters the structured window summary to runs in
the current generation above reset_after_run whose recorded history timestamp is
at or after the given time. Because history timestamps reflect save time,
--since is a coarse history-branch filter; callers that need strict executing-
revision isolation after a tier-only edit should still verify run revisions
separately.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing status
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --json
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --json --since 2026-12-01T00:00:00Z
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --repo owner/repo`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOutput, _ := cmd.Flags().GetBool("json")
			repo, _ := cmd.Flags().GetString("repo")
			sinceTime, err := parseRoutingSince(since, cmd.Flags().Changed("since"))
			if err != nil {
				return err
			}
			if len(args) == 0 && sinceTime != nil {
				return errors.New("--since requires a workflow argument")
			}
			api, err := newGHRoutingAPI(repo)
			if err != nil {
				return err
			}
			if len(args) > 0 {
				return runRoutingStatus(cmd.Context(), api, args[0], os.Stdout, routingStatusOptions{
					JSON:  jsonOutput,
					Since: sinceTime,
				})
			}
			return runRoutingList(cmd.Context(), api, os.Stdout, jsonOutput)
		},
	}
	addJSONFlag(cmd)
	addRepoFlag(cmd)
	cmd.Flags().StringVar(&since, "since", "", "Filter the status window to current-generation runs recorded at or after this RFC 3339 timestamp (coarse history-branch filter)")
	return cmd
}

func newRoutingResetSubcommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset <workflow>",
		Short: "Start a workflow's adaptive routing history afresh",
		Long: `Start a workflow's adaptive routing history afresh.

Reset reads the workflow's latest run number and, in one commit that lands only
if no run saved in the meantime, stops every run up to it from counting, empties
the recorded evidence and lets exploration resume. On a v3 history it keeps
runs.jsonl; on an un-upgraded v2 history it upgrades state.json to v3 and clears
the old v2 runs.jsonl in the same commit. It never deletes the branch and needs
write access to the repository.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing reset pr-sous-chef
  ` + string(constants.CLIExtensionPrefix) + ` routing reset pr-sous-chef --repo owner/repo`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, _ := cmd.Flags().GetString("repo")
			api, err := newGHRoutingAPI(repo)
			if err != nil {
				return err
			}
			return runRoutingReset(cmd.Context(), api, args[0], time.Now().UTC()) //nolint:uncheckedsliceindex // Cobra ExactArgs validates one argument.
		},
	}
	addRepoFlag(cmd)
	return cmd
}

func routingBranch(workflowID string) (string, error) {
	branch, valid := workflow.RoutingHistoryBranchName(workflowID)
	if !valid {
		return "", fmt.Errorf("%q is not a workflow ID; use the workflow file name without .md, for example pr-sous-chef", workflowID)
	}
	return branch, nil
}

func readRoutingState(ctx context.Context, api routingAPI, head, workflowID string) (*routingHistoryState, error) {
	data, err := api.ReadFile(ctx, head, "state.json")
	if errors.Is(err, os.ErrNotExist) {
		// The writer creates the branch before its first save lands, so the branch can exist empty.
		return &routingHistoryState{V: routingStateVersion, Workflow: workflowID, Scopes: map[string]*routingHistoryScope{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read state.json: %w", err)
	}
	var state routingHistoryState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("state.json is not valid JSON: %w", err)
	}
	if (state.V != 2 && state.V != routingStateVersion) || state.Workflow != workflowID {
		return nil, fmt.Errorf("state.json is not a version %d routing history for %s; update gh aw", routingStateVersion, workflowID)
	}
	if state.V == routingStateVersion && state.UnexplainedWindow != nil {
		state.UnexplainedWindow, state.Unexplained = normalizeRoutingUnexplainedWindow(state.UnexplainedWindow, state.ResetAfterRun)
	}
	return &state, nil
}

// normalizeRoutingUnexplainedWindow mirrors routing_history.cjs normalizeUnexplainedWindow:
// merges any legacy unverified entries into runs and charged, keeps the newest 50 distinct
// positive runs strictly above resetAfterRun, and derives unexplained from surviving charges.
func normalizeRoutingUnexplainedWindow(win *routingUnexplainedWindow, resetAfterRun int64) (*routingUnexplainedWindow, int64) {
	runSet := make(map[int64]struct{}, len(win.Runs)+len(win.Unverified))
	for _, n := range win.Runs {
		if n > 0 && n > resetAfterRun {
			runSet[n] = struct{}{}
		}
	}
	chargedSet := make(map[int64]struct{}, len(win.Charged)+len(win.Unverified))
	for _, n := range win.Charged {
		if _, ok := runSet[n]; ok {
			chargedSet[n] = struct{}{}
		}
	}
	for _, n := range win.Unverified {
		if n > 0 && n > resetAfterRun {
			runSet[n] = struct{}{}
			chargedSet[n] = struct{}{}
		}
	}
	runs := append(make([]int64, 0, len(runSet)), slices.Sorted(maps.Keys(runSet))...)
	if len(runs) > routingUnexplainedWindowSize {
		runs = runs[len(runs)-routingUnexplainedWindowSize:]
	}
	kept := make(map[int64]struct{}, len(runs))
	for _, n := range runs {
		kept[n] = struct{}{}
	}
	charged := make([]int64, 0, len(chargedSet))
	for _, n := range slices.Sorted(maps.Keys(chargedSet)) {
		if _, ok := kept[n]; ok {
			charged = append(charged, n)
		}
	}
	return &routingUnexplainedWindow{Runs: runs, Charged: charged}, int64(len(charged))
}

func readRoutingRuns(ctx context.Context, api routingAPI, head string) ([]RoutingRunLine, error) {
	data, err := api.ReadFile(ctx, head, "runs.jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read runs.jsonl: %w", err)
	}
	var lines []RoutingRunLine
	for raw := range bytes.SplitSeq(data, []byte("\n")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var line RoutingRunLine
		if err := json.Unmarshal(raw, &line); err != nil {
			return nil, fmt.Errorf("runs.jsonl has an invalid line: %w", err)
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// routingScopeNextAction derives the human-readable next intended action from post-run
// state.json without reimplementing AWF's bandit math.
func routingScopeNextAction(scope *routingHistoryScope, currentMode string, unexplained int64) string {
	incumbent := ""
	if scope.Incumbent != nil {
		incumbent = *scope.Incumbent
	}
	switch {
	case currentMode == "observe":
		return "historical observe mode (ordinary pick ran)"
	case unexplained >= 2:
		return "unexplained-run pause (2+ unexplained runs in the last 50; clears automatically once fewer than 2 remain; exploration also requires verified save coverage, or run gh aw routing reset)"
	case incumbent != "":
		return "serve incumbent " + incumbent + " (test eligible rivals within capacity)"
	default:
		return "choose initial incumbent from eligible router picks"
	}
}

// summarizeRoutingRunLines extracts no-turn skip counts and recent run tallies.
func summarizeRoutingRunLines(lines []RoutingRunLine) (int, map[string]int, RoutingRecentRuns) {
	noTurnSkips := 0
	noTurnCapacities := map[string]int{}
	for _, line := range lines {
		if line.Reason != nil && *line.Reason == "no_turn" {
			noTurnSkips++
			capKey := "unknown"
			if line.Capacity != nil && *line.Capacity >= 0 {
				capKey = strconv.FormatInt(*line.Capacity, 10)
			}
			noTurnCapacities[capKey]++
		}
	}
	recent := lines[max(0, len(lines)-routingRecentRuns):]
	summary := RoutingRecentRuns{Runs: len(recent), NotCounted: map[string]int{}, Lines: recent}
	for _, line := range recent {
		if line.Counted {
			summary.Counted++
			continue
		}
		reason := "unknown"
		if line.Note != nil {
			reason = *line.Note
		}
		summary.NotCounted[reason]++
	}
	if len(noTurnCapacities) == 0 {
		noTurnCapacities = nil
	}
	return noTurnSkips, noTurnCapacities, summary
}

func buildRoutingScopeStatus(name string, scope *routingHistoryScope, currentMode string, unexplained int64) RoutingScopeStatus {
	view := RoutingScopeStatus{
		Scope:      name,
		Incumbent:  scope.Incumbent,
		NextAction: routingScopeNextAction(scope, currentMode, unexplained),
		Pairs:      make([]RoutingPairStatus, 0, len(scope.Pairs)),
	}
	for pairName, pair := range scope.Pairs {
		entry := RoutingPairStatus{
			Pair:         pairName,
			Credits:      pair.Credits,
			ModelCredits: pair.ModelCredits,
			Bills:        pair.Bills,
			Tests:        pair.Tests,
		}
		if pair.Summary != nil {
			entry.Runs = pair.Summary.Runs
			entry.Rate = &pair.Summary.Rate
			entry.Hopeful = &pair.Summary.Hopeful
			entry.LastOK = pair.Summary.LastOK
		}
		view.Pairs = append(view.Pairs, entry)
	}
	slices.SortFunc(view.Pairs, func(a, b RoutingPairStatus) int {
		if a.Runs != b.Runs {
			return int(b.Runs - a.Runs)
		}
		return strings.Compare(a.Pair, b.Pair)
	})
	return view
}

func parseRoutingSince(raw string, provided bool) (*time.Time, error) {
	if !provided {
		return nil, nil
	}
	if raw == "" {
		return nil, errors.New(`invalid --since timestamp "": expected RFC 3339 format (for example 2026-12-01T00:00:00Z)`)
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil || !hasValidRFC3339Offset(raw) {
		return nil, fmt.Errorf("invalid --since timestamp %q: expected RFC 3339 format (for example 2026-12-01T00:00:00Z)", raw)
	}
	utc := parsed.UTC()
	return &utc, nil
}

func hasValidRFC3339Offset(raw string) bool {
	if strings.HasSuffix(raw, "Z") {
		return true
	}
	if len(raw) < 6 {
		return false
	}
	tz := raw[len(raw)-6:]
	if (tz[0] != '+' && tz[0] != '-') || tz[3] != ':' {
		return false
	}
	hours, errH := strconv.Atoi(tz[1:3])
	minutes, errM := strconv.Atoi(tz[4:6])
	return errH == nil && errM == nil && hours >= 0 && hours <= 23 && minutes >= 0 && minutes <= 59
}

func isFencedRoutingNote(note *string) bool {
	return note != nil && (*note == "older_definition" || *note == "before_reset")
}

// findCurrentGenerationStart returns the first runs.jsonl index belonging to the
// current generation.
func findCurrentGenerationStart(gen *routingGeneration, lines []RoutingRunLine) int {
	if gen == nil {
		return 0
	}
	for i, line := range slices.Backward(lines) {
		if line.Number == gen.SinceRun && line.Generation != nil && *line.Generation == gen.Hash && !isFencedRoutingNote(line.Note) {
			// Include generation-less reconciliation lines emitted by the opening save itself.
			start := i
			for start > 0 && lines[start-1].Generation == nil && lines[start-1].At != "" && lines[start-1].At == line.At {
				start--
			}
			return start
		}
	}
	for i, line := range slices.Backward(lines) {
		if line.Generation != nil && *line.Generation != gen.Hash && !isFencedRoutingNote(line.Note) {
			return i + 1
		}
	}
	return 0
}

func isLineInCurrentGeneration(gen *routingGeneration, line RoutingRunLine, idx, genStart int) bool {
	if idx < genStart || line.Number <= 0 || isFencedRoutingNote(line.Note) {
		return false
	}
	return gen == nil || line.Generation == nil || *line.Generation == gen.Hash
}

// classifyRoutingVerdict maps a runs.jsonl record to its effective verdict using
// the history reducer's recorded disposition.
func classifyRoutingVerdict(line RoutingRunLine) string {
	if line.Counted {
		if line.Outcome != nil && *line.Outcome == "success" && (line.Quality == nil || *line.Quality != "NO") {
			return RoutingVerdictWin
		}
		return RoutingVerdictLoss
	}
	// Rely on the reducer's environment_failure disposition rather than a raw
	// environment: YES grade, which can also appear on receipt/attribution skips.
	if line.Note != nil && *line.Note == "environment_failure" {
		return RoutingVerdictExcusedEnvironment
	}
	return RoutingVerdictOtherUncounted
}

func buildRoutingWindow(state *routingHistoryState, lines []RoutingRunLine, genStart int, since *time.Time) (*RoutingWindowStatus, error) {
	window := &RoutingWindowStatus{
		Pairs:   []RoutingWindowPairStatus{},
		Records: []RoutingWindowRun{},
	}
	if since != nil {
		formatted := since.UTC().Format(time.RFC3339Nano)
		window.Since = &formatted
	}
	pairMap := map[string]*RoutingWindowPairStatus{}
	for idx, line := range lines {
		if !isLineInCurrentGeneration(state.Generation, line, idx, genStart) || line.Number <= state.ResetAfterRun {
			continue
		}
		if since != nil {
			at, err := time.Parse(time.RFC3339, line.At)
			if err != nil || !hasValidRFC3339Offset(line.At) {
				return nil, fmt.Errorf("cannot filter routing history with --since: run %s (number %d) has an invalid RFC 3339 save timestamp %q", line.Run, line.Number, line.At)
			}
			if at.Before(*since) {
				continue
			}
		}
		verdict := classifyRoutingVerdict(line)
		window.Records = append(window.Records, RoutingWindowRun{
			RoutingRunLine:   line,
			EffectiveVerdict: verdict,
		})
		window.record(verdict)
		if line.Pair != nil && *line.Pair != "" {
			pairEntry := pairMap[*line.Pair]
			if pairEntry == nil {
				pairEntry = &RoutingWindowPairStatus{Pair: *line.Pair}
				pairMap[*line.Pair] = pairEntry
			}
			pairEntry.record(verdict)
		}
	}
	window.finalize()
	for _, pairName := range slices.Sorted(maps.Keys(pairMap)) {
		entry := pairMap[pairName]
		entry.finalize()
		window.Pairs = append(window.Pairs, *entry)
	}
	return window, nil
}

// buildRoutingStatus turns the history into the status view, pairs by most runs first.
func buildRoutingStatus(workflowID, branch, head string, state *routingHistoryState, lines []RoutingRunLine, since *time.Time) (RoutingStatus, error) {
	if state.V == 2 {
		return RoutingStatus{
			StateVersion:  2,
			Workflow:      workflowID,
			Branch:        branch,
			Head:          head,
			Generation:    state.Generation,
			LastRun:       state.LastRun,
			ResetAfterRun: state.ResetAfterRun,
			Updated:       state.Updated,
			Note: fmt.Sprintf(
				"This history branch still uses legacy format v2. Live exploration is skipped and post-run saves fail until you drain all active and queued v2 runs and run gh aw routing reset %s to upgrade it to v3.",
				workflowID,
			),
			Scopes: []RoutingScopeStatus{},
			Recent: RoutingRecentRuns{NotCounted: map[string]int{}},
		}, nil
	}
	noTurnSkips, noTurnCapacities, recent := summarizeRoutingRunLines(lines)
	genStart := findCurrentGenerationStart(state.Generation, lines)
	window, err := buildRoutingWindow(state, lines, genStart, since)
	if err != nil {
		return RoutingStatus{}, err
	}
	currentMode, latestSelectionReason := latestRecordedModeAndReason(state, lines, genStart)
	coveredThrough := state.ResetAfterRun
	if state.ReconciledThrough != nil {
		coveredThrough = max(coveredThrough, *state.ReconciledThrough)
	}
	persistedState := state.LastRun > 0 || state.ResetAfterRun > 0 || state.Updated != nil
	coveragePending := (state.ReconciledThrough == nil && persistedState) || coveredThrough < state.LastRun || (state.UnresolvedRuns != nil && len(*state.UnresolvedRuns) > 0)
	status := RoutingStatus{
		StateVersion:          state.V,
		Workflow:              workflowID,
		Branch:                branch,
		Head:                  head,
		Generation:            state.Generation,
		Mode:                  currentMode,
		LastRun:               state.LastRun,
		ResetAfterRun:         state.ResetAfterRun,
		ReconciledThrough:     state.ReconciledThrough,
		UnresolvedRuns:        state.UnresolvedRuns,
		Unexplained:           state.Unexplained,
		UnexplainedWindow:     state.UnexplainedWindow,
		UnexplainedPaused:     state.Unexplained >= 2,
		SaveCoveragePending:   coveragePending,
		LatestSelectionReason: latestSelectionReason,
		Updated:               state.Updated,
		Note:                  "No adaptive routing run recorded in this generation. Set adaptive: true under model-routing to enable adaptive routing.",
		NoTurnSkips:           noTurnSkips,
		NoTurnCapacities:      noTurnCapacities,
		Scopes:                []RoutingScopeStatus{},
		Window:                window,
		Recent:                recent,
	}
	hasLiveScope := false
	var primaryRecommendation string
	for _, name := range slices.Sorted(maps.Keys(state.Scopes)) {
		view := buildRoutingScopeStatus(name, state.Scopes[name], currentMode, state.Unexplained)
		scopeLive := currentMode == "live" || (currentMode == "" && view.Incumbent != nil)
		if scopeLive {
			hasLiveScope = true
			if primaryRecommendation == "" {
				primaryRecommendation = fmt.Sprintf("%s: %s", name, view.NextAction)
			}
		}
		status.Scopes = append(status.Scopes, view)
	}
	if currentMode == "live" || hasLiveScope {
		if primaryRecommendation != "" {
			status.Recommendation = &primaryRecommendation
		}
		status.Note = liveRoutingStatusNote(state.Unexplained)
		if coveragePending {
			status.Note += " Warning: save reconciliation is incomplete; clearing the unexplained-run pause does not clear this coverage guard."
		}
	} else if currentMode == "observe" {
		status.Note = routingObserveOnlyNote
	}
	return status, nil
}

func latestRecordedModeAndReason(state *routingHistoryState, lines []RoutingRunLine, genStart int) (string, string) {
	bestModeNum := int64(-1)
	bestMode := ""
	bestReasonNum := int64(-1)
	bestReason := ""
	for idx, line := range lines {
		if !isLineInCurrentGeneration(state.Generation, line, idx, genStart) {
			continue
		}
		if line.Mode != nil && *line.Mode != "" && line.Number >= bestModeNum {
			bestModeNum = line.Number
			bestMode = *line.Mode
		}
		if line.Number > state.ResetAfterRun && line.Reason != nil && *line.Reason != "" && line.Number >= bestReasonNum {
			bestReasonNum = line.Number
			bestReason = *line.Reason
		}
	}
	return bestMode, bestReason
}

func liveRoutingStatusNote(unexplained int64) string {
	if unexplained >= 2 {
		return "The unexplained-run count pauses exploration. With the 50-run sliding window, the pause clears automatically once fewer than 2 remain. Exploration also requires verified save coverage; run gh aw routing reset to clear both guards."
	}
	return "Last recorded run used adaptive routing; each scope shows its incumbent and next action if adaptive routing remains enabled."
}

func missingRoutingHistoryError(workflowID, branch string) error {
	return fmt.Errorf("no routing history for %s: %s does not exist. Set adaptive: true under model-routing in the workflow and let it run", workflowID, branch)
}

func runRoutingStatus(ctx context.Context, api routingAPI, workflowID string, out io.Writer, opts routingStatusOptions) error {
	branch, err := routingBranch(workflowID)
	if err != nil {
		return err
	}
	head, err := api.BranchHead(ctx, branch)
	if err != nil {
		return err
	}
	if head == "" {
		return missingRoutingHistoryError(workflowID, branch)
	}
	state, err := readRoutingState(ctx, api, head, workflowID)
	if err != nil {
		return err
	}
	var lines []RoutingRunLine
	if state.V != 2 {
		lines, err = readRoutingRuns(ctx, api, head)
		if err != nil {
			return err
		}
	}
	status, err := buildRoutingStatus(workflowID, branch, head, state, lines, opts.Since)
	if err != nil {
		return fmt.Errorf("routing status for %s: %w", workflowID, err)
	}
	if opts.JSON {
		encoded, err := marshalIndentJSONOrWrap(status, "routing status")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(encoded))
		return err
	}
	return printRoutingStatus(os.Stderr, status)
}

func formatRoutingFloat(value *float64, format string) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprintf(format, *value)
}

func formatRoutingLastOK(value *bool) string {
	if value == nil {
		return "-"
	}
	if *value {
		return "yes"
	}
	return "no"
}

func printRoutingStatus(w io.Writer, status RoutingStatus) error {
	var text strings.Builder
	line := func(parts ...string) {
		for _, part := range parts {
			text.WriteString(part)
		}
		text.WriteByte('\n')
	}
	line(console.FormatInfoMessage(fmt.Sprintf("Routing history for %s (%s)", status.Workflow, status.Branch)))
	if status.StateVersion == 2 {
		line("  Format:      v2 (un-upgraded)")
		if status.Updated != nil {
			line("  Updated:     ", status.Updated.At)
		}
		line("  Last run:    ", strconv.FormatInt(status.LastRun, 10))
		line(console.FormatInfoMessage(status.Note))
		_, err := io.WriteString(w, text.String())
		return err
	}
	if status.Updated != nil {
		line("  Updated:     ", status.Updated.At)
	}
	line("  Last run:    ", strconv.FormatInt(status.LastRun, 10))
	if status.Generation != nil {
		line("  Generation:  since run ", strconv.FormatInt(status.Generation.SinceRun, 10))
	}
	if status.ResetAfterRun > 0 {
		line("  Reset after: run ", strconv.FormatInt(status.ResetAfterRun, 10))
	}
	if status.ReconciledThrough != nil {
		reconciled := "through run " + strconv.FormatInt(*status.ReconciledThrough, 10)
		if status.UnresolvedRuns != nil && len(*status.UnresolvedRuns) > 0 {
			reconciled += fmt.Sprintf(" (%d unresolved)", len(*status.UnresolvedRuns))
		}
		line("  Reconciled:  ", reconciled)
	}
	line("  Unexplained: ", formatRoutingUnexplained(status.Unexplained, status.UnexplainedWindow))
	if status.NoTurnSkips > 0 {
		line("  No-turn skips: ", formatNoTurnSkips(status.NoTurnSkips, status.NoTurnCapacities))
	}
	line(console.FormatInfoMessage(status.Note))
	if len(status.Scopes) == 0 {
		line("\nNo evidence recorded yet.")
	}
	for _, scope := range status.Scopes {
		text.WriteString("\n")
		text.WriteString(routingScopeTable(scope, status.Mode == "observe"))
		if scope.NextAction != "" {
			line("  Next action: ", scope.NextAction)
		}
	}
	if recent := status.Recent; recent.Runs > 0 {
		line(formatRecentRoutingSummary(recent))
	}
	if status.Window != nil && status.Window.Since != nil {
		line(formatWindowRoutingSummary(status.Window))
	}
	_, err := io.WriteString(w, text.String())
	return err
}

func formatWindowRoutingSummary(window *RoutingWindowStatus) string {
	summary := fmt.Sprintf("\nWindow (since %s): %d runs, %d counted (%d wins, %d losses", *window.Since, window.Runs, window.Counted, window.Wins, window.Losses)
	if window.EffectiveSuccessRate != nil {
		summary += fmt.Sprintf(", %.1f%%", *window.EffectiveSuccessRate*100)
	}
	summary += fmt.Sprintf("); excused environment %d, other uncounted %d", window.ExcusedEnvironment, window.OtherUncounted)
	return summary
}

func formatRoutingUnexplained(unexplained int64, window *routingUnexplainedWindow) string {
	if window == nil {
		if unexplained > 0 {
			return fmt.Sprintf("%d (window not initialized)", unexplained)
		}
		return fmt.Sprintf("0 in last %d runs", routingUnexplainedWindowSize)
	}
	return fmt.Sprintf("%d in last %d runs (%d/%d runs tracked)", unexplained, routingUnexplainedWindowSize, len(window.Runs), routingUnexplainedWindowSize)
}

func formatNoTurnSkips(count int, capacities map[string]int) string {
	if len(capacities) == 0 {
		return strconv.Itoa(count)
	}
	parts := make([]string, 0, len(capacities))
	for _, capKey := range slices.Sorted(maps.Keys(capacities)) {
		parts = append(parts, fmt.Sprintf("capacity %s: %d", capKey, capacities[capKey]))
	}
	return fmt.Sprintf("%d (%s)", count, strings.Join(parts, ", "))
}

func formatRecentRoutingSummary(recent RoutingRecentRuns) string {
	summary := fmt.Sprintf("\nRecent runs (last %d): %d counted", recent.Runs, recent.Counted)
	reasons := make([]string, 0, len(recent.NotCounted))
	for _, reason := range slices.Sorted(maps.Keys(recent.NotCounted)) {
		reasons = append(reasons, fmt.Sprintf("%s %d", reason, recent.NotCounted[reason]))
	}
	if len(reasons) > 0 {
		summary += "; did not count: " + strings.Join(reasons, ", ")
	}
	quality, environment := map[string]int{}, map[string]int{}
	qualityNoCounted := 0
	for _, line := range recent.Lines {
		if line.Quality != nil {
			quality[*line.Quality]++
			if *line.Quality == "NO" && line.Counted {
				qualityNoCounted++
			}
		}
		if line.Environment != nil {
			environment[*line.Environment]++
		}
	}
	var judged []string
	for _, category := range []struct {
		name   string
		counts map[string]int
	}{{"quality", quality}, {"environment", environment}} {
		var counts []string
		for _, answer := range []string{"YES", "NO", "UNKNOWN"} {
			if count := category.counts[answer]; count > 0 {
				part := fmt.Sprintf("%s %d", answer, count)
				if category.name == "quality" && answer == "NO" {
					if qualityNoCounted == count {
						part += " (counted as failures)"
					} else if qualityNoCounted > 0 {
						part += fmt.Sprintf(" (%d counted as failures)", qualityNoCounted)
					}
				}
				counts = append(counts, part)
			}
		}
		if len(counts) > 0 {
			judged = append(judged, category.name+" "+strings.Join(counts, ", "))
		}
	}
	if len(judged) > 0 {
		summary += "; judge: " + strings.Join(judged, "; ")
	}
	return summary
}

func routingScopeTable(scope RoutingScopeStatus, historicalObserve bool) string {
	title := scope.Scope
	switch {
	case historicalObserve:
		title += " (historical observe: ordinary pick)"
	case scope.Incumbent != nil:
		title += " (incumbent " + *scope.Incumbent + ")"
	}
	rows := make([][]string, 0, len(scope.Pairs))
	for _, pair := range scope.Pairs {
		rows = append(rows, []string{
			pair.Pair,
			strconv.FormatInt(pair.Runs, 10),
			formatRoutingFloat(pair.Rate, "%.3f"),
			formatRoutingFloat(pair.Hopeful, "%.3f"),
			formatRoutingLastOK(pair.LastOK),
			formatRoutingFloat(pair.Credits, "%.1f"),
			strconv.FormatInt(pair.Bills, 10),
			strconv.FormatInt(pair.Tests, 10),
		})
	}
	return console.RenderTable(console.TableConfig{
		Title:    title,
		Headers:  []string{"Pair", "Runs", "Expected", "Hopeful", "Last OK", "Credits", "Bills", "Tests"},
		Rows:     rows,
		MaxWidth: console.DefaultTableWidth,
	})
}

func runRoutingList(ctx context.Context, api routingAPI, out io.Writer, jsonOutput bool) error {
	branches, err := api.HistoryBranches(ctx)
	if err != nil {
		return err
	}
	entries := []RoutingHistoryListEntry{}
	for _, branch := range branches {
		workflowID := strings.TrimPrefix(branch, workflow.RoutingHistoryBranchPrefix)
		if _, err := routingBranch(workflowID); err != nil {
			routingLog.Printf("Skipping %s: not a workflow's history branch", branch)
			continue
		}
		head, err := api.BranchHead(ctx, branch)
		if err != nil {
			return err
		}
		if head == "" {
			continue // deleted since it was listed
		}
		state, err := readRoutingState(ctx, api, head, workflowID)
		if err != nil {
			return fmt.Errorf("%s: %w", branch, err)
		}
		entry := RoutingHistoryListEntry{
			Workflow:     workflowID,
			Branch:       branch,
			StateVersion: state.V,
			LastRun:      state.LastRun,
		}
		if state.V == routingStateVersion {
			entry.Scopes = len(state.Scopes)
			entry.Unexplained = state.Unexplained
			for _, scope := range state.Scopes {
				entry.Pairs += len(scope.Pairs)
			}
		}
		if state.Updated != nil {
			entry.UpdatedAt = state.Updated.At
		}
		entries = append(entries, entry)
	}
	if jsonOutput {
		encoded, err := marshalIndentJSONOrWrap(entries, "routing status")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(encoded))
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No routing histories found (branches matching "+workflow.RoutingHistoryBranchPrefix+"*)."))
		return nil
	}
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		format := fmt.Sprintf("v%d", entry.StateVersion)
		if entry.StateVersion == 2 {
			format = "v2 (un-upgraded)"
		}
		rows = append(rows, []string{
			entry.Workflow,
			format,
			strconv.Itoa(entry.Scopes),
			strconv.Itoa(entry.Pairs),
			strconv.FormatInt(entry.LastRun, 10),
			strconv.FormatInt(entry.Unexplained, 10),
			entry.UpdatedAt,
		})
	}
	fmt.Fprint(os.Stderr, console.RenderTable(console.TableConfig{
		Title:    "Routing histories",
		Headers:  []string{"Workflow", "Format", "Scopes", "Pairs", "Last run", "Unexplained", "Updated"},
		Rows:     rows,
		MaxWidth: console.DefaultTableWidth,
	}))
	return nil
}

// resetRoutingState fences every run up to latestRun, empties the scopes and lets exploration
// resume, as the reducer's reset vector (aw2-reducer.json) defines. Reconciliation coverage
// fields are preserved, clearing only obligations at or below latestRun.
func resetRoutingState(state routingHistoryState, latestRun int64, at string) routingHistoryState {
	state.ResetAfterRun = latestRun
	if state.ReconciledThrough != nil {
		reconciled := max(*state.ReconciledThrough, latestRun)
		state.ReconciledThrough = &reconciled
	}
	if state.UnresolvedRuns != nil {
		kept := []int64{}
		for _, runNum := range *state.UnresolvedRuns {
			if runNum > latestRun {
				kept = append(kept, runNum)
			}
		}
		slices.Sort(kept)
		kept = slices.Compact(kept)
		state.UnresolvedRuns = &kept
	}
	state.Scopes = map[string]*routingHistoryScope{}
	state.Unexplained = 0
	state.UnexplainedWindow = nil
	state.Updated = &routingUpdated{Run: nil, At: at}
	return state
}

// upgradeAndResetV2RoutingState replaces an un-upgraded v2 history with a clean v3 state
// fenced at max(state.ResetAfterRun, latestRun) and ready for upgraded runs.
func upgradeAndResetV2RoutingState(state routingHistoryState, latestRun int64, at string) routingHistoryState {
	fence := max(state.ResetAfterRun, latestRun)
	unresolved := []int64{}
	return routingHistoryState{
		V:                 routingStateVersion,
		Workflow:          state.Workflow,
		Generation:        nil,
		ResetAfterRun:     fence,
		LastRun:           0,
		ReconciledThrough: &fence,
		UnresolvedRuns:    &unresolved,
		Unexplained:       0,
		Scopes:            map[string]*routingHistoryScope{},
		Updated:           &routingUpdated{Run: nil, At: at},
	}
}

func encodeRoutingState(state routingHistoryState) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(state); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func runRoutingReset(ctx context.Context, api routingAPI, workflowID string, now time.Time) error {
	branch, err := routingBranch(workflowID)
	if err != nil {
		return err
	}
	head, err := api.BranchHead(ctx, branch)
	if err != nil {
		return err
	}
	if head == "" {
		return missingRoutingHistoryError(workflowID, branch)
	}
	state, err := readRoutingState(ctx, api, head, workflowID)
	if err != nil {
		return err
	}
	latest, err := api.LatestRunNumber(ctx, workflowID+".lock.yml")
	if err != nil {
		return err
	}
	at := now.Format(time.RFC3339)
	if state.V == 2 {
		upgraded := upgradeAndResetV2RoutingState(*state, latest, at)
		content, err := encodeRoutingState(upgraded)
		if err != nil {
			return err
		}
		files := []routingFileChange{
			{Path: "state.json", Content: content},
			{Path: "runs.jsonl", Content: nil},
		}
		commit, err := api.CommitFiles(ctx, branch, head, files, fmt.Sprintf("Reset the routing history to v%d after run %d", routingStateVersion, upgraded.ResetAfterRun))
		if err != nil {
			return fmt.Errorf("could not reset %s: %w", branch, err)
		}
		fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf(
			"Reset the routing history for %s and upgraded it from v2 to v%d: runs up to %d no longer count, runs.jsonl was cleared, and exploration can resume (commit %s).", workflowID, routingStateVersion, upgraded.ResetAfterRun, commit)))
		return nil
	}
	content, err := encodeRoutingState(resetRoutingState(*state, latest, at))
	if err != nil {
		return err
	}
	commit, err := api.CommitFiles(ctx, branch, head, []routingFileChange{{Path: "state.json", Content: content}}, fmt.Sprintf("Reset the routing history after run %d", latest))
	if err != nil {
		return fmt.Errorf("could not reset %s: %w", branch, err)
	}
	fmt.Fprintln(os.Stderr, console.FormatSuccessMessage(fmt.Sprintf(
		"Reset the routing history for %s: runs up to %d no longer count, and exploration can resume. runs.jsonl is kept (commit %s).", workflowID, latest, commit)))
	return nil
}

// ghRoutingAPI implements routingAPI with gh api.
type ghRoutingAPI struct {
	repo string
}

func newGHRoutingAPI(repo string) (*ghRoutingAPI, error) {
	if repo == "" {
		current, err := GetCurrentRepoSlug()
		if err != nil {
			return nil, fmt.Errorf("could not determine the repository; pass --repo owner/repo: %w", err)
		}
		repo = current
	}
	return &ghRoutingAPI{repo: repo}, nil
}

func (g *ghRoutingAPI) BranchHead(ctx context.Context, branch string) (string, error) {
	args, err := repositoryAPIArgs(g.repo, "", "git/ref/heads/"+escapeEndpoint(branch), "--jq", ".object.sha")
	if err != nil {
		return "", err
	}
	out, err := workflow.RunGHContext(ctx, "Reading the routing history...", args...)
	if err != nil {
		if errorutil.IsNotFoundError(err) {
			return "", nil
		}
		return "", fmt.Errorf("could not read %s: %w", branch, err)
	}
	return string(bytes.TrimSpace(out)), nil
}

func (g *ghRoutingAPI) ReadFile(ctx context.Context, ref, path string) ([]byte, error) {
	return readRemoteRepoBranchFileContext(ctx, g.repo, ref, path, "")
}

func (g *ghRoutingAPI) HistoryBranches(ctx context.Context) ([]string, error) {
	args, err := repositoryAPIArgs(g.repo, "", "git/matching-refs/heads/"+escapeEndpoint(workflow.RoutingHistoryBranchPrefix), "--paginate", "--jq", ".[].ref")
	if err != nil {
		return nil, err
	}
	out, err := workflow.RunGHContext(ctx, "Listing routing histories...", args...)
	if err != nil {
		return nil, fmt.Errorf("could not list routing histories: %w", err)
	}
	var branches []string
	for ref := range strings.SplitSeq(string(bytes.TrimSpace(out)), "\n") {
		if branch, ok := strings.CutPrefix(strings.TrimSpace(ref), "refs/heads/"); ok {
			branches = append(branches, branch)
		}
	}
	return branches, nil
}

func (g *ghRoutingAPI) LatestRunNumber(ctx context.Context, workflowFile string) (int64, error) {
	args, err := repositoryAPIArgs(g.repo, "", fmt.Sprintf("actions/workflows/%s/runs", escapeEndpoint(workflowFile)),
		"--method", "GET", "-f", "per_page=1", "--jq", ".workflow_runs[0].run_number // 0")
	if err != nil {
		return 0, err
	}
	out, err := workflow.RunGHContext(ctx, "Reading the latest run...", args...)
	if err != nil {
		return 0, fmt.Errorf("could not read the latest run of %s: %w", workflowFile, err)
	}
	return strconv.ParseInt(string(bytes.TrimSpace(out)), 10, 64)
}

const routingCommitMutation = `mutation($input: CreateCommitOnBranchInput!) {
  createCommitOnBranch(input: $input) { commit { oid } }
}`

func (g *ghRoutingAPI) CommitFiles(ctx context.Context, branch, expectedHead string, files []routingFileChange, headline string) (string, error) {
	ownerRepo, host := repoutil.NormalizeRepoForAPI(g.repo)
	additions := make([]map[string]string, 0, len(files))
	for _, f := range files {
		additions = append(additions, map[string]string{
			"path":     f.Path,
			"contents": base64.StdEncoding.EncodeToString(f.Content),
		})
	}
	request, err := json.Marshal(map[string]any{
		"query": routingCommitMutation,
		"variables": map[string]any{"input": map[string]any{
			"branch":          map[string]string{"repositoryNameWithOwner": ownerRepo, "branchName": branch},
			"message":         map[string]string{"headline": headline},
			"expectedHeadOid": expectedHead,
			"fileChanges":     map[string]any{"additions": additions},
		}},
	})
	if err != nil {
		return "", err
	}
	args := []string{"api", "graphql", "--input", "-", "--jq", ".data.createCommitOnBranch.commit.oid"}
	if host != "" {
		args = append(args, "--hostname", host)
	}
	out, err := workflow.RunGHInputContext(ctx, "Resetting the routing history...", bytes.NewReader(request), args...)
	if err != nil {
		return "", fmt.Errorf("the commit was refused (another run may have saved first; run the command again): %w", err)
	}
	return string(bytes.TrimSpace(out)), nil
}
