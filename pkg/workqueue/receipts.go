//go:build !js && !wasm

package workqueue

import (
	"fmt"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// launchReceipt is the launch outcome of one committed Dispatch.
type launchReceipt struct {
	DispatchID string `json:"dispatch_id"`
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
}

// controlReceipt is the outcome of one staged control intent. Dispatch
// receipts carry their dispatch count and launches.
type controlReceipt struct {
	IntentID  any    `json:"intent_id,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	CommitID  string `json:"commit_id,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	*DispatchOutcome
}

// DispatchOutcome is the dispatch count and launches of a dispatch_next receipt.
type DispatchOutcome struct {
	Dispatches int             `json:"dispatches"`
	Launches   []launchReceipt `json:"launches"`
}

// controlResult is the `work_queue_requests` output. Only blocked intents fail
// the step; a failed launch returned its Work to the pool and is a successful
// control outcome.
type controlResult struct {
	Version             int              `json:"version"`
	Success             bool             `json:"success"`
	Status              string           `json:"status"`
	Receipts            []controlReceipt `json:"receipts"`
	RemainingDispatches int              `json:"remaining_dispatches"`
	Summary             string           `json:"summary"`
}

// blockedReceipt is the receipt of an intent that committed nothing; a nil
// intentID omits intent_id.
func blockedReceipt(reason string, intentID any) controlReceipt {
	return controlReceipt{IntentID: intentID, Status: "blocked", Reason: reason}
}

// dispatchCount is the receipt's dispatch count, 0 without one.
func (receipt controlReceipt) dispatchCount() int {
	if receipt.DispatchOutcome == nil {
		return 0
	}
	return receipt.Dispatches
}

// newControlResult builds the control result and its step summary.
func newControlResult(receipts []controlReceipt, remaining int) controlResult {
	if receipts == nil {
		receipts = []controlReceipt{}
	}
	blocked := []controlReceipt{}
	launches := []launchReceipt{}
	for _, receipt := range receipts {
		if receipt.Status == "blocked" {
			blocked = append(blocked, receipt)
		}
		if receipt.DispatchOutcome != nil {
			launches = append(launches, receipt.Launches...)
		}
	}
	started := 0
	for _, launch := range launches {
		if launch.State == "started" {
			started++
		}
	}
	status, title := "committed", "Committed"
	if len(blocked) > 0 {
		status, title = "blocked", "Blocked"
	}
	lines := []string{
		"## Work queue controls",
		"",
		"Status: **" + title + "**",
		"",
		fmt.Sprintf("- Committed requests: %d", len(receipts)-len(blocked)),
		fmt.Sprintf("- Blocked intents: %d", len(blocked)),
		fmt.Sprintf("- Started launches: %d", started),
		fmt.Sprintf("- Failed launches returned to the pool: %d", len(launches)-started),
	}
	for _, receipt := range blocked {
		lines = append(lines, "- Blocked (`"+receipt.Reason+"`): "+controlErrorExplanation(receipt.Reason))
	}
	for _, launch := range launches {
		if launch.State == "launch_failed" {
			lines = append(lines, "- Launch of `"+launch.DispatchID+"` failed (`"+launch.Reason+"`); its Work is available again.")
		}
	}
	return controlResult{Version: protocol.Version, Success: len(blocked) == 0, Status: status, Receipts: receipts, RemainingDispatches: remaining, Summary: strings.Join(lines, "\n")}
}

// controlFailure is the step failure of an unsuccessful control result.
func controlFailure(receipts []controlReceipt) string {
	if slices.ContainsFunc(receipts, func(receipt controlReceipt) bool { return receipt.Reason == "work_queue_dispatcher_intents_missing" }) {
		return "Work queue dispatcher produced no control intents; inspect the preparation step and tool-denial logs."
	}
	reasons := []string{}
	for _, receipt := range receipts {
		if receipt.Status == "blocked" && !slices.Contains(reasons, receipt.Reason) {
			reasons = append(reasons, receipt.Reason)
		}
	}
	return "Work queue controls blocked: " + strings.Join(reasons, ", ") + ". Inspect the work_queue_requests output and step summary."
}
