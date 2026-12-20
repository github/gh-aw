package workqueue

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var intentsLog = logger.New("workqueue:intents")

// Staged intent bounds and versions.
const (
	intentVersion  = 6
	maxIntentBytes = 4 * 1024 * 1024
	maxIntents     = 256
	// controlIntentFile and finishIntentFile are the staged intent files of a run.
	controlIntentFile = "work-queue.intents.jsonl"
	finishIntentFile  = "work-queue.finish.jsonl"
)

// stagedIntentPath is filename in ${RUNNER_TEMP:-/tmp}/gh-aw/safeoutputs/work-queue
// (the directory itself for "").
func stagedIntentPath(env map[string]string, filename string) string {
	return filepath.Join(cmp.Or(env["RUNNER_TEMP"], "/tmp"), "gh-aw", "safeoutputs", "work-queue", filename)
}

// controlIntentPath is GH_AW_WORK_QUEUE_INTENTS or the staged control intents file.
func controlIntentPath(env map[string]string) string {
	return cmp.Or(env["GH_AW_WORK_QUEUE_INTENTS"], stagedIntentPath(env, controlIntentFile))
}

// finishIntentPath is GH_AW_WORK_QUEUE_FINISH_INTENT or the staged finish intents file.
func finishIntentPath(env map[string]string) string {
	return cmp.Or(env["GH_AW_WORK_QUEUE_FINISH_INTENT"], stagedIntentPath(env, finishIntentFile))
}

// finishOutcomes are the outcomes a worker may stage for its Claim.
var finishOutcomes = []string{"completed", "failed"}

var (
	finishIntentFields = []string{"version", "claim_handle", "outcome"}
	// intentKinds are the staged control request kinds.
	intentKinds = []string{"submit", "dispatch_next", "idle"}
	// stagedNodeOptional are the fields a staged Work node may carry; the trusted
	// publisher fills the rest.
	stagedNodeOptional = []string{"graph_id", "node_key", "work_id", "pool", "priority", "worker_profile", "depends_on", "subject", "tracker", "replacement_of", "blocked_by"}
)

// workerSubmitAllowed reports GH_AW_WORK_QUEUE_ALLOW_SUBMIT; older compiled
// workers omit the flag and may submit children.
func workerSubmitAllowed(env map[string]string) bool {
	value, ok := env["GH_AW_WORK_QUEUE_ALLOW_SUBMIT"]
	return !ok || value == "true"
}

// intentError is one rejected staged intent line.
type intentError struct {
	Line     int    `json:"line"`
	IntentID string `json:"intent_id,omitempty"`
	Reason   string `json:"reason"`
}

// intentBatch is the parsed staged intents: valid intents in first-staged
// order, and every rejected line. Identical duplicate lines collapse;
// conflicting lines for one intent ID are rejected.
type intentBatch struct {
	Intents []object
	Errors  []intentError
}

// readStagedIntentBatch parses a staged control intent file.
func readStagedIntentBatch(filename string) (intentBatch, error) {
	text, err := readIntentText(filename)
	if err != nil {
		return intentBatch{}, err
	}
	lines, err := intentLines(text)
	if err != nil {
		return intentBatch{}, err
	}
	type staged struct {
		intent object
		line   int
	}
	ids := map[string]staged{}
	order := []string{}
	invalid := map[string]bool{}
	errs := []intentError{}
	for index, line := range lines {
		if protocol.IsBlank(line) {
			continue
		}
		number := index + 1
		intentID := ""
		intent, reason := parseStagedIntent(line, &intentID)
		if reason != "" {
			intentsLog.Printf("intent.parse.failed")
			if intentID != "" {
				invalid[intentID] = true
			}
			errs = append(errs, intentError{Line: number, IntentID: intentID, Reason: reason})
			continue
		}
		previous, seen := ids[intentID]
		if !seen {
			ids[intentID] = staged{intent: intent, line: number}
			order = append(order, intentID)
			continue
		}
		before, _ := protocol.CanonicalGeneric(previous.intent)
		after, _ := protocol.CanonicalGeneric(intent)
		if !bytes.Equal(before, after) {
			invalid[intentID] = true
			errs = append(errs, intentError{Line: number, IntentID: intentID, Reason: "work_queue_intent_conflict"})
		}
	}
	batch := intentBatch{Intents: []object{}}
	for _, id := range order {
		if invalid[id] {
			errs = append(errs, intentError{Line: ids[id].line, IntentID: id, Reason: "work_queue_intent_conflict"})
			continue
		}
		batch.Intents = append(batch.Intents, ids[id].intent)
	}
	slices.SortStableFunc(errs, func(a, b intentError) int { return a.Line - b.Line })
	batch.Errors = errs
	return batch, nil
}

