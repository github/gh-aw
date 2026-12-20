//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// Differential scenarios S6–S10 of the worker lifecycle: activation snapshot
// bind, finish (effects, failure notes, continuations), termination and
// maintenance (abandoned runs, checkpoint, Claim-branch pruning).

func init() {
	registerFakeRoute(http.MethodGet, `/repos/([^/]+)/([^/]+)/actions/runs/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		run, ok := f.object("runs")[request.Match[3]]
		if !ok {
			return notFound()
		}
		return http.StatusOK, run
	})
	registerFakeRoute(http.MethodGet, `/repos/([^/]+)/([^/]+)/actions/runs/([0-9]+)/attempts/([0-9]+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		run, ok := f.object("run_attempts")[request.Match[3]+"/"+request.Match[4]]
		if !ok {
			return notFound()
		}
		return http.StatusOK, run
	})

	scenarios["S6"] = scenarioSnapshotBind
	scenarios["S7"] = scenarioFinishEffects
	scenarios["S8"] = scenarioFinishFailureNote
	scenarios["S9"] = scenarioFinishContinuation
	scenarios["S9-depth"] = scenarioFinishContinuationDepth
	scenarios["S10"] = scenarioTerminateMaintain
	scenarios["S10-checkpoint"] = scenarioMaintainCheckpoint
}

// scenarioRun is a canned workflow_dispatch run of the worker workflow.
func scenarioRun(id int, status string) map[string]any {
	return map[string]any{"id": id, "repository": map[string]any{"full_name": scenarioRepository}, "path": testWorkerWorkflow + "@refs/heads/main", "event": "workflow_dispatch", "head_sha": testRevision, "status": status}
}

// assignmentEvent is the dispatched worker's event payload.
func assignmentEvent(dispatchID string) map[string]any {
	return map[string]any{"inputs": map[string]any{"work_queue_assignment": `{"version":6,"dispatch_id":"` + dispatchID + `"}`}}
}

// workerStepEnv is a worker job's environment for run runID; files are step-specific.
func workerStepEnv(runID, name string, extra map[string]string) map[string]string {
	env := map[string]string{
		"GITHUB_RUN_ID":                  runID,
		"GITHUB_WORKFLOW_REF":            scenarioRepository + "/" + testWorkerWorkflow + "@refs/heads/main",
		"GITHUB_EVENT_NAME":              "workflow_dispatch",
		"GH_AW_WORK_QUEUE_SNAPSHOT":      "$DIR/" + name + ".snapshot.json",
		"GH_AW_WORK_QUEUE_FINISH_INTENT": "$DIR/" + name + ".finish.jsonl",
		"GH_AW_WORK_QUEUE_EFFECTS":       "$DIR/" + name + ".effects.jsonl",
		"GH_AW_WORK_QUEUE_FAILURE_NOTES": "$DIR/" + name + ".notes.jsonl",
	}
	maps.Copy(env, extra)
	return env
}

func scenarioPolicy(t testing.TB, text string) any {
	var policy any
	require.NoError(t, json.Unmarshal([]byte(text), &policy))
	return policy
}

// scenarioPromptFiles installs the finish summary template where the step reads it.
func scenarioPromptFiles(t testing.TB, files map[string]string) map[string]string {
	template, err := os.ReadFile(filepath.Join("..", "..", "actions", "setup", "md", "work_queue_reconciliation_summary.md"))
	require.NoError(t, err)
	if files == nil {
		files = map[string]string{}
	}
	files["runner/gh-aw/prompts/work_queue_reconciliation_summary.md"] = string(template)
	return files
}

func finishIntentLine(handle, outcome string) string {
	return `{"claim_handle":"` + handle + `","outcome":"` + outcome + `","version":6}` + "\n"
}

