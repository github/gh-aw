package workqueue

import (
	"slices"
)

// v5 → v6 conversion (work_queue_convert_v5.cjs): a settled v5 ledger becomes a
// single v6 Checkpoint commit that preserves its records.

// ConvertV5Contents converts a settled v5 ledger to a v6 log of one Checkpoint
// line, as administrator actor at conversion time at.
func ConvertV5Contents(contents []byte, actor Actor, at int64) ([]byte, error) {
	records, err := parseRecords(contents)
	if err != nil {
		return nil, err
	}
	state, err := replayValuesVersion(records, 5)
	if err != nil {
		return nil, err
	}
	active := false
	for _, work := range state.Works {
		active = active || work.State == "claimed"
	}
	for _, claim := range state.Claims {
		active = active || claim.State == "open"
	}
	for _, dispatch := range state.Dispatches {
		active = active || dispatch.State != "closed"
	}
	if active {
		return nil, queueError("unsupported_protocol", "v5 conversion blocked by active Claims or Dispatches; allow v5 workers or maintenance to settle them before retrying")
	}
	for _, work := range state.Works {
		work.AdmittedAt = at
		if work.State == "available" {
			work.Deadline = ConversionDeadlineMinutes
		}
	}
	retained := map[string]struct{}{}
	for _, commit := range state.Transactions[max(0, len(state.Transactions)-RetainedRequests):] {
		retained[commit.Request.ID] = struct{}{}
	}
	// Inherited checkpoint IDs have no ordering metadata; use canonical ID order.
	inherited := make([]string, 0, len(state.Requests))
	for id := range state.Requests {
		inherited = append(inherited, id)
	}
	slices.Sort(inherited)
	for _, id := range inherited {
		if len(retained) >= RetainedRequests {
			break
		}
		retained[id] = struct{}{}
	}
	state.Requests = retained
	projection, err := SerializeProjection(state)
	if err != nil {
		return nil, err
	}
	request, err := NewRequest("checkpoint", actor, CheckpointParameters{PriorTip: state.Tip})
	if err != nil {
		return nil, err
	}
	operation, err := Op(CheckpointOperation{Kind: "Checkpoint", PriorTip: state.Tip, State: projection})
	if err != nil {
		return nil, err
	}
	commit := QueueCommit{Version: Version, ID: CommitID(nil, request.ID), Request: request, Actor: actor, At: at, Operations: []Operation{operation}}
	line, err := CanonicalValue(commit)
	if err != nil {
		return nil, err
	}
	result := append(line, '\n')
	// Validate both the full snapshot and its encoded size before attempting any write.
	if _, err := ReplayLedger(result); err != nil {
		return nil, err
	}
	return result, nil
}
