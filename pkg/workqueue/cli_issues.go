//go:build !js && !wasm

package workqueue

import (
	"context"

	"github.com/spf13/cobra"
)

func init() {
	registerStep(stepSpec{
		name:  "issue-event",
		short: "Cancel or steer Work from a trusted Issue event, then project Issues",
		run: func(ctx context.Context, runtime *Runtime, _ *cobra.Command) error {
			return HandleIssueEvent(ctx, runtime)
		},
	})
}
