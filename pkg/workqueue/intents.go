package workqueue

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/logger"
)

var intentsLog = logger.New("workqueue:intents")

// Staged intent bounds and versions.
const (
	IntentVersion  = 6
	MaxIntentBytes = 4 * 1024 * 1024
	MaxIntents     = 256
)

// FinishOutcomes are the outcomes a worker may stage for its Claim.
var FinishOutcomes = []string{"completed", "failed"}

var (
	finishIntentFields = []string{"version", "claim_handle", "outcome"}
	// IntentKinds are the staged control request kinds.
	IntentKinds = []string{"submit", "dispatch_next"}
	// stagedNodeOptional are the fields a staged Work node may carry; the trusted
	// publisher fills the rest.
	stagedNodeOptional = []string{"graph_id", "node_key", "work_id", "pool", "priority", "worker_profile", "depends_on", "subject", "tracker", "replacement_of"}
)

// WorkerSubmitAllowed reports GH_AW_WORK_QUEUE_ALLOW_SUBMIT; older compiled
// workers omit the flag and may submit children.
func WorkerSubmitAllowed(env map[string]string) bool {
	value, ok := env["GH_AW_WORK_QUEUE_ALLOW_SUBMIT"]
	return !ok || value == "true"
}

// IntentError is one rejected staged intent line.
type IntentError struct {
	Line     int    `json:"line"`
	IntentID string `json:"intent_id,omitempty"`
	Reason   string `json:"reason"`
}

// IntentBatch is the parsed staged intents: valid intents in first-staged
// order, and every rejected line. Identical duplicate lines collapse;
// conflicting lines for one intent ID are rejected.
type IntentBatch struct {
	Intents []object
	Errors  []IntentError
}

// ReadStagedIntentBatch parses a staged control intent file.
func ReadStagedIntentBatch(filename string) (IntentBatch, error) {
	text, err := readIntentText(filename)
	if err != nil {
		return IntentBatch{}, err
	}
	lines, err := intentLines(text)
	if err != nil {
		return IntentBatch{}, err
	}
	type staged struct {
		intent object
		line   int
	}
	ids := map[string]staged{}
	order := []string{}
	invalid := map[string]bool{}
	errs := []IntentError{}
	for index, line := range lines {
		if blankLine(line) {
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
			errs = append(errs, IntentError{Line: number, IntentID: intentID, Reason: reason})
			continue
		}
		previous, seen := ids[intentID]
		if !seen {
			ids[intentID] = staged{intent: intent, line: number}
			order = append(order, intentID)
			continue
		}
		before, _ := canonicalGeneric(previous.intent)
		after, _ := canonicalGeneric(intent)
		if !bytes.Equal(before, after) {
			invalid[intentID] = true
			errs = append(errs, IntentError{Line: number, IntentID: intentID, Reason: "work_queue_intent_conflict"})
		}
	}
	batch := IntentBatch{Intents: []object{}}
	for _, id := range order {
		if invalid[id] {
			errs = append(errs, IntentError{Line: ids[id].line, IntentID: id, Reason: "work_queue_intent_conflict"})
			continue
		}
		batch.Intents = append(batch.Intents, ids[id].intent)
	}
	slices.SortStableFunc(errs, func(a, b IntentError) int { return a.Line - b.Line })
	batch.Errors = errs
	return batch, nil
}

// parseStagedIntent validates one staged intent line; reason is non-empty on failure.
func parseStagedIntent(line string, intentID *string) (object, string) {
	value, err := decodeStrict([]byte(line))
	if err != nil {
		return nil, "work_queue_intent_invalid"
	}
	record, _ := value.(object)
	id, err := identity(record["intent_id"], "intent ID")
	if err != nil {
		return nil, "work_queue_intent_invalid"
	}
	*intentID = id
	if _, err := closed(value, []string{"version", "intent_id", "kind", "parameters"}, []string{"claim_handle"}, "staged queue intent", "ledger_invalid"); err != nil {
		return nil, "work_queue_intent_invalid"
	}
	kind, _ := record["kind"].(string)
	if version, ok := record["version"].(json.Number); !ok || string(version) != "6" || !slices.Contains(IntentKinds, kind) {
		return nil, "work_queue_intent_invalid"
	}
	if has(record, "claim_handle") {
		if _, err := identity(record["claim_handle"], "Claim handle"); err != nil {
			return nil, "work_queue_intent_invalid"
		}
	}
	return record, ""
}

