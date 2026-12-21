package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/github/gh-aw/pkg/workflow"
)

const (
	routingStateVersion          = 3
	routingUnexplainedWindowSize = 10
	// v3 branches written before the window shrank hold up to 50 entries; status still reads them
	// and evaluates only the newest routingUnexplainedWindowSize, matching the JS readers.
	routingUnexplainedWindowReadLimit = 50
)

// routingHistoryState is state.json, version 3. Fields keep the history's order.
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

// Runs tracks the newest 10 eligible first-attempt runs above reset_after_run.
type routingUnexplainedWindow struct {
	Runs    []int64 `json:"runs"`
	Charged []int64 `json:"charged"`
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
	var rawTop map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawTop); err != nil {
		return nil, fmt.Errorf("state.json is not valid JSON: %w", err)
	}
	var rawV int
	var rawWorkflow string
	if json.Unmarshal(rawTop["v"], &rawV) != nil || rawV != routingStateVersion ||
		json.Unmarshal(rawTop["workflow"], &rawWorkflow) != nil || rawWorkflow != workflowID {
		return nil, fmt.Errorf("state.json is not a version %d routing history for %s; inspect the routing history branch or update gh aw", routingStateVersion, workflowID)
	}
	if rawWinData, ok := rawTop["unexplained_window"]; ok && !bytes.Equal(bytes.TrimSpace(rawWinData), []byte("null")) {
		var rawWin map[string]json.RawMessage
		if err := json.Unmarshal(rawWinData, &rawWin); err != nil {
			return nil, fmt.Errorf("state.json contains invalid unexplained_window for %s: %w", workflowID, err)
		}
		if _, retired := rawWin["unverified"]; retired {
			return nil, fmt.Errorf("state.json contains retired unexplained_window.unverified for %s; inspect the routing history branch or restore a known-good state", workflowID)
		}
	}
	var state routingHistoryState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("state.json is not valid JSON: %w", err)
	}
	state.V = rawV
	state.Workflow = rawWorkflow
	if window := state.UnexplainedWindow; window != nil {
		if !validRoutingUnexplainedWindow(window, state.ResetAfterRun) {
			return nil, fmt.Errorf("state.json contains invalid unexplained_window for %s; inspect the routing history branch or restore a known-good state", workflowID)
		}
		if len(window.Runs) > routingUnexplainedWindowSize {
			runs := window.Runs[len(window.Runs)-routingUnexplainedWindowSize:]
			start, _ := slices.BinarySearch(window.Charged, runs[0])
			state.UnexplainedWindow = &routingUnexplainedWindow{Runs: runs, Charged: window.Charged[start:]}
		}
		state.Unexplained = int64(len(state.UnexplainedWindow.Charged))
	}
	return &state, nil
}

func validRoutingUnexplainedWindow(window *routingUnexplainedWindow, resetAfterRun int64) bool {
	validRunNumbers := func(numbers []int64) bool {
		if numbers == nil || len(numbers) > routingUnexplainedWindowReadLimit {
			return false
		}
		prev := max(0, resetAfterRun)
		for _, number := range numbers {
			if number <= prev || number > 1<<53-1 {
				return false
			}
			prev = number
		}
		return true
	}
	if !validRunNumbers(window.Runs) || !validRunNumbers(window.Charged) {
		return false
	}
	for _, number := range window.Charged {
		if _, found := slices.BinarySearch(window.Runs, number); !found {
			return false
		}
	}
	return true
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
