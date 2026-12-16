//go:build !js && !wasm

package workqueue

import "context"

// convertLedger converts the v3 or v5 ledger of current to v6 on b as
// administrator. A v3 conversion requires the compiled policy.
func convertLedger(ctx context.Context, b Branch, current Snapshot, administrator Actor, policy *PolicyEnv) error {
	if current.Protocol == 3 {
		if policy == nil {
			return queueError("policy_missing", "v3 conversion requires the compiled work queue policy")
		}
		_, err := convertV3Ledger(ctx, b, administrator, policy)
		return err
	}
	_, err := convertV5Ledger(ctx, b, administrator)
	return err
}

// previewConversion is the v6 Snapshot that converting the v3 or v5 ledger of
// current would publish, at current's Git head; it writes nothing.
func previewConversion(b Branch, current Snapshot, administrator Actor, policy *PolicyEnv) (Snapshot, error) {
	administrator.Role = "administrator"
	if err := validateActor(administrator); err != nil {
		return Snapshot{}, err
	}
	preview := Snapshot{Head: current.Head, Tree: current.Tree, Protocol: Version, State: NewProjection()}
	if current.Protocol == 3 {
		if policy == nil {
			return Snapshot{}, queueError("policy_missing", "v3 conversion requires the compiled work queue policy")
		}
		conversion, err := convertV3Contents(string(current.Data), administrator, policy, func(message string) { b.warnf("%s", message) }, b.now())
		if err != nil {
			return Snapshot{}, err
		}
		preview.Data, preview.State = conversion.Content, conversion.State
		return preview, nil
	}
	content, err := convertV5Contents(current.Data, administrator, b.now())
	if err != nil {
		return Snapshot{}, err
	}
	preview.Data = content
	if len(content) > 0 {
		if preview.State, err = ReplayLedger(content); err != nil {
			return Snapshot{}, err
		}
	}
	return preview, nil
}

// convertV3Ledger converts a v3 head in one commit whose Git parent is the v3
// head, so the archived v3 log stays reachable; false when the head is not v3.
func convertV3Ledger(ctx context.Context, b Branch, actor Actor, policy *PolicyEnv) (bool, error) {
	actor.Role = "administrator"
	if err := validateActor(actor); err != nil {
		return false, err
	}
	for range casAttempts {
		current, err := b.readLedger(ctx, true)
		if err != nil {
			return false, err
		}
		if current.Protocol != 3 {
			return false, nil
		}
		conversion, err := convertV3Contents(string(current.Data), actor, policy, func(message string) { b.warnf("%s", message) }, b.now())
		if err != nil {
			return false, err
		}
		if _, err := b.writeContent(ctx, current.Head, "", conversion.Content, "work queue: convert v3 ledger to v6"); err == nil {
			carried := 0
			for _, commit := range conversion.Commits {
				carried += len(commit.Operations)
			}
			b.infof("Work queue: converted the v3 ledger; carried %d available Work", carried)
			return true, nil
		}
	}
	return false, queueError("cas_exhausted", "work queue head changed during v3 conversion")
}

// convertV5Ledger converts a settled v5 head to one v6 Checkpoint commit; false
// when the head is not v5.
func convertV5Ledger(ctx context.Context, b Branch, actor Actor) (bool, error) {
	actor.Role = "administrator"
	if err := validateActor(actor); err != nil {
		return false, err
	}
	for range casAttempts {
		current, err := b.readLedger(ctx, true)
		if err != nil {
			return false, err
		}
		if current.Protocol != 5 {
			return false, nil
		}
		content, err := convertV5Contents(current.Data, actor, b.now())
		if err != nil {
			return false, err
		}
		if _, err := b.writeContent(ctx, current.Head, current.Tree, content, "work queue: convert v5 ledger to v6"); err == nil {
			b.infof("Work queue: converted the v5 ledger to v6")
			return true, nil
		}
	}
	return false, queueError("cas_exhausted", "work queue head changed during v5 conversion")
}