// parseStagedIntent validates one staged intent line; reason is non-empty on failure.
func parseStagedIntent(line string, intentID *string) (object, string) {
	value, err := protocol.DecodeStrict([]byte(line))
	if err != nil {
		return nil, "work_queue_intent_invalid"
	}
	record, _ := value.(object)
	id, err := protocol.Identity(record["intent_id"], "intent ID")
	if err != nil {
		return nil, "work_queue_intent_invalid"
	}
	*intentID = id
	if _, err := protocol.Closed(value, []string{"version", "intent_id", "kind", "parameters"}, []string{"claim_handle"}, "staged queue intent", "ledger_invalid"); err != nil {
		return nil, "work_queue_intent_invalid"
	}
	kind, _ := record["kind"].(string)
	if version, ok := record["version"].(json.Number); !ok || string(version) != "6" || !slices.Contains(intentKinds, kind) {
		return nil, "work_queue_intent_invalid"
	}
	if protocol.Has(record, "claim_handle") {
		if _, err := protocol.Identity(record["claim_handle"], "Claim handle"); err != nil {
			return nil, "work_queue_intent_invalid"
		}
	}
	return record, ""
}

// readStagedIntents is ReadStagedIntentBatch failing on any rejected line.
func readStagedIntents(filename string) ([]object, error) {
	batch, err := readStagedIntentBatch(filename)
	if err != nil {
		return nil, err
	}
	if len(batch.Errors) > 0 {
		if slices.ContainsFunc(batch.Errors, func(e intentError) bool { return e.Reason == "work_queue_intent_conflict" }) {
			return nil, protocol.PlainError("work_queue_intent_conflict")
		}
		return nil, protocol.PlainError("work_queue_intent_invalid")
	}
	return batch.Intents, nil
}

// appendIntentLine appends one line within MaxIntentBytes (mode 0644).
func appendIntentLine(filename, line string) error {
	size := int64(0)
	if info, err := os.Stat(filename); err == nil {
		size = info.Size()
	}
	if int64(len(line))+1+size > maxIntentBytes {
		return protocol.PlainError("work_queue_intent_limit")
	}
	if err := os.MkdirAll(filepath.Dir(filename), constants.DirPermPublic); err != nil {
		return err
	}
	file, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, constants.FilePermPublic)
	if err != nil {
		return err
	}
	_, err = file.WriteString(line + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Chmod(filename, constants.FilePermPublic)
}

// stageIntent appends one canonical staged intent.
func stageIntent(filename string, intent object) error {
	intents, err := readStagedIntents(filename)
	if err != nil {
		return err
	}
	if len(intents) >= maxIntents {
		return protocol.PlainError("work_queue_intent_limit")
	}
	line, err := protocol.CanonicalGeneric(intent)
	if err != nil {
		return err
	}
	return appendIntentLine(filename, string(line))
}

// validateStagedNode validates one staged Work node.
func validateStagedNode(value any) (object, error) {
	node, err := protocol.Closed(value, []string{"payload"}, stagedNodeOptional, "submitted Work", "work_queue_intent_invalid")
	if err != nil {
		return nil, err
	}
	if !protocol.PlainObject(node["payload"]) {
		return nil, protocol.QueueError("work_queue_intent_invalid", "Work payload must be a JSON object")
	}
	if _, err := protocol.CanonicalGeneric(node["payload"]); err != nil {
		return nil, err
	}
	for _, field := range []string{"graph_id", "node_key", "work_id", "pool", "worker_profile"} {
		if protocol.Has(node, field) {
			if _, err := protocol.Identity(node[field], field); err != nil {
				return nil, err
			}
		}
	}
	if _, err := stagedBlockers(node); err != nil {
		return nil, err
	}
	return node, nil
}