func TestFinishWorkerOutcomeReporting(t *testing.T) {
	for _, tc := range []struct {
		outcome string
		warning bool
	}{
		{outcome: "completed"},
		{outcome: "failed", warning: true},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			var output bytes.Buffer
			runtime := &runtime{Env: map[string]string{}, Out: &output}
			require.NoError(t, reportFinishOutcome(runtime, tc.outcome))
			require.Equal(t, tc.outcome, runtime.Outputs["work_queue_outcome"])
			if tc.warning {
				require.Contains(t, output.String(), "::warning::Work queue Claim did not complete")
			} else {
				require.Empty(t, output.String())
			}
		})
	}

	for _, tc := range []struct {
		scenario string
		step     int
		outcome  string
	}{
		{"S7", 2, "completed"}, // completion with an effect
		{"S7", 5, "completed"}, // idempotent finish
		{"S8", 0, "failed"},    // no finish intent or staged output
		{"S8", 1, "failed"},    // invalid finish intent
		{"S8", 2, "failed"},    // explicit failure
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.scenario, tc.step), func(t *testing.T) {
			reports := runGoScenario(t, scenarios[tc.scenario](t))
			var report scenarioReport
			require.NoError(t, json.Unmarshal([]byte(reports[tc.step]), &report))
			require.Zero(t, report.Exit)
			require.Equal(t, tc.outcome, report.Outputs["work_queue_outcome"])
		})
	}
}

// lifecycleWorks submits n Work keyed w0…, dispatches them, and launches and
// binds the given dispatch indexes to runs base+index.
func lifecycleWorks(t testing.TB, count int, launched, bound []int) lifecycleFixture {
	works := make([]protocol.WorkDefinition, count)
	for index := range works {
		works[index] = testWork(t, fmt.Sprintf("w%d", index), nil)
	}
	log := testSubmit(t, nil, works...)
	log, decision := testDispatchNext(t, log, testDispatchParameters(nil))
	for _, index := range launched {
		log = testLaunch(t, log, decision.Dispatches[index], strconv.Itoa(500+index))
	}
	for _, index := range bound {
		log = testBind(t, log, decision.Dispatches[index], testWorker(strconv.Itoa(500+index), 1))
	}
	return newLifecycleFixture(t, log, decision.Dispatches)
}

// S6: activation snapshot bind (bind, rerun, observer, staged, unverified, reserved, settled).
func scenarioSnapshotBind(t testing.TB) scenario {
	fixture := lifecycleWorks(t, 5, []int{0, 1, 2, 4}, []int{4})
	log := appendTestCommit(t, fixture.log, testWorker("504", 1), "finish", protocol.DispatchIDParameters{DispatchID: fixture.dispatches[4]}, testFinishOperations(t, fixture.log, fixture.dispatches[4]))
	fixture = newLifecycleFixture(t, log, fixture.dispatches)
	d := fixture.dispatches
	worker := func(now int64, run, name string, dispatch string, extra map[string]string) scenarioStep {
		return scenarioStep{Entry: "snapshot", Now: now, Args: []string{"--require-assignment"}, Env: workerStepEnv(run, name, extra), Event: assignmentEvent(dispatch)}
	}
	return scenario{
		Ledger: fixture.ledger,
		GitHub: map[string]any{"runs": map[string]any{"500": scenarioRun(500, "in_progress"), "501": scenarioRun(501, "in_progress"), "502": scenarioRun(502, "in_progress")}},
		Steps: []scenarioStep{
			worker(10_000, "500", "bind", d[0], nil),
			worker(11_000, "500", "rebind", d[0], nil),
			{Entry: "snapshot", Now: 12_000, Env: map[string]string{"GH_AW_WORK_QUEUE_ROLE": "observer", "GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/observer.snapshot.json"}},
			worker(13_000, "501", "staged", d[1], map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}),
			worker(14_000, "503", "unverified", d[2], nil),
			worker(15_000, "503", "reserved", d[3], nil),
			worker(16_000, "504", "settled", d[4], nil),
			{Entry: "snapshot", Now: 17_000, Env: map[string]string{"GH_AW_WORK_QUEUE_ROLE": "dispatcher", "GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/conflict.snapshot.json"}, Event: assignmentEvent(d[0])},
			{Entry: "summary", Now: 18_000, Env: map[string]string{"GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/bind.snapshot.json"}},
			{Entry: "summary", Now: 19_000, Env: map[string]string{"GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/observer.snapshot.json"}},
			{Entry: "summary", Now: 20_000, Env: map[string]string{"GH_AW_WORK_QUEUE_SNAPSHOT": "$DIR/missing.snapshot.json"}},
		},
	}
}

