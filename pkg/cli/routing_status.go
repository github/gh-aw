package cli

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	routingRecentRuns      = 20
	routingObserveOnlyNote = "Last recorded run used legacy observe mode and did not change model selection. Set adaptive: true under model-routing to enable adaptive routing."

	RoutingVerdictWin                = "win"
	RoutingVerdictLoss               = "loss"
	RoutingVerdictExcusedEnvironment = "excused_environment"
	RoutingVerdictOtherUncounted     = "other_uncounted"
)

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
		return fmt.Sprintf("unexplained-run pause (2+ unexplained runs in the last %d; clears automatically once fewer than 2 remain; exploration also requires verified save coverage, or run gh aw routing reset)", routingUnexplainedWindowSize)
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
		return fmt.Sprintf("The unexplained-run count pauses exploration. With the %d-run sliding window, the pause clears automatically once fewer than 2 remain. Exploration also requires verified save coverage; run gh aw routing reset to clear both guards.", routingUnexplainedWindowSize)
	}
	return "Last recorded run used adaptive routing; each scope shows its incumbent and next action if adaptive routing remains enabled."
}
