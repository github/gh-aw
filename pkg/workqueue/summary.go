//go:build !js && !wasm

package workqueue

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/spf13/cobra"
)

// Conclusion step summary of queue activity between the activation snapshot and
// the conclusion read (`gh aw work-queue step summary`).

var summaryLog = logger.New("workqueue:summary")

var summaryStatePattern = regexp.MustCompile(`[^a-z_]`)

// summaryOperationKinds are the ledger operation kinds in protocol order, without Checkpoint.
var summaryOperationKinds = []string{"Work", "Observation", "Claim", "Dispatch", "Bound", "Completion", "ClaimCancellation", "WorkCancellation", "Release", "TrackerLink", "TrackerUpdate", "WorkSteer"}

func summaryStateTable(label string, before, after []string) []string {
	states := slices.Concat(before, after)
	slices.Sort(states)
	states = slices.Compact(states)
	count := func(values []string, state string) int {
		total := 0
		for _, value := range values {
			if value == state {
				total++
			}
		}
		return total
	}
	lines := []string{"| " + label + " state | At activation | At conclusion |", "| --- | ---: | ---: |"}
	for _, state := range states {
		lines = append(lines, fmt.Sprintf("| %s | %d | %d |", summaryStatePattern.ReplaceAllString(state, ""), count(before, state), count(after, state)))
	}
	return lines
}

func summaryWorkStates(state Projection) []string {
	states := make([]string, 0, len(state.Works))
	for _, work := range state.Works {
		states = append(states, work.State)
	}
	return states
}

func summaryClaimStates(state Projection) []string {
	states := make([]string, 0, len(state.Claims))
	for _, claim := range state.Claims {
		states = append(states, claim.State)
	}
	return states
}

// renderActivitySummary is the queue activity since the activation snapshot.
func renderActivitySummary(snapshot activationSnapshot, current Projection) string {
	before := snapshot.projection
	added := 0
	kinds := map[string]int{}
	for _, commit := range current.Transactions {
		if _, seen := before.Requests[commit.Request.ID]; seen {
			continue
		}
		added++
		for _, operation := range commit.Operations {
			kinds[summaryString(decodeOperation(operation)["kind"])]++
		}
	}
	open, unbound := 0, 0
	for _, dispatch := range current.Dispatches {
		if dispatch.State != "closed" {
			open++
			if dispatch.State != "bound" {
				unbound++
			}
		}
	}
	lines := []string{
		"### Work queue activity",
		"",
		fmt.Sprintf("%d Work nodes; %d new commits since activation; %d open dispatches (%d not yet bound to a run).", len(current.Works), added, open, unbound),
		"",
		"<details>",
		"<summary>Show queue decisions and Claim outcomes</summary>",
		"",
		"The activation view is immutable and may be stale. Conclusion reads the shared ledger; concurrent runs may account for some changes. Staged intents are not commits.",
		"",
	}
	lines = append(lines, summaryStateTable("Work", summaryWorkStates(before), summaryWorkStates(current))...)
	lines = append(lines, "")
	lines = append(lines, summaryStateTable("Claim", summaryClaimStates(before), summaryClaimStates(current))...)
	lines = append(lines, "", "| Activity since activation | Operations |", "| --- | ---: |")
	for _, kind := range summaryOperationKinds {
		lines = append(lines, fmt.Sprintf("| %s | %d |", kind, kinds[kind]))
	}
	worker := snapshot.envelope.Worker
	switch {
	case worker != nil:
		members, _ := worker["claims"].([]any)
		completed, cancelled := 0, 0
		for _, value := range members {
			member, _ := value.(object)
			if claim := current.Claims[fmt.Sprint(member["claim_id"])]; claim != nil {
				switch claim.State {
				case "completed":
					completed++
				case "cancelled":
					cancelled++
				}
			}
		}
		state := "unknown"
		if dispatch := current.Dispatches[fmt.Sprint(worker["dispatch_id"])]; dispatch != nil {
			state = dispatch.State
		}
		lines = append(lines, "", fmt.Sprintf("Assigned dispatch: %d completed, %d cancelled, %d open Claims; dispatch **%s**.", completed, cancelled, len(members)-completed-cancelled, state))
	case snapshot.envelope.Role == "observer":
		lines = append(lines, "", "This run is a read-only queue observer.")
	case snapshot.envelope.Role == "worker":
		lines = append(lines, "", "This worker's assignment was already settled at activation; it held no open Claim.")
	default:
		lines = append(lines, "", "This run has no worker assignment.")
	}
	lines = append(lines, "", "</details>", "", "", "")
	return strings.Join(lines, "\n")
}

// runSummaryStep is `work-queue step summary --snapshot <path>`.
func runSummaryStep(ctx context.Context, runtime *Runtime, cmd *cobra.Command) error {
	path, _ := cmd.Flags().GetString("snapshot")
	err := func() error {
		snapshot, err := loadActivationSnapshot(runtime.Env, path)
		if err != nil {
			return err
		}
		branch, err := runtime.Branch()
		if err != nil {
			return err
		}
		latest, err := branch.Read(ctx)
		if err != nil {
			return err
		}
		if len(latest.State.Transactions) == 0 {
			latest.State.Repository = ""
		}
		return runtime.Summary(renderActivitySummary(snapshot, latest.State) + RenderWorkQueue(latest.State, nil, latest.Head, branch.Name, runtime.Getenv("GITHUB_SERVER_URL")))
	}()
	if err == nil {
		return nil
	}
	runtime.Warning("Work queue activity is unavailable; the snapshot or the ledger could not be read.")
	if summaryErr := runtime.Summary("### Work queue activity\n\n<details>\n<summary>Show queue activity</summary>\n\nActivity is unavailable; no queue state is inferred from an unreadable ledger.\n\n</details>\n\n\n"); summaryErr != nil {
		return errors.Join(summaryErr, err)
	}
	logFailure(summaryLog, "summary.failed", err)
	//nolint:staticcheck // ST1005: message is byte-identical to the former JavaScript error, pinned by goldens.
	return errors.New("Failed to summarize work queue activity")
}