// claimRefEffect is a recorded push effect on a Claim branch.
func claimRefEffect(prefix, namespace, sha string) map[string]any {
	return map[string]any{"kind": "push_to_branch", "resource": map[string]any{"repository": scenarioRepository, "id": sha, "claim_ref": "refs/heads/" + prefix + "/claims/" + namespace, "claim_ref_prefix": prefix}}
}

func scenarioEffectLines(handle string, effects []map[string]any) string {
	var lines strings.Builder
	for _, effect := range effects {
		line := map[string]any{"claim_handle": handle}
		maps.Copy(line, effect)
		data, _ := json.Marshal(line)
		lines.Write(data)
		lines.WriteByte('\n')
	}
	return lines.String()
}

// S7: finish completed with effects; bounded effects drop cleanup metadata, then all effects.
func scenarioFinishEffects(t testing.TB) scenario {
	fixture := lifecycleWorks(t, 3, []int{0, 1, 2}, []int{0, 1, 2})
	d := fixture.dispatches
	issue := map[string]any{"kind": "create_issue", "resource": map[string]any{"repository": scenarioRepository, "number": "7"}}
	metadata := make([]map[string]any, 25)
	for index := range metadata {
		metadata[index] = claimRefEffect("memory/notes", strings.Repeat("e", 64), fmt.Sprintf("%040x", index))
	}
	oversized := make([]map[string]any, 60)
	for index := range oversized {
		oversized[index] = map[string]any{"kind": "add_comment", "resource": map[string]any{"repository": scenarioRepository, "number": strconv.Itoa(index + 1)}}
	}
	finish := func(now int64, index int, name string, files map[string]string, extra map[string]string) scenarioStep {
		return scenarioStep{Entry: "finish", Now: now, Env: workerStepEnv(strconv.Itoa(500+index), name, extra), Event: assignmentEvent(d[index]), Files: scenarioPromptFiles(t, files)}
	}
	return scenario{
		Ledger: fixture.ledger,
		Steps: []scenarioStep{
			{Entry: "finish", Now: 9_000, Env: workerStepEnv("500", "unassigned", nil), Files: scenarioPromptFiles(t, nil)},
			finish(9_500, 0, "staged", map[string]string{"staged.finish.jsonl": finishIntentLine(fixture.handles[0], "completed")}, map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}),
			finish(10_000, 0, "effects", map[string]string{
				"effects.finish.jsonl":  finishIntentLine(fixture.handles[0], "completed"),
				"effects.effects.jsonl": scenarioEffectLines(fixture.handles[0], []map[string]any{issue}) + scenarioEffectLines("other", []map[string]any{issue}),
			}, nil),
			finish(11_000, 1, "metadata", map[string]string{
				"metadata.finish.jsonl":  finishIntentLine(fixture.handles[1], "completed"),
				"metadata.effects.jsonl": scenarioEffectLines(fixture.handles[1], metadata),
			}, nil),
			finish(12_000, 2, "oversized", map[string]string{
				"oversized.finish.jsonl":  finishIntentLine(fixture.handles[2], "completed"),
				"oversized.effects.jsonl": scenarioEffectLines(fixture.handles[2], oversized),
			}, nil),
			finish(13_000, 0, "again", map[string]string{"again.finish.jsonl": finishIntentLine(fixture.handles[0], "completed")}, nil),
			finish(14_000, 1, "badeffects", map[string]string{"badeffects.effects.jsonl": `{"kind":1}` + "\n"}, nil),
		},
	}
}