// stagedBlockers are the Work IDs of a staged node's blocked_by; absent or null is none.
func stagedBlockers(node object) ([]string, error) {
	value, ok := node["blocked_by"]
	if !ok || value == nil {
		return nil, nil
	}
	entries, ok := value.([]any)
	if !ok || len(entries) > protocol.Predecessors {
		return nil, protocol.QueueError("work_queue_intent_invalid", "blocked_by must be an array of at most %d Work IDs", protocol.Predecessors)
	}
	ids := make([]string, len(entries))
	for index, entry := range entries {
		id, err := protocol.Identity(entry, "blocked_by Work ID")
		if err != nil {
			return nil, err
		}
		ids[index] = id
	}
	return ids, nil
}

// planSubmitIntentID is the deterministic identity of a staged plan's submit.
func planSubmitIntentID(parameters any) (string, error) {
	data, err := protocol.CanonicalGeneric([]any{object{"kind": "submit", "parameters": parameters}})
	if err != nil {
		return "", err
	}
	return "plan:" + protocol.HashBytes(data) + ":submit", nil
}

// stagePlanIntents stages the deterministic submission of a trusted plan
// {version:1, nodes:[…]}; restaging the same plan is a no-op.
func stagePlanIntents(filename string, plan any) ([]object, error) {
	record, _ := plan.(object)
	nodes, ok := record["nodes"].([]any)
	if version, isNumber := record["version"].(json.Number); !isNumber || string(version) != "1" || !ok || len(nodes) < 1 || len(nodes) > protocol.OperationsPerCommit {
		return nil, protocol.PlainError("work_queue_plan_invalid")
	}
	for _, node := range nodes {
		if _, err := validateStagedNode(node); err != nil {
			return nil, err
		}
	}
	parameters := object{"nodes": nodes}
	id, err := planSubmitIntentID(parameters)
	if err != nil {
		return nil, err
	}
	intents := []object{{"version": json.Number("6"), "intent_id": id, "kind": "submit", "parameters": parameters}}
	previous, err := readStagedIntents(filename)
	if err != nil {
		return nil, err
	}
	if len(previous) > len(intents) {
		return nil, protocol.PlainError("work_queue_plan_intents_conflict")
	}
	for index, intent := range previous {
		before, _ := protocol.CanonicalGeneric(intent)
		after, _ := protocol.CanonicalGeneric(intents[index])
		if !bytes.Equal(before, after) {
			return nil, protocol.PlainError("work_queue_plan_intents_conflict")
		}
	}
	for _, intent := range intents {
		if !slices.ContainsFunc(previous, func(existing object) bool { return existing["intent_id"] == intent["intent_id"] }) {
			if err := stageIntent(filename, intent); err != nil {
				return nil, err
			}
		}
	}
	return intents, nil
}

// validatePreparedPlanIntentBatch requires a batch holding plan intents to be
// exactly one intact staged plan submit; it returns the failure code or "".
func validatePreparedPlanIntentBatch(intents []object, errs []intentError) string {
	hasPlan := slices.ContainsFunc(intents, func(intent object) bool {
		id, _ := intent["intent_id"].(string)
		return strings.HasPrefix(id, "plan:")
	}) ||
		slices.ContainsFunc(errs, func(e intentError) bool { return strings.HasPrefix(e.IntentID, "plan:") })
	if !hasPlan {
		return ""
	}
	if len(errs) > 0 || len(intents) != 1 {
		return "work_queue_plan_intent_batch_invalid"
	}
	submit := intents[0]
	parameters, _ := submit["parameters"].(object)
	nodes, ok := parameters["nodes"].([]any)
	if submit["kind"] != "submit" || !ok || len(nodes) == 0 {
		return "work_queue_plan_intent_batch_invalid"
	}
	if id, err := planSubmitIntentID(parameters); err != nil || submit["intent_id"] != id {
		return "work_queue_plan_intent_batch_invalid"
	}
	return ""
}

