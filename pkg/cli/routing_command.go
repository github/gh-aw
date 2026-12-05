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
	"regexp"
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
	routingHistoryBranchPrefix   = "memory/adaptive-routing/"
	routingRecentRuns            = 20
	routingUnexplainedWindowSize = 50
	routingObserveOnlyNote       = "Observe mode records evidence without changing which model runs; set learning: true under model-routing to enable live routing learning."
)

var routingWorkflowIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)*$`)

// routingHistoryState is state.json, version 2. Fields keep the history's order.
type routingHistoryState struct {
	V                 int                             `json:"v"`
	Workflow          string                          `json:"workflow"`
	Seq               int64                           `json:"seq"`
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

type routingUnexplainedLegacy struct {
	Count     int64 `json:"count"`
	Through   int64 `json:"through"`
	Ambiguous bool  `json:"ambiguous,omitempty"`
}

type routingUnexplainedWindow struct {
	Runs       []int64                   `json:"runs"`
	Charged    []int64                   `json:"charged"`
	Unverified []int64                   `json:"unverified,omitempty"`
	Legacy     *routingUnexplainedLegacy `json:"legacy,omitempty"`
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
	Incumbent      *string                        `json:"incumbent"`
	LastRole       *string                        `json:"last_role"`
	LastLiveRole   *string                        `json:"last_live_role,omitempty"`
	LastReason     *string                        `json:"last_reason,omitempty"`
	LastSuccessSeq int64                          `json:"last_success_seq"`
	Pairs          map[string]*routingHistoryPair `json:"pairs"`
}

type routingHistoryPair struct {
	History      []json.RawMessage `json:"history"`
	Credits      *float64          `json:"credits"`
	ModelCredits *float64          `json:"model_credits"`
	Bills        int64             `json:"bills"`
	Streak       int64             `json:"streak"`
	Tests        int64             `json:"tests"`
	Suspended    *routingSuspended `json:"suspended"`
	Seen         string            `json:"seen"`
	Summary      *routingSummary   `json:"summary"`
}

type routingSuspended struct {
	SinceSeq int64 `json:"since_seq"`
	Pending  int64 `json:"pending"`
}

type routingSummary struct {
	Runs    int64   `json:"runs"`
	Rate    float64 `json:"rate"`
	Hopeful float64 `json:"hopeful"`
}

// routingRunLine is one runs.jsonl line.
type routingRunLine struct {
	Run         string   `json:"run"`
	Number      int64    `json:"number"`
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
	Workflow          string                    `json:"workflow"`
	Branch            string                    `json:"branch"`
	Head              string                    `json:"head"`
	Generation        *routingGeneration        `json:"generation"`
	LastRun           int64                     `json:"last_run"`
	ResetAfterRun     int64                     `json:"reset_after_run"`
	ReconciledThrough *int64                    `json:"reconciled_through,omitempty"`
	UnresolvedRuns    *[]int64                  `json:"unresolved_runs,omitempty"`
	Unexplained       int64                     `json:"unexplained"`
	UnexplainedWindow *routingUnexplainedWindow `json:"unexplained_window,omitempty"`
	Updated           *routingUpdated           `json:"updated"`
	Recommendation    *string                   `json:"recommendation"`
	Note              string                    `json:"note"`
	NoTurnSkips       int                       `json:"no_turn_skips,omitempty"`
	NoTurnCapacities  map[string]int            `json:"no_turn_capacities,omitempty"`
	Scopes            []RoutingScopeStatus      `json:"scopes"`
	Recent            RoutingRecentRuns         `json:"recent"`
}

// RoutingScopeStatus is one scope's evidence.
type RoutingScopeStatus struct {
	Scope        string              `json:"scope"`
	Incumbent    *string             `json:"incumbent"`
	LastRole     *string             `json:"last_role"`
	LastReason   *string             `json:"last_reason,omitempty"`
	AllSuspended bool                `json:"all_suspended,omitempty"`
	NextAction   string              `json:"next_action,omitempty"`
	Pairs        []RoutingPairStatus `json:"pairs"`
}

// RoutingPairStatus is one pair's evidence, with its rates as of the last write.
type RoutingPairStatus struct {
	Pair         string            `json:"pair"`
	Runs         int64             `json:"runs"`
	Rate         *float64          `json:"rate"`
	Hopeful      *float64          `json:"hopeful"`
	Credits      *float64          `json:"credits"`
	ModelCredits *float64          `json:"model_credits"`
	Bills        int64             `json:"bills"`
	Streak       int64             `json:"streak"`
	Tests        int64             `json:"tests"`
	Suspended    *routingSuspended `json:"suspended"`
}

// RoutingRecentRuns summarizes the newest runs.jsonl lines.
type RoutingRecentRuns struct {
	Runs       int              `json:"runs"`
	Counted    int              `json:"counted"`
	NotCounted map[string]int   `json:"not_counted"`
	Lines      []routingRunLine `json:"lines"`
}

// RoutingHistoryListEntry is one workflow's history in gh aw routing status without a workflow.
type RoutingHistoryListEntry struct {
	Workflow    string `json:"workflow"`
	Branch      string `json:"branch"`
	Scopes      int    `json:"scopes"`
	Pairs       int    `json:"pairs"`
	LastRun     int64  `json:"last_run"`
	Unexplained int64  `json:"unexplained"`
	UpdatedAt   string `json:"updated_at"`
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
	// CommitFile commits one file on the branch only while its head is still expectedHead.
	CommitFile(ctx context.Context, branch, expectedHead, path string, content []byte, headline string) (string, error)
}

// NewRoutingCommand creates the routing command with its subcommands.
func NewRoutingCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "routing",
		Short: "Show or reset what routing learning has recorded for a workflow",
		Long: `Show or reset what routing learning has recorded for a workflow.