// S8: finish failed with a staged failure note, the attempts rule and invalid staged files.
func scenarioFinishFailureNote(t testing.TB) scenario {
	fixture := lifecycleWorks(t, 3, []int{0, 1, 2}, []int{0, 1, 2})
	d := fixture.dispatches
	policy := lifecyclePolicy(16, 3, false)
	finish := func(now int64, index int, name string, files map[string]string, extra map[string]string) scenarioStep {
		return scenarioStep{Entry: "finish", Now: now, Env: workerStepEnv(strconv.Itoa(500+index), name, extra), Event: assignmentEvent(d[index]), Files: scenarioPromptFiles(t, files)}
	}
	return scenario{
		Ledger: fixture.ledger,
		Policy: scenarioPolicy(t, policy),
		Steps: []scenarioStep{
			finish(10_000, 0, "noted", map[string]string{
				"noted.notes.jsonl": `{"claim_handle":"other","message":"Not this Claim"}` + "\n" + `{"claim_handle":"` + fixture.handles[0] + `","message":"First reason"}` + "\n" + `{"claim_handle":"` + fixture.handles[0] + `","message":"Could not reach the API"}` + "\n",
			}, map[string]string{"GH_AW_WORK_QUEUE_POLICY": lifecyclePolicy(16, 1, false)}),
			finish(11_000, 1, "invalid", map[string]string{
				"invalid.notes.jsonl":  "{not json}\n",
				"invalid.finish.jsonl": "not json\n",
			}, nil),
			finish(12_000, 2, "failed", map[string]string{
				"failed.finish.jsonl": finishIntentLine(fixture.handles[2], "failed"),
				"failed.notes.jsonl":  `{"claim_handle":"` + fixture.handles[2] + `","message":"   "}` + "\n",
			}, nil),
		},
	}
}

// continuationRequestFiles are the bound agent output of a routed request.
func continuationRequestFiles(name, message string) (map[string]string, string) {
	encoded, _ := protocol.MarshalJSON(message)
	output := `{"items":[{"type":"request_continuation","message":` + string(encoded) + `}],"errors":[]}`
	return map[string]string{name + ".agent_output.json": output}, protocol.Sha256Text(output)
}

func continuationReceiptValue(handle, claimID, message, status string) string {
	digest, _ := continuationMessageDigest(message)
	return `[{"claim_handle":"` + handle + `","claim_id":"` + claimID + `","message_sha256":"` + digest + `","status":"` + status + `"}]`
}

// S9: finish with a routed workqueue continuation: admitted child, pending limit, missing receipt, no output.
func scenarioFinishContinuation(t testing.TB) scenario {
	fixture := lifecycleWorks(t, 2, []int{0, 1}, []int{0, 1})
	d := fixture.dispatches
	message := "Audit page 2 of the docs"
	step := func(now int64, index int, name string, receipt bool, extra map[string]string) scenarioStep {
		files, sha := continuationRequestFiles(name, message)
		files[name+".finish.jsonl"] = finishIntentLine(fixture.handles[index], "completed")
		run := strconv.Itoa(500 + index)
		env := map[string]string{
			"GH_AW_CONTINUATION_ROUTE":    "workqueue",
			"GH_AW_CONTINUATION_EVIDENCE": run + ":1:" + sha,
			"GH_AW_AGENT_OUTPUT":          "$DIR/" + name + ".agent_output.json",
		}
		if receipt {
			env["GH_AW_WORK_QUEUE_CONTINUATIONS"] = continuationReceiptValue(fixture.handles[index], fixture.claims[index], message, "ready")
		}
		maps.Copy(env, extra)
		return scenarioStep{Entry: "finish", Now: now, Env: workerStepEnv(run, name, env), Event: assignmentEvent(d[index]), Files: scenarioPromptFiles(t, files)}
	}
	plain := scenarioStep{Entry: "finish", Now: 14_000, Env: workerStepEnv("501", "plain", map[string]string{"GH_AW_CONTINUATION_ROUTE": "workqueue"}), Event: assignmentEvent(d[1]), Files: scenarioPromptFiles(t, map[string]string{"plain.finish.jsonl": finishIntentLine(fixture.handles[1], "completed")})}
	return scenario{
		Ledger: fixture.ledger,
		Policy: scenarioPolicy(t, lifecyclePolicy(16, 3, false)),
		Steps: []scenarioStep{
			step(10_000, 0, "admitted", true, nil),
			step(11_000, 1, "limited", true, map[string]string{"GH_AW_WORK_QUEUE_POLICY": lifecyclePolicy(1, 3, false)}),
			step(12_000, 1, "unreceipted", false, nil),
			step(13_000, 1, "mismatched", true, map[string]string{"GH_AW_CONTINUATION_ROUTE": "issue"}),
			plain,
		},
	}
}

