package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/spf13/cobra"
)

func workPublicationSummary(published workqueue.Publication) map[string]any {
	summary := map[string]any{"committed": published.Committed, "recovered": published.Recovered, "request_id": published.RequestID, "head": published.Head}
	if published.CommitID != "" {
		summary["commit_id"] = published.CommitID
		summary["operations"] = published.Operations
	}
	return summary
}

func workCancelCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "cancel-work", Short: "Cancel exact available Work (claimed Work must be released first)",
		Args: cobra.NoArgs,
	}
	cmd.Flags().StringSlice("work-id", nil, "Exact Work IDs, comma-separated or repeated (maximum 256)")
	cmd.Flags().String("reason", "operator", "Cancellation reason: "+workQueueReasonList(protocol.WorkCancellationReasons))
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ids, _ := cmd.Flags().GetStringSlice("work-id")
		reason, _ := cmd.Flags().GetString("reason")
		if !slices.Contains(protocol.WorkCancellationReasons, reason) {
			return fmt.Errorf("reason_invalid: --reason must be one of %s", workQueueReasonList(protocol.WorkCancellationReasons))
		}
		ids = slices.Compact(slices.Sorted(slices.Values(ids)))
		if len(ids) < 1 || len(ids) > protocol.OperationsPerCommit || slices.Contains(ids, "") {
			return errors.New("--work-id requires 1..256 nonempty Work IDs")
		}
		published, err := workBranch(cmd).CancelWork(cmd.Context(), workActor(cmd), ids, reason, false)
		if err != nil {
			return err
		}
		if !published.Committed {
			return workPrint(cmd, workPublicationSummary(published), "Selected Work is already cancelled; nothing published")
		}
		return workPrint(cmd, workPublicationSummary(published), fmt.Sprintf("Cancelled %d Work (%s); request=%s", published.Operations, reason, published.RequestID))
	}
	return cmd
}

func workReleaseCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "release", Short: "Release a dispatch: return its open Claims' Work to the pool (or cancel it after max attempts)",
		Long: "Release a non-closed dispatch. Every open Claim is cancelled with the given\n" +
			"reason and its Work becomes available again with one more attempt; Work that\n" +
			"reaches its pool's max_attempts (from .github/workflows/aw.json, default 3) is\n" +
			"cancelled with attempts_exhausted. Running workflow runs are not stopped: a\n" +
			"late worker finds its Claims closed and cannot complete them.",
		Args: cobra.NoArgs,
	}
	cmd.Flags().String("dispatch-id", "", "Exact dispatch ID")
	cmd.Flags().String("reason", "operator", "Release reason: "+workQueueReasonList(protocol.ReleaseReasons))
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		dispatchID, _ := cmd.Flags().GetString("dispatch-id")
		reason, _ := cmd.Flags().GetString("reason")
		if dispatchID == "" {
			return errors.New("--dispatch-id is required")
		}
		if !slices.Contains(protocol.ReleaseReasons, reason) {
			return fmt.Errorf("reason_invalid: --reason must be one of %s", workQueueReasonList(protocol.ReleaseReasons))
		}
		published, err := workBranch(cmd).Release(cmd.Context(), workActor(cmd), dispatchID, reason, workMaxAttempts())
		if err != nil {
			return err
		}
		if !published.Committed {
			return workPrint(cmd, workPublicationSummary(published), "Dispatch is already closed; nothing published")
		}
		return workPrint(cmd, workPublicationSummary(published), fmt.Sprintf("Released dispatch %s (%s); request=%s", workQueueText(dispatchID), reason, published.RequestID))
	}
	return cmd
}

func workQueueReasonList(reasons []string) string {
	return fmt.Sprintf("%v", reasons)
}

func workSubmitCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "submit-work", Short: "Submit one Work item with the repository administrator role",
		Args: cobra.NoArgs,
		RunE: workRunSubmitCommand,
	}
	cmd.Flags().String("file", "", "JSON payload object path (- for stdin)")
	cmd.Flags().String("graph-id", "", "Nonempty graph namespace (when omitted: canonical payload SHA256)")
	cmd.Flags().String("node-key", "root", "Nonempty node identity inside its graph")
	cmd.Flags().String("pool", "default", "Scheduling pool")
	cmd.Flags().Int("priority", 3, "Priority 1..5 (1 is dispatched first)")
	cmd.Flags().String("worker-profile", "", "Worker profile: the worker workflow ID (required)")
	cmd.Flags().StringSlice("blocked-by", nil, "Work IDs this Work waits for, comma-separated or repeated (maximum 64); without --graph-id the Work joins the first one's graph, its pool unless --pool is set, and a payload-hash node key unless --node-key is set")
	return cmd
}

func workRunSubmitCommand(cmd *cobra.Command, _ []string) error {
	graph, _ := cmd.Flags().GetString("graph-id")
	key, _ := cmd.Flags().GetString("node-key")
	pool, _ := cmd.Flags().GetString("pool")
	priority, _ := cmd.Flags().GetInt("priority")
	profile, _ := cmd.Flags().GetString("worker-profile")
	blockedBy, _ := cmd.Flags().GetStringSlice("blocked-by")
	if cmd.Flags().Changed("graph-id") && graph == "" || key == "" {
		return errors.New("work_invalid: graph and node identities must be nonempty; omit --graph-id for the payload-hash default")
	}
	if profile == "" {
		return errors.New("work_invalid: --worker-profile is required (the worker workflow ID)")
	}
	if len(blockedBy) > 0 && !cmd.Flags().Changed("graph-id") {
		if !cmd.Flags().Changed("pool") {
			pool = ""
		}
		if !cmd.Flags().Changed("node-key") {
			key = ""
		}
	}
	payload, err := workReadInput(cmd)
	if err != nil {
		return err
	}
	var graphID *string
	if cmd.Flags().Changed("graph-id") {
		graphID = &graph
	}
	published, err := workBranch(cmd).SubmitWork(cmd.Context(), workActor(cmd), protocol.NewWorkRequest{
		Payload:       payload,
		GraphID:       graphID,
		NodeKey:       key,
		Pool:          pool,
		WorkerProfile: profile,
		Priority:      priority,
		BlockedBy:     blockedBy,
	})
	if err != nil {
		return err
	}
	if len(published.WorkIDs) != 1 {
		return errors.New("work_invalid: submit-work returned no Work ID")
	}
	workID := published.WorkIDs[0] //nolint:uncheckedsliceindex // len(published.WorkIDs) == 1 is checked above
	if !published.Committed {
		return workPrint(cmd, map[string]any{"work_id": workID, "created": false}, "Work "+workID+" already admitted")
	}
	return workPrint(cmd, map[string]any{"work_id": workID, "created": !published.Recovered, "publication": workPublicationSummary(published)}, "Admitted Work "+workID)
}

func workSubmitGraphCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use: "submit-graph", Short: "Atomically submit 1..256 Work operations with the repository administrator role",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			data, err := workReadInput(cmd)
			if err != nil {
				return err
			}
			published, err := workBranch(cmd).SubmitGraph(cmd.Context(), workActor(cmd), data)
			if err != nil {
				return err
			}
			if !published.Committed {
				return workPrint(cmd, workPublicationSummary(published), "Every graph node is already admitted")
			}
			return workPrint(cmd, workPublicationSummary(published), fmt.Sprintf("Admitted %d graph nodes atomically", published.Operations))
		},
	}
	cmd.Flags().String("file", "", "JSON array of v6 Work operations (- for stdin)")
	return cmd
}
