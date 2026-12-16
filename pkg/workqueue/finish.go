//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/spf13/cobra"
)

// Finish step (`gh aw work-queue step finish`): publish one `finish` commit for
// this run's Dispatch and set work_queue_outcome.

var claimsLog = logger.New("workqueue:claims")

const (
	// maxEffectsFileBytes bounds the effects file read by the finish step.
	maxEffectsFileBytes = 1024 * 1024
	// defaultFailureNotesPath holds the failure notes Process Safe Outputs staged.
	defaultFailureNotesPath = "/tmp/gh-aw/work-queue.failure-notes.jsonl"
	// maxFailureNotesFileBytes bounds the failure-notes file.
	maxFailureNotesFileBytes = 64 * 1024
)

// failureNoteFields maps Claim-scoped output types that state why a worker did
// not complete its task to the field holding the text.
var failureNoteFields = map[string]string{"noop": "message", "report_incomplete": "reason", "report_missing_tool": "reason", "report_missing_data": "reason"}

// defaultFinishIntentPath is the staged finish intents file of this runner.
func defaultFinishIntentPath(env map[string]string) string {
	temp := env["RUNNER_TEMP"]
	if temp == "" {
		temp = "/tmp"
	}
	return filepath.Join(temp, "gh-aw", "safeoutputs", "work-queue", "work-queue.finish.jsonl")
}

func finishIntentPath(env map[string]string) string {
	if path := env["GH_AW_WORK_QUEUE_FINISH_INTENT"]; path != "" {
		return path
	}
	return defaultFinishIntentPath(env)
}

func failureNotesPath(env map[string]string) string {
	if path := env["GH_AW_WORK_QUEUE_FAILURE_NOTES"]; path != "" {
		return path
	}
	return defaultFailureNotesPath
}

// canonicalLength is the UTF-8 length of a value's canonical JSON.
func canonicalLength(value any) int {
	data, err := canonicalGeneric(value)
	if err != nil {
		return 0
	}
	return len(data)
}

// cancellationMessage returns text as a valid cancellation message: whitespace
// runs collapsed, shortened with … to fit; false when nothing valid remains.
func cancellationMessage(text string) (string, bool) {
	var flat strings.Builder
	space := false
	for _, r := range text {
		if isSpace(r) {
			space = true
			continue
		}
		if space && flat.Len() > 0 {
			flat.WriteByte(' ')
		}
		space = false
		flat.WriteRune(r)
	}
	message := flat.String()
	chars := []rune(message)
	for end := min(len(chars), cancellationMessageBytes); canonicalLength(message) > cancellationMessageBytes; end-- {
		message = strings.TrimRightFunc(string(chars[:end]), isSpace) + "…"
	}
	if validateCancellationMessage(message) != nil {
		return "", false
	}
	return message, true
}

// failureNote is the worker's stated reason among one Claim's scoped outputs:
// the text of the last noop/report_* item, or none when it carries no usable text.
func failureNote(messages []any) (string, bool) {
	for _, message := range slices.Backward(messages) {
		item, _ := message.(object)
		kind, _ := item["type"].(string)
		field, ok := failureNoteFields[kind]
		if !ok {
			continue
		}
		value, ok := item[field].(string)
		if !ok {
			return "", false
		}
		return cancellationMessage(value)
	}
	return "", false
}

// stageFailureNote stages a failed Claim's stated reason for the finish step.
func stageFailureNote(handle string, messages []any, filename string) (bool, error) {
	message, ok := failureNote(messages)
	if !ok {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(filename), constants.DirPermPublic); err != nil {
		return false, err
	}
	line, err := CanonicalValue(map[string]string{"claim_handle": handle, "message": message})
	if err != nil {
		return false, err
	}
	file, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, constants.FilePermPublic)
	if err != nil {
		return false, err
	}
	_, err = file.Write(append(line, '\n'))
	return true, errors.Join(err, file.Close())
}