// S9-depth: a continuation child with no hops left completes with a depth_limit receipt.
func scenarioFinishContinuationDepth(t testing.TB) scenario {
	fixture := continuationParentFixture(t)
	message := "Audit page 3 of the docs"
	files, sha := continuationRequestFiles("depth", message)
	files["depth.finish.jsonl"] = finishIntentLine(fixture.handles[0], "completed")
	env := map[string]string{
		"GH_AW_CONTINUATION_ROUTE":       "workqueue",
		"GH_AW_CONTINUATION_MAX_DEPTH":   "4",
		"GH_AW_CONTINUATION_EVIDENCE":    "600:1:" + sha,
		"GH_AW_AGENT_OUTPUT":             "$DIR/depth.agent_output.json",
		"GH_AW_WORK_QUEUE_CONTINUATIONS": continuationReceiptValue(fixture.handles[0], fixture.claims[0], message, "depth_limit"),
	}
	return scenario{
		Ledger: fixture.ledger,
		Policy: scenarioPolicy(t, lifecyclePolicy(16, 3, false)),
		Steps:  []scenarioStep{{Entry: "finish", Now: 10_000, Env: workerStepEnv("600", "depth", env), Event: assignmentEvent(fixture.dispatches[0]), Files: scenarioPromptFiles(t, files)}},
	}
}

// S10: worker termination and maintenance of abandoned Dispatches.
func scenarioTerminateMaintain(t testing.TB) scenario {
	fixture := lifecycleWorks(t, 5, []int{0, 1, 2, 3}, []int{0, 1})
	d := fixture.dispatches
	terminate := func(now int64, run string, dispatch string, extra map[string]string) scenarioStep {
		return scenarioStep{Entry: "terminate", Now: now, Env: workerStepEnv(run, "terminate", extra), Event: assignmentEvent(dispatch)}
	}
	return scenario{
		Ledger: fixture.ledger,
		Policy: scenarioPolicy(t, lifecyclePolicy(16, 1, false)),
		GitHub: map[string]any{
			"runs":         map[string]any{"500": scenarioRun(500, "in_progress"), "502": scenarioRun(502, "completed"), "503": scenarioRun(503, "in_progress")},
			"run_attempts": map[string]any{"100/1": map[string]any{"id": 100, "status": "in_progress"}},
			"fail":         []any{map[string]any{"method": "GET", "route": "/repos/owner/repo/actions/runs/503", "status": 500, "times": 1}},
		},
		Steps: []scenarioStep{
			terminate(10_000, "501", d[0], nil),
			terminate(11_000, "500", d[0], map[string]string{"GITHUB_EVENT_NAME": "push"}),
			terminate(12_000, "503", d[3], map[string]string{"GH_AW_SAFE_OUTPUTS_STAGED": "true"}),
			terminate(13_000, "500", d[0], nil),
			terminate(14_000, "500", d[0], nil),
			{Entry: "maintain", Now: 20_000, Args: []string{"--project-issues"}},
			{Entry: "maintain", Now: 21_000, Args: []string{"--project-issues"}},
		},
	}
}

