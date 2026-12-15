//go:build !js && !wasm

package workqueue

import "context"

// convertLedger converts the v3 or v5 ledger of current to v6 on b, publishing
// as administrator. A v3 conversion requires the compiled policy.
func convertLedger(ctx context.Context, b Branch, current Snapshot, administrator Actor, policy *PolicyEnv) error {
	return queueError("unsupported_protocol", "work queue protocol v6 required; the next dispatcher, producer or maintenance run converts the ledger")
}