// readFailureNotes returns staged failure notes by Claim handle; the later line
// wins. An invalid file records no reason.
func readFailureNotes(filename string, runtime *runtime) map[string]string {
	notes := map[string]string{}
	info, err := os.Lstat(filename)
	if err != nil {
		return notes
	}
	fail := func(err error) map[string]string {
		runtime.Warning("Work queue failure notes are invalid; no reason is recorded: " + err.Error())
		return map[string]string{}
	}
	if !info.Mode().IsRegular() || info.Size() > maxFailureNotesFileBytes {
		return fail(fmt.Errorf("the file is not a regular file of at most %d bytes", maxFailureNotesFileBytes))
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return fail(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if isBlank(line) {
			continue
		}
		value, err := decodeStrict([]byte(line))
		if err != nil {
			return fail(err)
		}
		entry, err := closed(value, []string{"claim_handle", "message"}, nil, "failure note", "request_invalid")
		if err != nil {
			return fail(err)
		}
		handle, err := identity(entry["claim_handle"], "claim_handle")
		if err != nil {
			return fail(err)
		}
		if err := validateCancellationMessage(entry["message"]); err != nil {
			return fail(err)
		}
		notes[handle], _ = entry["message"].(string)
	}
	return notes
}

// finishIntentsOrFailed returns this run's finish outcomes by Claim handle; an
// invalid file fails every Claim.
func finishIntentsOrFailed(filename string, runtime *runtime) map[string]string {
	intents, err := readFinishIntents(filename)
	if err != nil {
		runtime.Warning("Work queue finish intents are invalid; every Claim fails: " + err.Error())
		return map[string]string{}
	}
	outcomes := map[string]string{}
	for _, intent := range intents {
		outcomes[intent.ClaimHandle] = intent.Outcome
	}
	return outcomes
}

// readClaimEffects returns the effects-file lines grouped by Claim handle,
// without claim_handle.
func readClaimEffects(filename string) (map[string][]any, error) {
	effects := map[string][]any{}
	info, err := os.Lstat(filename)
	if errors.Is(err, os.ErrNotExist) {
		return effects, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxEffectsFileBytes {
		return nil, plainError("work_queue_effects_invalid")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if isBlank(line) {
			continue
		}
		value, err := decodeStrict([]byte(line))
		if err != nil {
			return nil, err
		}
		entry, ok := value.(object)
		handle, handleOK := entry["claim_handle"].(string)
		kind, kindOK := entry["kind"].(string)
		if !ok || !handleOK || !kindOK {
			return nil, plainError("work_queue_effects_invalid")
		}
		effects[handle] = append(effects[handle], object{"kind": kind, "resource": entry["resource"]})
	}
	return effects, nil
}

// boundedEffects keeps delivery receipts when optional Claim cleanup metadata
// exceeds the effect bound.
func boundedEffects(entries []any, handle string, runtime *runtime) []any {
	if canonicalLength(entries) <= effectsBytes {
		return entries
	}
	stripped := make([]any, len(entries))
	for index, value := range entries {
		effect, _ := value.(object)
		resource, ok := effect["resource"].(object)
		if !ok {
			stripped[index] = value
			continue
		}
		kept := object{}
		for key, field := range resource {
			if key != "claim_ref" && key != "claim_ref_prefix" {
				kept[key] = field
			}
		}
		copied := object{}
		maps.Copy(copied, effect)
		copied["resource"] = kept
		stripped[index] = copied
	}
	if canonicalLength(stripped) <= effectsBytes {
		runtime.Warning(fmt.Sprintf("Claim %s: optional Claim branch cleanup metadata exceeded %d bytes and was omitted", handle, effectsBytes))
		return stripped
	}
	runtime.Warning(fmt.Sprintf("Claim %s: %d recorded effects exceed %d bytes; the Completion records no effects", handle, len(entries), effectsBytes))
	return []any{}
}

// finishContinuations is the routed continuation of a finish commit: entry nil
// and missing false is no continuation.
type finishContinuations struct {
	config  continuationConfig
	entry   *continuationEntry
	missing bool
	verify  func(child Operation, claim *ClaimState) error
}

// finishOperations plans one finish commit for the Dispatch's open Claim:
// Completion for a completed intent, else ClaimCancellation{worker_failed}
// (with the staged failure note) plus the attempts rule; a routed
// continuation adds at most one successor Work after the Completion.
func finishOperations(state Projection, dispatchID string, intents map[string]string, effects map[string][]any, policy *PolicyEnv, continuations *finishContinuations, notes map[string]string) ([]Operation, error) {
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil {
		return nil, queueError("dispatch_missing", "the assigned Dispatch is not in the ledger")
	}
	claim := state.OpenClaim(dispatch)
	if claim == nil {
		return nil, nil
	}
	if intents[claim.Handle] != "completed" {
		cancellation, err := Op(claimCancellationOperation{Kind: "ClaimCancellation", WorkID: claim.WorkID, ClaimID: claim.ClaimID, Reason: "worker_failed", Message: notes[claim.Handle]})
		if err != nil {
			return nil, err
		}
		return append([]Operation{cancellation}, exhaustedCancellation(state, claim, policy)...), nil
	}
	list := effects[claim.Handle]
	if list == nil {
		list = []any{}
	}
	encoded, err := canonicalGeneric(list)
	if err != nil {
		return nil, err
	}
	completion, err := Op(CompletionOperation{Kind: "Completion", WorkID: claim.WorkID, ClaimID: claim.ClaimID, DispatchID: dispatchID, ClaimHandle: claim.Handle, Effects: encoded})
	if err != nil {
		return nil, err
	}
	if continuations == nil || (continuations.entry == nil && !continuations.missing) {
		return []Operation{completion}, nil
	}
	if continuations.missing {
		return nil, queueError("continuation_receipt_missing", "completed Claim %s requested a continuation without an accepted receipt", claim.Handle)
	}
	children, err := continuationOperations(state, claim, continuations.entry, continuations.config, policy)
	if err != nil {
		return nil, err
	}
	if len(children) == 0 {
		return []Operation{completion}, nil
	}
	pool := state.Works[claim.WorkID].Pool
	pending := 0
	for _, work := range state.Works {
		if work.Pool == pool && pendingWork(work.State) {
			pending++
		}
	}
	if pending > policy.PendingLimit {
		return nil, queueError("work_queue_pending_limit", "pool %s would exceed its pending_limit of %d", pool, policy.PendingLimit)
	}
	child, err := Op(children[0])
	if err != nil {
		return nil, err
	}
	if continuations.verify != nil {
		if err := continuations.verify(child, claim); err != nil {
			return nil, err
		}
	}
	return []Operation{completion, child}, nil
}

// continuationAdmission is an allowed admission decision of the trusted
// authorizer, bound to its inputs' digest and valid until deadline.
type continuationAdmission struct {
	Decision     json.RawMessage
	EvidencePath string
	digest       string
	deadline     time.Time
}

// authorizerScript is the JavaScript continuation admission authorizer.
func authorizerScript(env map[string]string) string {
	return filepath.Join(env["RUNNER_TEMP"], "gh-aw", "actions", "continuation_admission_authorizer.cjs")
}

// runContinuationAuthorizer runs one authorizer command with a JSON request.
func runContinuationAuthorizer(ctx context.Context, runtime *runtime, command string, request any) (json.RawMessage, error) {
	node := runtime.Getenv("GH_AW_NODE")
	if node == "" {
		node = "node"
	}
	script := authorizerScript(runtime.Env)
	executable, err := exec.LookPath(node)
	if err != nil {
		return nil, queueError("continuation_authorizer_unavailable", "Node.js is required to authorize continuation admission")
	}
	if _, err := os.Stat(script); err != nil {
		return nil, queueError("continuation_authorizer_unavailable", "the continuation admission authorizer is not installed")
	}
	input, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	process := exec.CommandContext(ctx, executable, script, command)
	process.Stdin = bytes.NewReader(input)
	process.Stderr = runtime.Out
	environment := make([]string, 0, len(runtime.Env))
	for key, value := range runtime.Env {
		environment = append(environment, key+"="+value)
	}
	process.Env = environment
	output, err := process.Output()
	if err != nil {
		return nil, queueError("continuation_authorizer_unavailable", "the continuation admission authorizer failed: %v", err)
	}
	var response struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, queueError("continuation_authorizer_unavailable", "the continuation admission authorizer returned no response")
	}
	if !response.OK {
		code := response.Error.Code
		if code == "" {
			code = "continuation_authorization_failed"
		}
		return nil, queueError(code, "%s", response.Error.Message)
	}
	return response.Result, nil
}

// authorizeContinuationAdmission authorizes request_continuation:admit for one successor.
func authorizeContinuationAdmission(ctx context.Context, runtime *runtime, requirement any, inputs object, handlerConfig object, config continuationConfig) (*continuationAdmission, error) {
	digest, err := admissionDigest(inputs)
	if err != nil {
		return nil, err
	}
	result, err := runContinuationAuthorizer(ctx, runtime, "authorize", object{"requirement": requirement, "inputs": inputs, "handlerConfig": handlerConfig, "config": config})
	if err != nil {
		return nil, err
	}
	var decision struct {
		Decision     json.RawMessage `json:"decision"`
		EvidencePath string          `json:"evidencePath"`
		Remaining    int64           `json:"remaining_validity_ms"`
	}
	if err := json.Unmarshal(result, &decision); err != nil {
		return nil, queueError("continuation_authorizer_unavailable", "the continuation admission authorizer returned an invalid decision")
	}
	return &continuationAdmission{Decision: decision.Decision, EvidencePath: decision.EvidencePath, digest: digest, deadline: runtime.Now().Add(time.Duration(decision.Remaining) * time.Millisecond)}, nil
}

// expireAdmission records that an admission's validity ended before its
// successor was published; it never fails.
func expireAdmission(ctx context.Context, runtime *runtime, admission *continuationAdmission) {
	if _, err := runContinuationAuthorizer(ctx, runtime, "expire", object{"evidencePath": admission.EvidencePath, "decision": admission.Decision}); err != nil {
		claimsLog.Printf("admission.expire.failed")
	}
}

// recordAdmissionOutcome records the operation status of an admission; it never fails.
func recordAdmissionOutcome(ctx context.Context, runtime *runtime, admission *continuationAdmission, status string) {
	if admission == nil {
		return
	}
	if _, err := runContinuationAuthorizer(ctx, runtime, "record", object{"evidencePath": admission.EvidencePath, "decision": admission.Decision, "operationStatus": status}); err != nil {
		claimsLog.Printf("admission.record.failed")
	}
}

// preparedContinuations is the routed continuation and its admission.
type preparedContinuations struct {
	continuations *finishContinuations
	admission     *continuationAdmission
}

// prepareContinuations reads the routed request evidence and receipt for this
// Dispatch's Claim and, when global authorization is configured, authorizes its
// successor's admission now.
func prepareContinuations(ctx context.Context, runtime *runtime, queue queue, dispatchID string, intents map[string]string, effects map[string][]any, policy *PolicyEnv) (*preparedContinuations, error) {
	config, err := readContinuationConfig(runtime.Env)
	if err != nil || config == nil {
		return nil, err
	}
	snapshot, err := queue.Load(ctx)
	if err != nil {
		return nil, err
	}
	state := snapshot.State
	dispatch := state.Dispatches[dispatchID]
	if dispatch == nil {
		return nil, queueError("work_queue_assignment_unknown", "the assigned Dispatch is not in the ledger")
	}
	claim := state.Claims[dispatch.Claims[0]]
	read, err := readContinuationRequest(runtime.Env, claim)
	if err != nil {
		return nil, err
	}
	if !read.Available {
		runtime.Info("Work queue finish: no bound agent output; no continuation can be admitted")
	}
	receipt, err := parseContinuationReceipt(runtime.Getenv("GH_AW_WORK_QUEUE_CONTINUATIONS"))
	if err != nil {
		return nil, err
	}
	entry, missing, err := matchContinuation(*config, read.Request, receipt, intents[claim.Handle], claim)
	if err != nil {
		return nil, err
	}
	continuations := &finishContinuations{config: *config, entry: entry, missing: missing}
	handlerConfig, err := readHandlerConfig(runtime.Env)
	if err != nil {
		return nil, err
	}
	requirement := admissionRequirement(handlerConfig)
	if requirement == nil || entry == nil {
		return &preparedContinuations{continuations: continuations}, nil
	}
	repository, err := runtime.FullRepository()
	if err != nil {
		return nil, err
	}
	inputsFor := func(child Operation, parent *ClaimState) object {
		return admissionInputs(child, parent, dispatchID, repository, read.Evidence, entry)
	}
	// A finish already committed plans no successor here: recovery is a read.
	operations, err := finishOperations(state, dispatchID, intents, effects, policy, continuations, nil)
	if err != nil {
		return nil, err
	}
	var admission *continuationAdmission
	if len(operations) > 1 {
		if admission, err = authorizeContinuationAdmission(ctx, runtime, requirement, inputsFor(operations[1], claim), handlerConfig, *config); err != nil {
			return nil, err
		}
	}
	continuations.verify = func(planned Operation, parent *ClaimState) error {
		digest, err := admissionDigest(inputsFor(planned, parent))
		if err != nil {
			return err
		}
		if admission == nil || admission.digest != digest {
			return queueError("continuation_authorization_scope_changed", "the successor no longer matches its authorized admission")
		}
		if runtime.Now().After(admission.deadline) {
			expireAdmission(ctx, runtime, admission)
			return errors.New("ERR_SAFE_OUTPUT_AUTHORIZATION: invalid_validity")
		}
		return nil
	}
	return &preparedContinuations{continuations: continuations, admission: admission}, nil
}

// continuationResult is the committed successor of a completed Claim.
type continuationResult struct {
	ClaimHandle   string
	Status        string
	WorkID        string
	ApprovalIssue string
}

// continuationResults reports the committed successor of this Dispatch's
// completed Claim (zero or one result).
func continuationResults(state Projection, continuations *finishContinuations) []continuationResult {
	if continuations == nil || continuations.entry == nil {
		return nil
	}
	receipt := continuations.entry.Receipt
	claim := state.Claims[receipt.ClaimID]
	if claim == nil {
		return nil
	}
	if child := state.Works[NodeID(state.Works[claim.WorkID].GraphID, "continuation:"+claim.WorkID)]; child != nil {
		result := continuationResult{ClaimHandle: receipt.ClaimHandle, Status: "admitted", WorkID: child.WorkID}
		if receipt.Issue != nil {
			result.ApprovalIssue = fmt.Sprint(receipt.Issue["number"])
		}
		return []continuationResult{result}
	}
	if receipt.Status == "depth_limit" && claim.State == "completed" {
		return []continuationResult{{ClaimHandle: receipt.ClaimHandle, Status: "depth_limit"}}
	}
	return nil
}

// orphanApprovalIssues is the approval Issue the manager created for this run.
func orphanApprovalIssues(env map[string]string) []string {
	if env["GH_AW_CONTINUATION_ROUTE"] != "issue" {
		return nil
	}
	receipt, err := parseContinuationReceipt(env["GH_AW_WORK_QUEUE_CONTINUATIONS"])
	if err != nil || receipt == nil || receipt.Issue == nil {
		return nil
	}
	return []string{fmt.Sprint(receipt.Issue["number"])}
}

// promptPath resolves a prompt template as messages_core.cjs getPromptPath does.
func promptPath(env map[string]string, name string) (string, error) {
	directory := env["GH_AW_PROMPTS_DIR"]
	if directory == "" && env["RUNNER_TEMP"] != "" {
		directory = env["RUNNER_TEMP"] + "/gh-aw/prompts"
	}
	if directory == "" {
		return "", plainError("Cannot resolve prompt path: neither GH_AW_PROMPTS_DIR nor RUNNER_TEMP is set")
	}
	return directory + "/" + name, nil
}

// renderPromptTemplate reads a template and replaces each {key} with its value.
func renderPromptTemplate(path string, values map[string]string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", plainError(fmt.Sprintf("Failed to read file %s: %v", path, err))
	}
	return promptTemplateKey.ReplaceAllStringFunc(string(data), func(match string) string {
		if value, ok := values[match[1:len(match)-1]]; ok {
			return value
		}
		return match
	}), nil
}