// S10-checkpoint: maintenance prunes completed Claim branches before
// checkpointing a long ledger; a failed deletion defers the checkpoint.
func scenarioMaintainCheckpoint(t testing.TB) scenario {
	fixture := lifecycleWorks(t, 3, []int{0, 1, 2}, []int{0, 1, 2})
	log := fixture.log
	state, err := protocol.Replay(log)
	require.NoError(t, err)
	refs := map[string]any{}
	for index, dispatchID := range fixture.dispatches[:2] {
		claim := state.Claims[state.Dispatches[dispatchID].Claims[0]]
		namespace := claimNamespace(claimIdentityRecord{DispatchID: claim.DispatchID, ClaimID: claim.ClaimID, WorkID: claim.WorkID, ClaimHandle: claim.Handle})
		sha := fmt.Sprintf("%040x", 0xa0+index)
		effects, err := json.Marshal([]any{claimRefEffect("memory/notes", namespace, sha)})
		require.NoError(t, err)
		completion := mustOps(t, protocol.CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: effects})
		log = appendTestCommit(t, log, testWorker(strconv.Itoa(500+index), 1), "finish", protocol.DispatchIDParameters{DispatchID: dispatchID}, completion)
		advertised := sha
		if index == 1 {
			advertised = fmt.Sprintf("%040x", 0xff)
		}
		refs["heads/memory/notes/claims/"+namespace] = advertised
	}
	current, err := protocol.Replay(log)
	require.NoError(t, err)
	for index := 0; len(log) <= protocol.CheckpointAfterLines+2; index++ {
		work := testWork(t, fmt.Sprintf("filler%d", index), nil)
		request, err := protocol.NewRequest("submit", testProducer, protocol.WorkIDsParameters{WorkIDs: []string{work.WorkID}})
		require.NoError(t, err)
		commit := protocol.BuildCommit(current, testProducer, request, mustOps(t, work), 1)
		current, err = protocol.AppendCommit(current, commit)
		require.NoError(t, err)
		log = append(log, commit)
	}
	first := state.Claims[state.Dispatches[fixture.dispatches[0]].Claims[0]]
	namespace := claimNamespace(claimIdentityRecord{DispatchID: first.DispatchID, ClaimID: first.ClaimID, WorkID: first.WorkID, ClaimHandle: first.Handle})
	data, err := protocol.Serialize(log)
	require.NoError(t, err)
	return scenario{
		Ledger: string(data),
		Policy: scenarioPolicy(t, lifecyclePolicy(4096, 3, true)),
		GitHub: map[string]any{
			"refs":         refs,
			"runs":         map[string]any{"502": scenarioRun(502, "in_progress")},
			"run_attempts": map[string]any{},
			"fail":         []any{map[string]any{"method": "DELETE", "route": "/repos/owner/repo/git/refs/heads/memory/notes/claims/" + namespace + "?sha=" + fmt.Sprintf("%040x", 0xa0), "status": 500, "times": 1}},
		},
		Steps: []scenarioStep{
			{Entry: "maintain", Now: 20_000, Args: []string{"--project-issues"}},
			{Entry: "maintain", Now: 21_000, Args: []string{"--project-issues"}},
			{Entry: "maintain", Now: 22_000, Args: []string{"--project-issues"}},
		},
	}
}