A workflow with learning: observe under model-routing records each run's model,
effort, verdict and cost on its memory/adaptive-routing/<workflow> branch without
changing which model runs. Setting learning: true lets the firewall use that
evidence to keep reliable incumbents, test promising rivals and switch when
warranted.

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
	cmd := &cobra.Command{
		Use:   "status [workflow]",
		Short: "Show a workflow's adaptive routing evidence",
		Long: `Show a workflow's adaptive routing evidence.

For each scope, status shows the incumbent (in observe mode, the ordinary pick
runs) and, for each model and effort, its runs, expected and hopeful success
rates as of the last write, average credits, streak, tests and suspension. It
also counts recent runs that did not count, by reason. Without a workflow it
lists every routing history in the repository.`,
		Example: `  ` + string(constants.CLIExtensionPrefix) + ` routing status
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --json
  ` + string(constants.CLIExtensionPrefix) + ` routing status pr-sous-chef --repo owner/repo`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOutput, _ := cmd.Flags().GetBool("json")
			repo, _ := cmd.Flags().GetString("repo")
			api, err := newGHRoutingAPI(repo)
			if err != nil {
				return err
			}
			if len(args) > 0 {
				return runRoutingStatus(cmd.Context(), api, args[0], os.Stdout, jsonOutput)
			}
			return runRoutingList(cmd.Context(), api, os.Stdout, jsonOutput)
		},
	}
	addJSONFlag(cmd)
	addRepoFlag(cmd)
	return cmd
}

func newRoutingResetSubcommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reset <workflow>",
		Short: "Start a workflow's adaptive routing history afresh",
		Long: `Start a workflow's adaptive routing history afresh.

Reset reads the workflow's latest run number and, in one commit that lands only
if no run saved in the meantime, stops every run up to it from counting, empties
the recorded evidence and lets exploration resume. It keeps runs.jsonl and never
deletes the branch. It needs write access to the repository.`,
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
	if len(workflowID) > 100 || strings.HasSuffix(workflowID, ".lock") || !routingWorkflowIDPattern.MatchString(workflowID) {
		return "", fmt.Errorf("%q is not a workflow ID; use the workflow file name without .md, for example pr-sous-chef", workflowID)
	}
	return routingHistoryBranchPrefix + workflowID, nil
}