var promptTemplateKey = regexp.MustCompile(`\{(\w+)\}`)

// renderFinishSummary is the Claim outcome summary of the finish step.
func renderFinishSummary(env map[string]string, claims []*ClaimState) (string, error) {
	completed := 0
	for _, claim := range claims {
		if claim.State == "completed" {
			completed++
		}
	}
	path, err := promptPath(env, "work_queue_reconciliation_summary.md")
	if err != nil {
		return "", err
	}
	text, err := renderPromptTemplate(path, map[string]string{"completed_claims": strconv.Itoa(completed), "failed_claims": strconv.Itoa(len(claims) - completed)})
	if err != nil {
		return "", err
	}
	return strings.TrimRightFunc(text, isSpace) + "\n\n\n", nil
}

// lifecycleStaged reports staged mode as safe_output_helpers.cjs isStagedMode does without a config.
func lifecycleStaged(runtime *runtime) bool {
	return runtime.Getenv("GH_AW_SAFE_OUTPUTS_STAGED") == "true" || runtime.Getenv("GH_AW_CLAIM_ADAPTER_STAGED") == "true"
}

// runFinishStep is `work-queue step finish`.
func runFinishStep(ctx context.Context, runtime *runtime, _ *cobra.Command) error {
	event, err := runtime.Event()
	if err != nil {
		return err
	}
	reference, err := readInboundWorkQueueAssignment(event)
	if err != nil {
		return err
	}
	if reference == nil {
		runtime.Info("Work queue finish: this run has no work_queue_assignment")
		return nil
	}
	if lifecycleStaged(runtime) {
		runtime.Info("Work queue finish: staged preview; no finish commit published")
		return nil
	}
	dispatchID := reference.DispatchID
	policy, err := readPolicyEnv(runtime.Env)
	if err != nil {
		return err
	}
	intents := finishIntentsOrFailed(finishIntentPath(runtime.Env), runtime)
	raw, err := readClaimEffects(effectsFilePath(runtime.Env))
	if err != nil {
		return err
	}
	effects := map[string][]any{}
	for handle, entries := range raw {
		effects[handle] = boundedEffects(entries, handle, runtime)
	}
	notes := readFailureNotes(failureNotesPath(runtime.Env), runtime)
	var prepared *preparedContinuations
	published, err := func() (Publication, error) {
		queue, err := runtime.OpenQueue("worker", policy)
		if err != nil {
			return Publication{}, err
		}
		if prepared, err = prepareContinuations(ctx, runtime, queue, dispatchID, intents, effects, policy); err != nil {
			return Publication{}, err
		}
		var continuations *finishContinuations
		if prepared != nil {
			continuations = prepared.continuations
		}
		return queue.Publish(ctx, "finish", DispatchIDParameters{DispatchID: dispatchID}, func(state Projection, _ Request) ([]Operation, error) {
			return finishOperations(state, dispatchID, intents, effects, policy, continuations, notes)
		})
	}()
	var admission *continuationAdmission
	if prepared != nil {
		admission = prepared.admission
	}
	if err != nil {
		recordAdmissionOutcome(ctx, runtime, admission, "skipped")
		if orphans := orphanApprovalIssues(runtime.Env); len(orphans) > 0 {
			runtime.Warning("Work queue finish was not published; continuation approval Issue(s) #" + strings.Join(orphans, ", #") + " pin no successor and cannot release work.")
		}
		return err
	}
	status := "skipped"
	if published.Committed && !published.Recovered {
		status = "confirmed"
	}
	recordAdmissionOutcome(ctx, runtime, admission, status)
	dispatch := published.State.Dispatches[dispatchID]
	if dispatch == nil {
		return queueError("work_queue_assignment_unknown", "the assigned Dispatch is not in the ledger")
	}
	claims := []*ClaimState{published.State.Claims[dispatch.Claims[0]]}
	outcome := "failed"
	if claims[0] != nil && claims[0].State == "completed" {
		outcome = "completed"
	}
	var results []continuationResult
	if published.Committed && prepared != nil {
		results = continuationResults(published.State, prepared.continuations)
	}
	if err := runtime.SetOutput("work_queue_outcome", outcome); err != nil {
		return err
	}
	progress := "nothing to finish"
	if published.Committed {
		progress = "committed"
		if published.Recovered {
			progress = "already committed"
		}
	}
	runtime.Info(fmt.Sprintf("Work queue finish: %s %s (%s)", dispatchID, outcome, progress))
	for _, result := range results {
		if result.Status == "admitted" {
			approval := ""
			if result.ApprovalIssue != "" {
				approval = " awaiting approval Issue #" + result.ApprovalIssue
			}
			runtime.Info(fmt.Sprintf("Work queue continuation of %s: queued Work %s%s", result.ClaimHandle, result.WorkID, approval))
		} else {
			runtime.Info(fmt.Sprintf("Work queue continuation of %s: depth limit reached; no successor queued", result.ClaimHandle))
		}
	}
	summary, err := renderFinishSummary(runtime.Env, claims)
	if err != nil {
		return err
	}
	if err := runtime.Summary(summary); err != nil {
		return err
	}
	if policy != nil {
		client, err := runtime.GitHub(tokenQueue)
		if err != nil {
			runtime.Warning("Work queue Issue projection failed: " + err.Error())
		} else {
			state := published.State
			projectQueueIssues(ctx, runtime, client, policy, &state)
		}
	}
	return nil
}
