//go:build !js && !wasm

package workqueue

// launchReceipt is the launch outcome of one committed Dispatch.
type launchReceipt struct {
	DispatchID string `json:"dispatch_id"`
	State      string `json:"state"`
	Reason     string `json:"reason,omitempty"`
}

// DispatchOutcome is the dispatch count and launches of a dispatch_next receipt.
type DispatchOutcome struct {
	Dispatches int             `json:"dispatches"`
	Launches   []launchReceipt `json:"launches"`
}