// ReadStagedIntents is ReadStagedIntentBatch failing on any rejected line.
func ReadStagedIntents(filename string) ([]object, error) {
	batch, err := ReadStagedIntentBatch(filename)
	if err != nil {
		return nil, err
	}
	if len(batch.Errors) > 0 {
		if slices.ContainsFunc(batch.Errors, func(e IntentError) bool { return e.Reason == "work_queue_intent_conflict" }) {
			return nil, plainError("work_queue_intent_conflict")
		}
		return nil, plainError("work_queue_intent_invalid")
	}
	return batch.Intents, nil
}

// appendIntentLine appends one line within MaxIntentBytes (mode 0644).
func appendIntentLine(filename, line string) error {
	size := int64(0)
	if info, err := os.Stat(filename); err == nil {
		size = info.Size()
	}
	if int64(len(line))+1+size > MaxIntentBytes {
		return plainError("work_queue_intent_limit")
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(filename, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = file.WriteString(line + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Chmod(filename, 0o644)
}

// StageIntent appends one canonical staged intent.
func StageIntent(filename string, intent object) error {
	intents, err := ReadStagedIntents(filename)
	if err != nil {
		return err
	}
	if len(intents) >= MaxIntents {
		return plainError("work_queue_intent_limit")
	}
	line, err := canonicalGeneric(intent)
	if err != nil {
		return err
	}
	return appendIntentLine(filename, string(line))
}

// ValidateStagedNode validates one staged Work node.
func ValidateStagedNode(value any) (object, error) {
	node, err := closed(value, []string{"payload"}, stagedNodeOptional, "submitted Work", "work_queue_intent_invalid")
	if err != nil {
		return nil, err
	}
	if !plainObject(node["payload"]) {
		return nil, queueError("work_queue_intent_invalid", "Work payload must be a JSON object")
	}
	if _, err := canonicalGeneric(node["payload"]); err != nil {
		return nil, err
	}
	for _, field := range []string{"graph_id", "node_key", "work_id", "pool", "worker_profile"} {
		if has(node, field) {
			if _, err := identity(node[field], field); err != nil {
				return nil, err
			}
		}
	}
	return node, nil
}

// planSubmitIntentID is the deterministic identity of a staged plan's submit.
func planSubmitIntentID(parameters any) (string, error) {
	data, err := canonicalGeneric([]any{object{"kind": "submit", "parameters": parameters}})
	if err != nil {
		return "", err
	}
	return "plan:" + hashBytes(data) + ":submit", nil
}

// StagePlanIntents stages the deterministic submission of a trusted plan
// {version:1, nodes:[…]}; restaging the same plan is a no-op.
func StagePlanIntents(filename string, plan any) ([]object, error) {
	record, _ := plan.(object)
	nodes, ok := record["nodes"].([]any)
	if version, isNumber := record["version"].(json.Number); !isNumber || string(version) != "1" || !ok || len(nodes) < 1 || len(nodes) > OperationsPerCommit {
		return nil, plainError("work_queue_plan_invalid")
	}
	for _, node := range nodes {
		if _, err := ValidateStagedNode(node); err != nil {
			return nil, err
		}
	}
	parameters := object{"nodes": nodes}
	id, err := planSubmitIntentID(parameters)
	if err != nil {
		return nil, err
	}
	intents := []object{{"version": json.Number("6"), "intent_id": id, "kind": "submit", "parameters": parameters}}
	previous, err := ReadStagedIntents(filename)
	if err != nil {
		return nil, err
	}
	if len(previous) > len(intents) {
		return nil, plainError("work_queue_plan_intents_conflict")
	}
	for index, intent := range previous {
		before, _ := canonicalGeneric(intent)
		after, _ := canonicalGeneric(intents[index])
		if !bytes.Equal(before, after) {
			return nil, plainError("work_queue_plan_intents_conflict")
		}
	}
	for _, intent := range intents {
		if !slices.ContainsFunc(previous, func(existing object) bool { return existing["intent_id"] == intent["intent_id"] }) {
			if err := StageIntent(filename, intent); err != nil {
				return nil, err
			}
		}
	}
	return intents, nil
}

// ValidatePreparedPlanIntentBatch requires a batch holding plan intents to be
// exactly one intact staged plan submit; it returns the failure code or "".
func ValidatePreparedPlanIntentBatch(intents []object, errs []IntentError) string {
	hasPlan := slices.ContainsFunc(intents, func(intent object) bool {
		id, _ := intent["intent_id"].(string)
		return strings.HasPrefix(id, "plan:")
	}) ||
		slices.ContainsFunc(errs, func(e IntentError) bool { return strings.HasPrefix(e.IntentID, "plan:") })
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

// DispatchIntent is a staged dispatch_next request; the publisher adds pool limits.
type DispatchIntent struct {
	Pool          string `json:"pool"`
	MaxClaims     int    `json:"max_claims"`
	MaxDispatches int    `json:"max_dispatches"`
}

// NormalizeDispatchParameters validates staged dispatch_next parameters.
func NormalizeDispatchParameters(value any) (DispatchIntent, error) {
	parameters, err := closed(value, []string{"pool", "max_claims", "max_dispatches"}, nil, "dispatch_next intent", "work_queue_intent_invalid")
	if err != nil {
		return DispatchIntent{}, err
	}
	pool, err := identity(parameters["pool"], "pool")
	if err != nil {
		return DispatchIntent{}, err
	}
	claims, err := integer(parameters["max_claims"], 1, OperationsPerCommit, "max_claims")
	if err != nil {
		return DispatchIntent{}, err
	}
	dispatches, err := integer(parameters["max_dispatches"], 1, OperationsPerCommit, "max_dispatches")
	if err != nil {
		return DispatchIntent{}, err
	}
	return DispatchIntent{Pool: pool, MaxClaims: int(claims), MaxDispatches: int(dispatches)}, nil
}

// NormalizeSubmitParameters builds v6 Work operations from a staged submission.
// Defaults: graph_id = payload digest, node_key "root", pool "default",
// priority 3, profile = the first approved worker, deadline = the pool's.
func NormalizeSubmitParameters(value any, policy *PolicyEnv) ([]object, error) {
	parameters, err := closed(value, []string{"nodes"}, nil, "submit intent", "work_queue_intent_invalid")
	if err != nil {
		return nil, err
	}
	nodes, ok := parameters["nodes"].([]any)
	if !ok || len(nodes) < 1 || len(nodes) > OperationsPerCommit {
		return nil, queueError("work_queue_graph_limit", "submission requires 1..%d nodes", OperationsPerCommit)
	}
	works := make([]object, 0, len(nodes))
	for _, value := range nodes {
		node, err := ValidateStagedNode(value)
		if err != nil {
			return nil, err
		}
		graphID, ok := node["graph_id"].(string)
		if !ok {
			payload, err := canonicalGeneric(node["payload"])
			if err != nil {
				return nil, err
			}
			graphID = hashBytes(payload)
		}
		nodeKey := stagedString(node, "node_key", "root")
		pool := stagedString(node, "pool", "default")
		poolEnv, err := PoolEnvOf(policy, pool)
		if err != nil {
			return nil, err
		}
		profile := stagedString(node, "worker_profile", policy.Workers[0])
		if !PolicyAllowsWorker(policy, pool, profile) {
			return nil, queueError("work_queue_profile_not_approved", "worker profile %s is not configured for pool %s", profile, pool)
		}
		workID := NodeID(graphID, nodeKey)
		if has(node, "work_id") && node["work_id"] != workID {
			return nil, queueError("work_identity_invalid", "work_id must bind graph_id/node_key")
		}
		work := object{"kind": "Work", "work_id": workID, "graph_id": graphID, "node_key": nodeKey, "pool": pool, "priority": json.Number("3"), "worker_profile": profile, "payload": node["payload"], "depends_on": []any{}}
		for _, field := range []string{"priority", "depends_on"} {
			if value, ok := node[field]; ok && value != nil {
				work[field] = value
			}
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

// StageFinishIntent stages one Claim's outcome; restaging the same outcome is a no-op.
func StageFinishIntent(filename, claimHandle, outcome string) (bool, error) {
	if _, err := identity(claimHandle, "Claim handle"); err != nil {
		return false, err
	}
	if !slices.Contains(FinishOutcomes, outcome) {
		return false, typeError("outcome must be completed or failed")
	}
	intents, err := ReadFinishIntents(filename)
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
		return false, plainError("work_queue_finish_conflict")
	}
	line, err := CanonicalValue(FinishIntent{Version: IntentVersion, ClaimHandle: claimHandle, Outcome: outcome})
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
	if !info.Mode().IsRegular() || info.Size() > MaxIntentBytes {
		return "", plainError("work_queue_intent_limit")
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return "", err
	}
	if len(data) > MaxIntentBytes {
		return "", plainError("work_queue_intent_limit")
	}
	if !utf8.Valid(data) {
		return "", plainError("work_queue_intent_transport_invalid")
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
		if !blankLine(lines[index]) {
			nonblank++
			if nonblank > MaxIntents {
				return nil, plainError("work_queue_intent_limit")
			}
		}
	}
	return lines, nil
}

// blankLine mirrors JavaScript String.prototype.trim() emptiness.
func blankLine(line string) bool {
	return strings.TrimFunc(line, jsWhitespace) == ""
}

// jsWhitespace is the JavaScript WhiteSpace and LineTerminator set.
func jsWhitespace(r rune) bool {
	return r == '\uFEFF' || unicode.Is(unicode.Zs, r) || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == '\u2028' || r == '\u2029'
}

// ReadFinishIntents reads staged Claim outcomes in first-staged order. A
// malformed or conflicting line fails the whole file.
func ReadFinishIntents(filename string) ([]FinishIntent, error) {
	text, err := readIntentText(filename)
	if err != nil {
		return nil, err
	}
	lines, err := intentLines(text)
	if err != nil {
		return nil, err
	}
	intents := []FinishIntent{}
	for _, line := range lines {
		if blankLine(line) {
			continue
		}
		invalid := plainError("work_queue_finish_intent_invalid")
		value, err := decodeStrict([]byte(line))
		if err != nil {
			return nil, invalid
		}
		record, err := closed(value, finishIntentFields, nil, "finish intent", "ledger_invalid")
		if err != nil {
			return nil, invalid
		}
		handle, err := identity(record["claim_handle"], "Claim handle")
		if err != nil {
			return nil, invalid
		}
		outcome, _ := record["outcome"].(string)
		if version, ok := record["version"].(json.Number); !ok || string(version) != "6" || !slices.Contains(FinishOutcomes, outcome) {
			return nil, invalid
		}
		index := slices.IndexFunc(intents, func(intent FinishIntent) bool { return intent.ClaimHandle == handle })
		if index < 0 {
			intents = append(intents, FinishIntent{Version: IntentVersion, ClaimHandle: handle, Outcome: outcome})
		} else if intents[index].Outcome != outcome {
			return nil, invalid
		}
	}
	return intents, nil
}