// dispatchIntent is a staged dispatch_next request; the publisher adds pool limits.
type dispatchIntent struct {
	Pool          string `json:"pool"`
	MaxClaims     int    `json:"max_claims"`
	MaxDispatches int    `json:"max_dispatches"`
}

// normalizeDispatchParameters validates staged dispatch_next parameters.
func normalizeDispatchParameters(value any) (dispatchIntent, error) {
	parameters, err := protocol.Closed(value, []string{"pool", "max_claims", "max_dispatches"}, nil, "dispatch_next intent", "work_queue_intent_invalid")
	if err != nil {
		return dispatchIntent{}, err
	}
	pool, err := protocol.Identity(parameters["pool"], "pool")
	if err != nil {
		return dispatchIntent{}, err
	}
	claims, err := protocol.Integer(parameters["max_claims"], 1, protocol.OperationsPerCommit, "max_claims")
	if err != nil {
		return dispatchIntent{}, err
	}
	dispatches, err := protocol.Integer(parameters["max_dispatches"], 1, protocol.OperationsPerCommit, "max_dispatches")
	if err != nil {
		return dispatchIntent{}, err
	}
	return dispatchIntent{Pool: pool, MaxClaims: int(claims), MaxDispatches: int(dispatches)}, nil
}

// normalizeSubmitParameters builds v6 Work operations from a staged submission.
// Defaults: graph_id = payload digest, node_key "root", pool "default",
// priority 3, profile = the first approved worker, deadline = the pool's.
func normalizeSubmitParameters(value any, policy *PolicyEnv) ([]object, error) {
	parameters, err := protocol.Closed(value, []string{"nodes"}, nil, "submit intent", "work_queue_intent_invalid")
	if err != nil {
		return nil, err
	}
	nodes, ok := parameters["nodes"].([]any)
	if !ok || len(nodes) < 1 || len(nodes) > protocol.OperationsPerCommit {
		return nil, protocol.QueueError("work_queue_graph_limit", "submission requires 1..%d nodes", protocol.OperationsPerCommit)
	}
	works := make([]object, 0, len(nodes))
	for _, value := range nodes {
		node, err := validateStagedNode(value)
		if err != nil {
			return nil, err
		}
		graphID, ok := node["graph_id"].(string)
		if !ok {
			payload, err := protocol.CanonicalGeneric(node["payload"])
			if err != nil {
				return nil, err
			}
			graphID = protocol.HashBytes(payload)
		}
		nodeKey := stagedString(node, "node_key", "root")
		pool := stagedString(node, "pool", "default")
		poolEnv, err := poolEnvOf(policy, pool)
		if err != nil {
			return nil, err
		}
		profile := stagedString(node, "worker_profile", policy.Workers[0])
		if !policyAllowsWorker(policy, pool, profile) {
			return nil, protocol.QueueError("work_queue_profile_not_approved", "worker profile %s is not configured for pool %s", profile, pool)
		}
		workID := protocol.NodeID(graphID, nodeKey)
		if protocol.Has(node, "work_id") && node["work_id"] != workID {
			return nil, protocol.QueueError("work_identity_invalid", "work_id must bind graph_id/node_key")
		}
		work := object{"kind": "Work", "work_id": workID, "graph_id": graphID, "node_key": nodeKey, "pool": pool, "priority": json.Number("3"), "worker_profile": profile, "payload": node["payload"], "depends_on": []any{}}
		for _, field := range []string{"priority", "depends_on"} {
			if value, ok := node[field]; ok && value != nil {
				work[field] = value
			}
		}
		if blockers, _ := stagedBlockers(node); len(blockers) > 0 {
			edges, ok := work["depends_on"].([]any)
			if !ok {
				return nil, protocol.QueueError("request_invalid", "work.depends_on must be an array")
			}
			merged := make([]any, len(edges), len(edges)+len(blockers))
			copy(merged, edges)
			for _, id := range blockers {
				merged = append(merged, object{"kind": "work", "work_id": id})
			}
			work["depends_on"] = merged
		}
		for _, field := range []string{"subject", "tracker", "replacement_of"} {
			if value, ok := node[field]; ok {
				work[field] = value
			}
		}
		if poolEnv.Deadline != 0 {
			work["deadline"] = json.Number(strconv.Itoa(poolEnv.Deadline))
		}
		works = append(works, work)
	}
	return works, nil
}

