//go:build !js && !wasm

package workqueue

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/spf13/cobra"
)

// Worker termination and agentics maintenance (`step terminate`, `step maintain`).

var runLog = logger.New("workqueue:run")

// maxClaimPrunesPerCheckpoint bounds Claim-branch deletions per checkpoint attempt.
const maxClaimPrunesPerCheckpoint = 32

// projectIssuesAfterRun projects Issues best-effort after a reconciler publication.
func projectIssuesAfterRun(ctx context.Context, runtime *runtime, policy *PolicyEnv) {
	if policy == nil || projectIssues == nil {
		return
	}
	client, err := runtime.GitHub(tokenQueue)
	if err != nil {
		logFailure(runLog, "issues.project.failed", err)
		runtime.Warning("Work queue Issue projection failed; maintenance retries it.")
		return
	}
	projectIssues(ctx, runtime, client, policy, nil)
}

// runTerminateStep is `work-queue step terminate`: release this run's Dispatch
// when it still holds an open Claim and was launched as this run or is bound to it.
func runTerminateStep(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
	policy, err := readPolicyEnv(runtime.Env)
	if err != nil {
		return err
	}
	event, err := runtime.Event()
	if err != nil {
		return err
	}
	inputs, _ := event["inputs"].(map[string]any)
	if _, present := inputs["work_queue_assignment"]; runtime.Getenv("GITHUB_EVENT_NAME") != "workflow_dispatch" || !present {
		return nil
	}
	resolved, err := resolveWorkQueueRuntime(event, "worker", false)
	if err != nil {
		return err
	}
	if resolved.Assignment == nil {
		return nil
	}
	dispatchID := resolved.Assignment.DispatchID
	if lifecycleStaged(runtime) {
		return nil
	}
	runID := contextRunID(runtime)
	owned := func(state Projection) bool {
		dispatch := state.Dispatches[dispatchID]
		if dispatch == nil || state.OpenClaim(dispatch) == nil {
			return false
		}
		if dispatch.State == "bound" {
			return dispatch.Run != nil && dispatch.Run.RunID == runID
		}
		return dispatch.Launch != nil && dispatch.Launch.RunID == runID
	}
	queue, err := runtime.OpenQueue("reconciler", policy)
	if err != nil {
		return err
	}
	latest, err := queue.Load(ctx)
	if err != nil {
		return err
	}
	if !owned(latest.State) {
		runLog.Printf("run.terminate.settled")
		return nil
	}
	published, err := queue.ReleaseAssignment(ctx, dispatchID, "worker_terminated", owned)
	if err != nil {
		return err
	}
	if published.Committed {
		runtime.Info(fmt.Sprintf("Work queue released dispatch %s: worker_terminated", dispatchID))
	}
	projectIssuesAfterRun(ctx, runtime, policy)
	return nil
}

// abandonedReason is the release reason of a Dispatch whose worker is gone, or
// "" to leave it open. A bound or launched Dispatch is judged by its run, a
// reserved one by the dispatcher attempt that reserved it.
func abandonedReason(ctx context.Context, client gitHub, owner, repo string, dispatch *DispatchState) (string, error) {
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/actions/runs/"
	var path string
	switch {
	case dispatch.State == "bound" && dispatch.Run != nil:
		path = base + jsNumberText(dispatch.Run.RunID)
	case dispatch.State != "bound" && dispatch.Launch != nil:
		path = base + jsNumberText(dispatch.Launch.RunID)
	default:
		path = base + jsNumberText(dispatch.ReservedBy.RunID) + "/attempts/" + strconv.Itoa(dispatch.ReservedBy.RunAttempt)
	}
	var run map[string]any
	if _, err := restjson(ctx, client, http.MethodGet, path, nil, &run, "X-GitHub-Api-Version", apiVersion); err != nil {
		if httpStatus(err) == http.StatusNotFound {
			return "run_missing", nil
		}
		return "", err
	}
	if run["status"] == "completed" {
		return "run_terminal", nil
	}
	return "", nil
}

// jsNumberText is String(Number(value)) for a decimal run ID.
func jsNumberText(value string) string {
	trimmed := strings.TrimLeft(value, "0")
	if trimmed == "" {
		return "0"
	}
	return trimmed
}