func readRoutingState(ctx context.Context, api routingAPI, head, workflowID string) (*routingHistoryState, error) {
	data, err := api.ReadFile(ctx, head, "state.json")
	if errors.Is(err, os.ErrNotExist) {
		// The writer creates the branch before its first save lands, so the branch can exist empty.
		return &routingHistoryState{V: 2, Workflow: workflowID, Scopes: map[string]*routingHistoryScope{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read state.json: %w", err)
	}
	var state routingHistoryState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("state.json is not valid JSON: %w", err)
	}
	if state.V != 2 || state.Workflow != workflowID {
		return nil, fmt.Errorf("state.json is not a version 2 routing history for %s; update gh aw", workflowID)
	}
	return &state, nil
}

func readRoutingRuns(ctx context.Context, api routingAPI, head string) ([]routingRunLine, error) {
	data, err := api.ReadFile(ctx, head, "runs.jsonl")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read runs.jsonl: %w", err)
	}
	var lines []routingRunLine
	for raw := range bytes.SplitSeq(data, []byte("\n")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var line routingRunLine
		if err := json.Unmarshal(raw, &line); err != nil {
			return nil, fmt.Errorf("runs.jsonl has an invalid line: %w", err)
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func routingPairBase(pairName string) string {
	if idx := strings.LastIndex(pairName, "@"); idx >= 0 {
		return pairName[:idx]
	}
	return pairName
}

func collectScopeSuspensions(scope *routingHistoryScope) (suspendedBases map[string]struct{}, hasUsablePair bool, dueProbes []string) {
	suspendedBases = map[string]struct{}{}
	for _, pairName := range slices.Sorted(maps.Keys(scope.Pairs)) {
		if pair := scope.Pairs[pairName]; pair != nil && pair.Suspended != nil {
			suspendedBases[routingPairBase(pairName)] = struct{}{}
			if scope.LastSuccessSeq > pair.Suspended.SinceSeq {
				dueProbes = append(dueProbes, pairName)
			}
		}
	}
	for pairName, pair := range scope.Pairs {
		if pair != nil {
			if _, suspended := suspendedBases[routingPairBase(pairName)]; !suspended {
				hasUsablePair = true
				break
			}
		}
	}
	return suspendedBases, hasUsablePair, dueProbes
}

// routingScopeNextAction derives the human-readable next intended action from post-run
// state.json without reimplementing AWF's bandit math.
func routingScopeNextAction(scope *routingHistoryScope, allSuspended bool, currentMode string, unexplained int64) string {
	suspendedBases, hasUsablePair, dueProbes := collectScopeSuspensions(scope)
	shareRole := scope.LastLiveRole
	if shareRole == nil {
		shareRole = scope.LastRole
	}
	shareTaken := shareRole != nil && (*shareRole == "test" || *shareRole == "probe")
	incumbent := ""
	if scope.Incumbent != nil {
		incumbent = *scope.Incumbent
	}
	_, incSuspended := suspendedBases[routingPairBase(incumbent)]
	usableIncumbent := incumbent != "" && !incSuspended

	switch {
	case currentMode == "observe" || (currentMode == "" && scope.LastRole != nil && *scope.LastRole == "observe"):
		return "observe mode (ordinary pick runs)"
	case unexplained >= 2:
		return "unexplained-run pause (2+ unexplained runs in the last 50; clears automatically once fewer than 2 remain; exploration also requires verified save coverage, or run gh aw routing reset)"
	case len(suspendedBases) > 0 && !hasUsablePair && allSuspended:
		return "all candidates suspended; check workflow health before resetting"
	case len(suspendedBases) > 0 && !hasUsablePair:
		return "all recorded candidates suspended; next run serves highest-rate suspended pair (or an untried candidate)"
	case len(dueProbes) > 0 && !shareTaken:
		return "probe due for " + strings.Join(dueProbes, ", ")
	case len(dueProbes) > 0 && usableIncumbent:
		return "serve incumbent " + incumbent + " (share taken; probe pending for " + strings.Join(dueProbes, ", ") + ")"
	case len(dueProbes) > 0:
		return "choose replacement incumbent from usable router picks (share taken; probe pending for " + strings.Join(dueProbes, ", ") + ")"
	case usableIncumbent && shareTaken:
		return "serve incumbent " + incumbent + " (share taken; rival tests wait for next eligible run)"
	case usableIncumbent:
		return "serve incumbent " + incumbent + " (test eligible rivals within capacity)"
	case incumbent != "":
		return "choose replacement incumbent from usable router picks (stored incumbent " + incumbent + " is suspended)"
	default:
		return "choose initial incumbent from eligible router picks"
	}
}

// summarizeRoutingRunLines extracts no-turn skip counts and recent run tallies.
func summarizeRoutingRunLines(lines []routingRunLine) (int, map[string]int, RoutingRecentRuns) {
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
	lastReason := scope.LastReason
	allSuspended := lastReason != nil && *lastReason == "all_suspended"
	view := RoutingScopeStatus{
		Scope: name, Incumbent: scope.Incumbent, LastRole: scope.LastRole,
		LastReason: lastReason, AllSuspended: allSuspended,
		NextAction: routingScopeNextAction(scope, allSuspended, currentMode, unexplained),
		Pairs:      make([]RoutingPairStatus, 0, len(scope.Pairs)),
	}
	for pairName, pair := range scope.Pairs {
		entry := RoutingPairStatus{Pair: pairName, Credits: pair.Credits, ModelCredits: pair.ModelCredits, Bills: pair.Bills,
			Streak: pair.Streak, Tests: pair.Tests, Suspended: pair.Suspended}
		if pair.Summary != nil {
			entry.Runs, entry.Rate, entry.Hopeful = pair.Summary.Runs, &pair.Summary.Rate, &pair.Summary.Hopeful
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

// buildRoutingStatus turns the history into the status view, pairs by most runs first.
func buildRoutingStatus(workflowID, branch, head string, state *routingHistoryState, lines []routingRunLine) RoutingStatus {
	noTurnSkips, noTurnCapacities, recent := summarizeRoutingRunLines(lines)
	status := RoutingStatus{
		Workflow: workflowID, Branch: branch, Head: head, Generation: state.Generation, LastRun: state.LastRun,
		ResetAfterRun: state.ResetAfterRun, ReconciledThrough: state.ReconciledThrough, UnresolvedRuns: state.UnresolvedRuns,
		Unexplained: state.Unexplained, UnexplainedWindow: state.UnexplainedWindow, Updated: state.Updated, Note: routingObserveOnlyNote,
		NoTurnSkips: noTurnSkips, NoTurnCapacities: noTurnCapacities, Scopes: []RoutingScopeStatus{}, Recent: recent,
	}
	currentMode := latestRecordedMode(state.Generation, lines)
	coveragePending := state.ReconciledThrough == nil || *state.ReconciledThrough < state.LastRun || (state.UnresolvedRuns != nil && len(*state.UnresolvedRuns) > 0) || (state.UnexplainedWindow != nil && state.UnexplainedWindow.Legacy != nil && state.UnexplainedWindow.Legacy.Ambiguous)
	hasLiveScope, hasAllSuspended := false, false
	var primaryRecommendation string
	for _, name := range slices.Sorted(maps.Keys(state.Scopes)) {
		view := buildRoutingScopeStatus(name, state.Scopes[name], currentMode, state.Unexplained)
		if currentMode != "observe" && coveragePending {
			view.NextAction = "exploration requires verified save coverage; run gh aw routing reset if bounded reconciliation cannot resolve it"
		}
		hasAllSuspended = hasAllSuspended || view.AllSuspended
		scopeLive := currentMode == "live" || (currentMode == "" && view.LastRole != nil && *view.LastRole != "observe")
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
		status.Note = liveRoutingStatusNote(hasAllSuspended, state.Unexplained)
		if coveragePending {
			status.Note += " Warning: save reconciliation is incomplete or ambiguous; clearing the unexplained-run pause does not clear this coverage guard."
		}
	}
	return status
}

func latestRecordedMode(gen *routingGeneration, lines []routingRunLine) string {
	bestNum := int64(-1)
	bestMode := ""
	for _, line := range lines {
		if line.Mode == nil || *line.Mode == "" || line.Number <= 0 {
			continue
		}
		if line.Note != nil && (*line.Note == "older_definition" || *line.Note == "before_reset") {
			continue
		}
		if gen != nil {
			if line.Generation != nil && *line.Generation != gen.Hash {
				continue
			}
			if line.Number < gen.SinceRun {
				continue
			}
		}
		if line.Number >= bestNum {
			bestNum = line.Number
			bestMode = *line.Mode
		}
	}
	return bestMode
}

func liveRoutingStatusNote(hasAllSuspended bool, unexplained int64) string {
	switch {
	case hasAllSuspended:
		return "Warning: at least one scope served all_suspended on its last run; every candidate failing usually indicates a workflow issue rather than a model regression."
	case unexplained >= 2:
		return "Last recorded live run paused exploration with 2 or more unexplained runs in the 50-run sliding window; the unexplained-run pause clears automatically once fewer than 2 remain. Exploration also requires verified save coverage; run gh aw routing reset to clear both guards."
	default:
		return "Last recorded run used live routing learning; each scope shows its incumbent and next action if live learning remains enabled."
	}
}

func runRoutingStatus(ctx context.Context, api routingAPI, workflowID string, out io.Writer, jsonOutput bool) error {
	branch, err := routingBranch(workflowID)
	if err != nil {
		return err
	}
	head, err := api.BranchHead(ctx, branch)
	if err != nil {
		return err
	}
	if head == "" {
		return fmt.Errorf("no routing history for %s: %s does not exist. Set learning: observe under model-routing in the workflow and let it run", workflowID, branch)
	}
	state, err := readRoutingState(ctx, api, head, workflowID)
	if err != nil {
		return err
	}
	lines, err := readRoutingRuns(ctx, api, head)
	if err != nil {
		return err
	}
	status := buildRoutingStatus(workflowID, branch, head, state, lines)
	if jsonOutput {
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

func printRoutingStatus(w io.Writer, status RoutingStatus) error {
	var text strings.Builder
	line := func(parts ...string) {
		for _, part := range parts {
			text.WriteString(part)
		}
		text.WriteByte('\n')
	}
	line(console.FormatInfoMessage(fmt.Sprintf("Routing history for %s (%s)", status.Workflow, status.Branch)))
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
	liveActive := status.Recommendation != nil
	for _, scope := range status.Scopes {
		text.WriteString("\n")
		text.WriteString(routingScopeTable(scope, liveActive))
		if scope.NextAction != "" {
			line("  Next action: ", scope.NextAction)
		}
	}
	if recent := status.Recent; recent.Runs > 0 {
		line(formatRecentRoutingSummary(recent))
	}
	_, err := io.WriteString(w, text.String())
	return err
}

func formatRoutingUnexplained(unexplained int64, window *routingUnexplainedWindow) string {
	if window == nil {
		if unexplained > 0 {
			return fmt.Sprintf("%d (carried forward; clears automatically after %d verified runs or reset)", unexplained, routingUnexplainedWindowSize)
		}
		return fmt.Sprintf("0 in last %d runs", routingUnexplainedWindowSize)
	}
	details := []string{fmt.Sprintf("%d/%d verified runs tracked", len(window.Runs), routingUnexplainedWindowSize)}
	if len(window.Unverified) > 0 {
		details = append(details, fmt.Sprintf("%d unverified-definition", len(window.Unverified)))
	}
	if window.Legacy != nil && window.Legacy.Count > 0 {
		details = append(details, fmt.Sprintf("%d carried forward", window.Legacy.Count))
	}
	return fmt.Sprintf("%d in last %d runs (%s)", unexplained, routingUnexplainedWindowSize, strings.Join(details, ", "))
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

func routingScopeTable(scope RoutingScopeStatus, liveActive bool) string {
	title := scope.Scope
	switch {
	case scope.AllSuspended:
		title += " [ALL SUSPENDED]"
	case !liveActive && scope.LastRole != nil && *scope.LastRole == "observe":
		title += " (observe: ordinary pick)"
	case scope.Incumbent != nil:
		title += " (incumbent " + *scope.Incumbent + ")"
	}
	rows := make([][]string, 0, len(scope.Pairs))
	for _, pair := range scope.Pairs {
		suspended := "-"
		if pair.Suspended != nil {
			suspended = fmt.Sprintf("%d pending", pair.Suspended.Pending)
		}
		rows = append(rows, []string{pair.Pair, strconv.FormatInt(pair.Runs, 10), formatRoutingFloat(pair.Rate, "%.3f"),
			formatRoutingFloat(pair.Hopeful, "%.3f"), formatRoutingFloat(pair.Credits, "%.1f"), strconv.FormatInt(pair.Bills, 10),
			strconv.FormatInt(pair.Streak, 10), strconv.FormatInt(pair.Tests, 10), suspended})
	}
	return console.RenderTable(console.TableConfig{
		Title:    title,
		Headers:  []string{"Pair", "Runs", "Expected", "Hopeful", "Credits", "Bills", "Streak", "Tests", "Suspended"},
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
		workflowID := strings.TrimPrefix(branch, routingHistoryBranchPrefix)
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
		entry := RoutingHistoryListEntry{Workflow: workflowID, Branch: branch, Scopes: len(state.Scopes), LastRun: state.LastRun, Unexplained: state.Unexplained}
		for _, scope := range state.Scopes {
			entry.Pairs += len(scope.Pairs)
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
		fmt.Fprintln(os.Stderr, console.FormatInfoMessage("No routing histories found (branches matching "+routingHistoryBranchPrefix+"*)."))
		return nil
	}
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{entry.Workflow, strconv.Itoa(entry.Scopes), strconv.Itoa(entry.Pairs), strconv.FormatInt(entry.LastRun, 10),
			strconv.FormatInt(entry.Unexplained, 10), entry.UpdatedAt})
	}
	fmt.Fprint(os.Stderr, console.RenderTable(console.TableConfig{
		Title:    "Routing histories",
		Headers:  []string{"Workflow", "Scopes", "Pairs", "Last run", "Unexplained", "Updated"},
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
		return fmt.Errorf("no routing history for %s: %s does not exist", workflowID, branch)
	}
	state, err := readRoutingState(ctx, api, head, workflowID)
	if err != nil {
		return err
	}
	latest, err := api.LatestRunNumber(ctx, workflowID+".lock.yml")
	if err != nil {
		return err
	}
	content, err := encodeRoutingState(resetRoutingState(*state, latest, now.Format(time.RFC3339)))
	if err != nil {
		return err
	}
	commit, err := api.CommitFile(ctx, branch, head, "state.json", content, fmt.Sprintf("Reset the routing history after run %d", latest))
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
	args, err := repositoryAPIArgs(g.repo, "", "git/matching-refs/heads/"+escapeEndpoint(routingHistoryBranchPrefix), "--paginate", "--jq", ".[].ref")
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

func (g *ghRoutingAPI) CommitFile(ctx context.Context, branch, expectedHead, path string, content []byte, headline string) (string, error) {
	ownerRepo, host := repoutil.NormalizeRepoForAPI(g.repo)
	request, err := json.Marshal(map[string]any{
		"query": routingCommitMutation,
		"variables": map[string]any{"input": map[string]any{
			"branch":          map[string]string{"repositoryNameWithOwner": ownerRepo, "branchName": branch},
			"message":         map[string]string{"headline": headline},
			"expectedHeadOid": expectedHead,
			"fileChanges":     map[string]any{"additions": []map[string]string{{"path": path, "contents": base64.StdEncoding.EncodeToString(content)}}},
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