// stagedString is a staged node's string field, or fallback when absent.
func stagedString(node object, field, fallback string) string {
	if value, ok := node[field].(string); ok {
		return value
	}
	return fallback
}

// stageFinishIntent stages one Claim's outcome; restaging the same outcome is a no-op.
func stageFinishIntent(filename, claimHandle, outcome string) (bool, error) {
	if _, err := protocol.Identity(claimHandle, "Claim handle"); err != nil {
		return false, err
	}
	if !slices.Contains(finishOutcomes, outcome) {
		return false, protocol.PlainError("outcome must be completed or failed")
	}
	intents, err := readFinishIntents(filename)
	if err != nil {
		return false, err
	}
	for _, intent := range intents {
		if intent.ClaimHandle != claimHandle {
			continue
		}
		if intent.Outcome == outcome {
			return false, nil
		}
		return false, protocol.PlainError("work_queue_finish_conflict")
	}
	line, err := protocol.CanonicalValue(finishIntent{Version: intentVersion, ClaimHandle: claimHandle, Outcome: outcome})
	if err != nil {
		return false, err
	}
	return true, appendIntentLine(filename, string(line))
}

// readIntentText reads a staged intent file; an absent file is empty.
func readIntentText(filename string) (string, error) {
	info, err := os.Stat(filename)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxIntentBytes {
		return "", protocol.PlainError("work_queue_intent_limit")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	if len(data) > maxIntentBytes {
		return "", protocol.PlainError("work_queue_intent_limit")
	}
	if !utf8.Valid(data) {
		return "", protocol.PlainError("work_queue_intent_transport_invalid")
	}
	return string(data), nil
}

// intentLines splits text into lines (dropping a trailing "\r" per line), as
// jsonl_helpers.iterateLines does, enforcing MaxIntents nonblank lines.
func intentLines(text string) ([]string, error) {
	lines := strings.Split(text, "\n")
	nonblank := 0
	for index, line := range lines {
		lines[index] = strings.TrimSuffix(line, "\r")
		if !protocol.IsBlank(lines[index]) {
			nonblank++
			if nonblank > maxIntents {
				return nil, protocol.PlainError("work_queue_intent_limit")
			}
		}
	}
	return lines, nil
}

// readFinishIntents reads staged Claim outcomes in first-staged order. A
// malformed or conflicting line fails the whole file.
func readFinishIntents(filename string) ([]finishIntent, error) {
	text, err := readIntentText(filename)
	if err != nil {
		return nil, err
	}
	lines, err := intentLines(text)
	if err != nil {
		return nil, err
	}
	intents := []finishIntent{}
	for _, line := range lines {
		if protocol.IsBlank(line) {
			continue
		}
		invalid := protocol.PlainError("work_queue_finish_intent_invalid")
		value, err := protocol.DecodeStrict([]byte(line))
		if err != nil {
			return nil, invalid
		}
		record, err := protocol.Closed(value, finishIntentFields, nil, "finish intent", "ledger_invalid")
		if err != nil {
			return nil, invalid
		}
		handle, err := protocol.Identity(record["claim_handle"], "Claim handle")
		if err != nil {
			return nil, invalid
		}
		outcome, _ := record["outcome"].(string)
		if version, ok := record["version"].(json.Number); !ok || string(version) != "6" || !slices.Contains(finishOutcomes, outcome) {
			return nil, invalid
		}
		index := slices.IndexFunc(intents, func(intent finishIntent) bool { return intent.ClaimHandle == handle })
		if index < 0 {
			intents = append(intents, finishIntent{Version: intentVersion, ClaimHandle: handle, Outcome: outcome})
		} else if intents[index].Outcome != outcome {
			return nil, invalid
		}
	}
	return intents, nil
}