// observedRunEvidence is the judged run evidence of a Dispatch.
func observedRunEvidence(dispatch *DispatchState) string {
	data, _ := CanonicalValue(map[string]any{"state": dispatch.State, "run": dispatch.Run, "launch": dispatch.Launch})
	return string(data)
}

// claimPruneCandidate is one Claim branch a completed Claim recorded.
type claimPruneCandidate struct {
	claimID, ref, prefix, sha string
}

// claimPruneProgress persists across checkpoint compare-and-swap attempts.
type claimPruneProgress struct {
	attempts  int
	attempted map[string]bool
	completed map[string]bool
}

// orderedClaims returns Claims in the ledger's insertion order: the checkpoint's
// in key order, then later ones in Dispatch order.
func orderedClaims(state Projection) []*ClaimState {
	restored := checkpointRestoredKeys(state, "claims")
	claims := make([]*ClaimState, 0, len(state.Claims))
	seen := map[string]bool{}
	for _, id := range restored {
		if claim := state.Claims[id]; claim != nil {
			claims = append(claims, claim)
			seen[id] = true
		}
	}
	for _, dispatchID := range state.dispatchOrder {
		dispatch := state.Dispatches[dispatchID]
		if dispatch == nil {
			continue
		}
		if claim := state.Claims[dispatch.Claims[0]]; claim != nil && !seen[claim.ClaimID] {
			claims = append(claims, claim)
			seen[claim.ClaimID] = true
		}
	}
	return claims
}

// pruneClaimBranches deletes the Claim branches of completed Claims before a
// checkpoint drops their records; pending defers the checkpoint.
func pruneClaimBranches(ctx context.Context, runtime *runtime, branch Branch, policy *PolicyEnv, state Projection, retained map[string]*ClaimState, progress *claimPruneProgress) (bool, error) {
	repository, err := runtime.FullRepository()
	if err != nil {
		return false, err
	}
	if state.Repository != repository || policy.EffectScope != state.Repository {
		return false, nil
	}
	candidates := map[string]claimPruneCandidate{}
	for _, claim := range orderedClaims(state) {
		if _, kept := retained[claim.ClaimID]; claim.State != "completed" || kept {
			continue
		}
		work := state.Works[claim.WorkID]
		if work == nil || work.State != "completed" || work.ClaimID != claim.ClaimID || work.CompletionID != claim.TerminalCommitID {
			continue
		}
		var effects []map[string]any
		if decodeInto(rawJSONValue(claim.Effects), &effects) != nil || len(effects) == 0 || canonicalRaw(work.Effects) != canonicalRaw(claim.Effects) {
			continue
		}
		namespace := claimNamespace(claimIdentityRecord{DispatchID: claim.DispatchID, ClaimID: claim.ClaimID, WorkID: claim.WorkID, ClaimHandle: claim.Handle})
		for _, effect := range effects {
			resource, _ := effect["resource"].(map[string]any)
			prefix, prefixOK := resource["claim_ref_prefix"].(string)
			sha, shaOK := resource["id"].(string)
			if resource == nil || resource["repository"] != state.Repository || !prefixOK || !claimRefPrefixPattern.MatchString(prefix) ||
				resource["claim_ref"] != "refs/heads/"+prefix+"/claims/"+namespace || !shaOK {
				continue
			}
			ref, _ := resource["claim_ref"].(string)
			candidates[ref+"\x00"+sha] = claimPruneCandidate{claimID: claim.ClaimID, ref: ref, prefix: prefix, sha: sha}
		}
	}
	keys := make([]string, 0, len(candidates))
	for key := range candidates {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(left, right string) int {
		a, b := candidates[left], candidates[right]
		if c := strings.Compare(a.ref, b.ref); c != 0 {
			return c
		}
		return strings.Compare(a.sha, b.sha)
	})
	pending := false
	deleted := 0
	for _, key := range keys {
		candidate := candidates[key]
		if progress.attempted[key] {
			if !progress.completed[key] {
				pending = true
			}
			continue
		}
		matches, err := branch.ClaimRefMatches(ctx, candidate.ref, candidate.sha, candidate.prefix)
		if err != nil {
			return false, err
		}
		if !matches {
			progress.completed[key] = true
			continue
		}
		if progress.attempts >= maxClaimPrunesPerCheckpoint {
			pending = true
			continue
		}
		progress.attempts++
		progress.attempted[key] = true
		pruned, err := branch.PruneClaimRef(ctx, candidate.ref, candidate.sha, candidate.prefix)
		if err != nil {
			pending = true
			logFailure(runLog, "maintenance.prune.failed", err)
			runtime.Warning(fmt.Sprintf("Work queue maintenance could not prune a branch for Claim %s.", candidate.claimID))
			continue
		}
		if pruned {
			deleted++
		}
		progress.completed[key] = true
	}
	for _, key := range keys {
		if !progress.completed[key] {
			pending = true
		}
	}
	if pending && len(keys) > 0 {
		runtime.Warning("Work queue maintenance deferred its checkpoint; Claim branch cleanup remains pending.")
	}
	if !pending {
		runtime.Info(fmt.Sprintf("Work queue: pruned %d completed Claim branches", deleted))
	}
	return pending, nil
}