// TestFinishContinuationAdmissionHook runs the routed finish of S9 under global
// safe-output authorization: without Node it fails closed and publishes
// nothing; with an authorizer it admits the successor and records the outcome.
func TestFinishContinuationAdmissionHook(t *testing.T) {
	base := scenarioFinishContinuation(t)
	authorizer := "runner/gh-aw/actions/continuation_admission_authorizer.cjs"
	step := base.Steps[0]
	step.Env["GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG"] = `{"authorization":{"endpoint":"https://authority.example/decide"}}`
	step.Files[authorizer] = "// replaced by the fake Node executable\n"

	t.Run("unavailable", func(t *testing.T) {
		sc := base
		missing := step
		missing.Env = maps.Clone(step.Env)
		missing.Env["GH_AW_NODE"] = filepath.Join(t.TempDir(), "missing-node")
		sc.Steps = []scenarioStep{missing}
		var report scenarioReport
		require.NoError(t, json.Unmarshal([]byte(runGoScenario(t, sc)[0]), &report))
		require.Equal(t, 1, report.Exit)
		require.Equal(t, base.Ledger, report.Ledger)
	})

	t.Run("admitted", func(t *testing.T) {
		directory := t.TempDir()
		record := filepath.Join(directory, "record.log")
		node := filepath.Join(directory, "node")
		script := "#!/bin/sh\ncat > /dev/null\nif [ \"$2\" = authorize ]; then\n  echo '{\"ok\":true,\"result\":{\"decision\":{\"state\":\"allowed\"},\"digest\":\"d\",\"evidencePath\":\"" + filepath.Join(directory, "evidence.json") + "\",\"remaining_validity_ms\":60000}}'\nelse\n  echo \"$2\" >> " + record + "\n  echo '{\"ok\":true,\"result\":{\"evidenceRecorded\":true}}'\nfi\n"
		require.NoError(t, os.WriteFile(node, []byte(script), 0o755))
		sc := base
		admitted := step
		admitted.Env = maps.Clone(step.Env)
		admitted.Env["GH_AW_NODE"] = node
		sc.Steps = []scenarioStep{admitted}
		var report scenarioReport
		require.NoError(t, json.Unmarshal([]byte(runGoScenario(t, sc)[0]), &report))
		require.Equal(t, 0, report.Exit)
		require.Contains(t, report.Ledger, `"kind":"Work"`)
		data, err := os.ReadFile(record)
		require.NoError(t, err)
		require.Equal(t, "record\n", string(data))
	})

	t.Run("expired", func(t *testing.T) {
		directory := t.TempDir()
		record := filepath.Join(directory, "commands.log")
		node := filepath.Join(directory, "node")
		script := "#!/bin/sh\ncat > /dev/null\necho \"$2\" >> " + record + "\nif [ \"$2\" = authorize ]; then\n  echo '{\"ok\":true,\"result\":{\"decision\":{\"state\":\"allowed\"},\"digest\":\"d\",\"evidencePath\":\"" + filepath.Join(directory, "evidence.json") + "\",\"remaining_validity_ms\":-1000}}'\nelse\n  echo '{\"ok\":true,\"result\":{}}'\nfi\n"
		require.NoError(t, os.WriteFile(node, []byte(script), 0o755))
		sc := base
		expired := step
		expired.Env = maps.Clone(step.Env)
		expired.Env["GH_AW_NODE"] = node
		sc.Steps = []scenarioStep{expired}
		var report scenarioReport
		require.NoError(t, json.Unmarshal([]byte(runGoScenario(t, sc)[0]), &report))
		require.Equal(t, 1, report.Exit)
		require.Equal(t, base.Ledger, report.Ledger)
		data, err := os.ReadFile(record)
		require.NoError(t, err)
		require.Equal(t, "authorize\nexpire\nrecord\n", string(data))
	})

	t.Run("authorizer error code", func(t *testing.T) {
		node := filepath.Join(t.TempDir(), "node")
		script := "#!/bin/sh\ncat > /dev/null\necho '{\"ok\":false,\"error\":{\"code\":\"denied\",\"message\":\"ERR_SAFE_OUTPUT_AUTHORIZATION: denied\"}}'\n"
		require.NoError(t, os.WriteFile(node, []byte(script), 0o755))
		rt := &runtime{Env: map[string]string{"GH_AW_NODE": node, "RUNNER_TEMP": t.TempDir()}, Out: io.Discard}
		require.NoError(t, os.MkdirAll(filepath.Dir(authorizerScript(rt.Env)), 0o755))
		require.NoError(t, os.WriteFile(authorizerScript(rt.Env), nil, 0o644))
		_, err := runContinuationAuthorizer(t.Context(), rt, "authorize", object{})
		require.Equal(t, "denied", protocol.ErrorCode(err))
		require.Contains(t, err.Error(), "ERR_SAFE_OUTPUT_AUTHORIZATION: denied")
	})
}