// rawJSONValue decodes raw JSON to a generic value (nil when absent).
func rawJSONValue(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	value, err := decodeStrict(raw)
	if err != nil {
		return nil
	}
	return value
}

// canonicalRaw is the canonical form of raw JSON ("" when absent).
func canonicalRaw(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	data, err := canonical(raw)
	if err != nil {
		return ""
	}
	return string(data)
}

// runMaintainStep is `work-queue step maintain`: convert a legacy head, release
// Dispatches whose worker is gone, checkpoint a long ledger and project Issues.
// Only conversion and checkpoint failures fail the job.
func runMaintainStep(ctx context.Context, runtime *runtime, cmd *cobra.Command) error {
	withIssues, _ := cmd.Flags().GetBool("project-issues")
	policy, err := readPolicyEnv(runtime.Env)
	if err != nil {
		return err
	}
	queue, err := runtime.OpenQueue("reconciler", policy)
	if err != nil {
		return err
	}
	latest, err := queue.Load(ctx)
	if err != nil {
		return err
	}
	owner, repo, err := runtime.Repository()
	if err != nil {
		return err
	}
	released := 0
	for _, dispatchID := range latest.State.dispatchOrder {
		dispatch := latest.State.Dispatches[dispatchID]
		if latest.State.OpenClaim(dispatch) == nil {
			continue
		}
		observed := observedRunEvidence(dispatch)
		client, err := runtime.GitHub(tokenQueue)
		var reason string
		if err == nil {
			reason, err = abandonedReason(ctx, client, owner, repo, dispatch)
		}
		if err != nil {
			logFailure(runLog, "maintenance.read.failed", err)
			runtime.Warning(fmt.Sprintf("Work queue maintenance could not read the judged run of dispatch %s; it stays open.", dispatchID))
			continue
		}
		if reason == "" {
			continue
		}
		unchanged := func(state Projection) bool {
			current := state.Dispatches[dispatchID]
			if current == nil || state.OpenClaim(current) == nil {
				return false
			}
			if observedRunEvidence(current) != observed {
				runLog.Printf("maintenance.release.stale")
				return false
			}
			return true
		}
		published, err := queue.ReleaseAssignment(ctx, dispatchID, reason, unchanged)
		if err != nil {
			logFailure(runLog, "maintenance.release.failed", err)
			runtime.Warning(fmt.Sprintf("Work queue maintenance could not release dispatch %s.", dispatchID))
			continue
		}
		if published.Committed {
			released++
		}
	}
	var before BeforeCheckpoint
	if policy != nil && policy.PruneClaimBranches {
		progress := &claimPruneProgress{attempted: map[string]bool{}, completed: map[string]bool{}}
		before = func(ctx context.Context, state Projection, retained map[string]*ClaimState) (bool, error) {
			return pruneClaimBranches(ctx, runtime, queue.Branch, policy, state, retained, progress)
		}
	}
	checkpoint, err := queue.Checkpoint(ctx, checkpointAfterLines, before)
	if err != nil {
		return err
	}
	if checkpoint.Checkpointed {
		runtime.Info(fmt.Sprintf("Work queue: checkpointed %d lines", checkpoint.Lines))
	}
	if withIssues {
		projectIssuesAfterRun(ctx, runtime, policy)
	}
	runLog.Printf("maintenance.complete released=%d checkpointed=%t", released, checkpoint.Checkpointed)
	return nil
}
