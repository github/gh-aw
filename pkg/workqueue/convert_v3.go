package workqueue

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// v3 → v6 conversion (work_queue_convert_v3.cjs). Only this file reads v3
// fields. The v3 log is replayed for Work ownership only; pending Work whose
// pool and profile the policy still routes becomes v6 migrate commits.

// v3Undefined marks a v3 field JavaScript reads as undefined but still names:
// the v6 Work shape then fails validation exactly as the JS converter's does.
type v3Undefined struct{}

func v3Abort(message string, args ...any) error {
	return queueError("ledger_invalid", "v3 conversion aborted: %s", fmt.Sprintf(message, args...))
}

// v3Entry is the converter's view of one v3 Work.
type v3Entry struct {
	work    map[string]any
	state   string
	barrier string
	order   [2]float64
}

// v3Tracked is the v3 Work map in JavaScript Map insertion order.
type v3Tracked struct {
	ids     []string
	entries map[string]*v3Entry
}

func (tracked *v3Tracked) add(id string, entry *v3Entry) {
	if _, ok := tracked.entries[id]; !ok {
		tracked.ids = append(tracked.ids, id)
	}
	tracked.entries[id] = entry
}

// jsText renders a JSON value as a JavaScript template literal does.
func jsText(value any, present bool) string {
	if !present {
		return "undefined"
	}
	switch typed := value.(type) {
	case nil:
		return "null"
	case string:
		return typed
	case json.Number:
		if number, err := strconv.ParseFloat(string(typed), 64); err == nil {
			return strconv.FormatFloat(number, 'f', -1, 64)
		}
		return string(typed)
	case bool:
		return strconv.FormatBool(typed)
	case []any:
		parts := make([]string, len(typed))
		for index, item := range typed {
			if item != nil {
				parts[index] = jsText(item, true)
			}
		}
		return strings.Join(parts, ",")
	case v3Undefined:
		return "undefined"
	default:
		return "[object Object]"
	}
}

// jsTruthy is JavaScript truthiness of a JSON value.
func jsTruthy(value any, present bool) bool {
	if !present {
		return false
	}
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case json.Number:
		number, err := strconv.ParseFloat(string(typed), 64)
		return err != nil || number != 0
	default:
		return true
	}
}

func jsNumber(value any) float64 {
	if number, ok := value.(json.Number); ok {
		if parsed, err := strconv.ParseFloat(string(number), 64); err == nil {
			return parsed
		}
	}
	return 0
}

// jsPropertyOrder orders object keys as JavaScript enumerates them: array
// indices ascending, then the other keys in source order.
func jsPropertyOrder(keys []string) []string {
	var indices, names []string
	for _, key := range keys {
		if number, err := strconv.ParseUint(key, 10, 32); err == nil && number < 1<<32-1 && strconv.FormatUint(number, 10) == key {
			indices = append(indices, key)
		} else {
			names = append(names, key)
		}
	}
	slices.SortStableFunc(indices, func(a, b string) int {
		return cmp.Compare(arrayIndexValue(a), arrayIndexValue(b))
	})
	return append(indices, names...)
}

// arrayIndexValue is the numeric value of a key that jsPropertyOrder or
// arrayIndexKey already accepted as an array index; any other key orders as 0.
func arrayIndexValue(key string) uint64 {
	value, err := strconv.ParseUint(key, 10, 32)
	if err != nil {
		return 0
	}
	return value
}

// jsonObjectKeys returns the source key order of the object at path in data.
func jsonObjectKeys(data []byte, path ...any) []string {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	keys, _ := walkJSONKeys(decoder, path)
	return keys
}

func walkJSONKeys(decoder *json.Decoder, path []any) ([]string, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return nil, nil
	}
	var keys []string
	for index := 0; decoder.More(); index++ {
		match := false
		if delimiter == '{' {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, _ := keyToken.(string)
			keys = append(keys, key)
			match = len(path) > 0 && path[0] == key
		} else {
			match = len(path) > 0 && path[0] == index
		}
		if match {
			return walkJSONKeys(decoder, path[1:])
		}
		var skip json.RawMessage
		if err := decoder.Decode(&skip); err != nil {
			return nil, err
		}
	}
	if len(path) > 0 {
		return nil, io.EOF
	}
	return keys, nil
}

func parseV3Commit(line string, number int) (map[string]any, error) {
	if len(line) > LedgerBytes {
		return nil, v3Abort("line %d is unreadable", number)
	}
	value, err := decodeStrict([]byte(line))
	if err != nil {
		return nil, v3Abort("line %d is unreadable", number)
	}
	commit, _ := value.(map[string]any)
	version, _ := commit["version"].(json.Number)
	if _, named := commit["id"].(string); commit == nil || version == "" || jsNumber(version) != 3 || !named {
		return nil, v3Abort("line %d is not a v3 commit", number)
	}
	return commit, nil
}

func v3Operations(commit map[string]any) ([]any, bool) {
	operations, ok := commit["operations"].([]any)
	return operations, ok
}

func v3Kind(operation any) string {
	record, _ := operation.(map[string]any)
	kind, _ := record["kind"].(string)
	return kind
}

// replayV3Work replays the Work ownership of a whole v3 log from its Checkpoint
// or genesis; an unreadable or inconsistent log aborts the conversion.
func replayV3Work(lines []string) (*v3Tracked, error) {
	tracked := &v3Tracked{entries: map[string]*v3Entry{}}
	if len(lines) == 0 {
		return nil, v3Abort("the v3 log is empty")
	}
	ordinal := 0.0
	var previous any
	start := 0
	first, err := parseV3Commit(lines[0], 1)
	if err != nil {
		return nil, err
	}
	if operations, _ := v3Operations(first); len(operations) > 0 && v3Kind(operations[0]) == "Checkpoint" {
		if recorded, present := first["previous"]; !present || recorded != nil || len(operations) != 1 {
			return nil, v3Abort("a v3 Checkpoint must be the sole operation of the root commit")
		}
		checkpoint, _ := operations[0].(map[string]any)
		snapshot, _ := checkpoint["state"].(map[string]any)
		works, isObject := snapshot["works"].(map[string]any)
		if !isObject {
			return nil, queueError("checkpoint_invalid", "v3 checkpoint has no Work map")
		}
		highest := 0.0
		for _, key := range jsPropertyOrder(jsonObjectKeys([]byte(lines[0]), "operations", 0, "state", "works")) {
			work, _ := works[key].(map[string]any)
			workID, named := work["work_id"].(string)
			state, stated := work["state"].(string)
			if !named || !stated {
				return nil, queueError("checkpoint_invalid", "v3 checkpoint Work record is inconsistent")
			}
			barrier := "none"
			if recorded, ok := work["barrier"].(string); ok {
				barrier = recorded
			}
			position, _ := work["position"].(map[string]any)
			entry := &v3Entry{work: work, state: state, barrier: barrier, order: [2]float64{jsNumber(position["commit"]), jsNumber(position["operation"])}}
			tracked.add(workID, entry)
		}
		for _, id := range tracked.ids {
			highest = max(highest, tracked.entries[id].order[0])
		}
		ordinal = highest + 1
		previous, start = first["id"], 1
	}
	for index := start; index < len(lines); index++ {
		commit := first
		if index != 0 {
			if commit, err = parseV3Commit(lines[index], index+1); err != nil {
				return nil, err
			}
		}
		if recorded, present := commit["previous"]; !present || recorded != previous {
			if index == 0 {
				return nil, v3Abort("line 1 is neither the v3 genesis nor a v3 Checkpoint")
			}
			return nil, v3Abort("line %d does not extend the previous v3 commit", index+1)
		}
		operations, ok := v3Operations(commit)
		if !ok {
			return nil, v3Abort("line %d has no operations", index+1)
		}
		for position, operation := range operations {
			if err := applyV3Operation(tracked, operation, [2]float64{ordinal, float64(position)}, index+1); err != nil {
				return nil, err
			}
		}
		previous = commit["id"]
		ordinal++
	}
	return tracked, nil
}

var v3OwnershipKinds = []string{"Claim", "ClaimCancellation", "Completion", "Result", "DeliveryFailure", "WorkCancellation", "WorkPriority", "IssueLink"}

// applyV3Operation applies the v3 lifecycle effect of one operation.
func applyV3Operation(tracked *v3Tracked, value any, order [2]float64, line int) error {
	operation, _ := value.(map[string]any)
	kind := v3Kind(value)
	if kind == "Checkpoint" {
		return v3Abort("line %d carries a Checkpoint after the log root", line)
	}
	if kind == "Work" {
		workID, named := operation["work_id"].(string)
		if !named {
			return v3Abort("line %d has Work without an ID", line)
		}
		if _, known := tracked.entries[workID]; !known {
			tracked.add(workID, &v3Entry{work: operation, state: "available", barrier: "none", order: order})
		}
		return nil
	}
	if !slices.Contains(v3OwnershipKinds, kind) {
		return nil
	}
	workID, named := operation["work_id"].(string)
	entry := tracked.entries[workID]
	if !named || entry == nil {
		recorded, present := operation["work_id"]
		return v3Abort("line %d names unknown Work %s", line, jsText(recorded, present))
	}
	switch kind {
	case "Claim":
		entry.state = "claimed"
	case "ClaimCancellation":
		if entry.state == "claimed" {
			entry.state = "available"
		}
	case "Completion":
		entry.state = "completed"
		if keepOpen, _ := operation["keep_open"].(bool); keepOpen {
			entry.state = "available"
		}
		entry.barrier = "pending"
	case "Result":
		// A keep-open Work's verified Result reopens its delivery barrier for the next round.
		entry.barrier = "verified"
		if entry.state == "available" {
			entry.barrier = "none"
		}
	case "DeliveryFailure":
		entry.barrier = "failed"
	case "WorkCancellation":
		entry.state = "cancelled"
	case "WorkPriority":
		work := cloneV3Work(entry.work)
		priority, present := operation["priority"]
		work["effective_priority"] = priority
		if !present {
			work["effective_priority"] = v3Undefined{}
		}
		entry.work = work
	case "IssueLink":
		if recorded, present := entry.work["backing_issue"]; !jsTruthy(recorded, present) {
			work := cloneV3Work(entry.work)
			resource, present := operation["resource"]
			work["issue_link"] = resource
			if !present {
				work["issue_link"] = v3Undefined{}
			}
			entry.work = work
		}
	}
	return nil
}

func cloneV3Work(work map[string]any) map[string]any {
	clone := make(map[string]any, len(work)+1)
	for key, value := range work {
		clone[key] = value
	}
	return clone
}

// unresolvedPredecessor is why a v3 predecessor does not satisfy its dependents,
// or "" when v3 would let them run (completed with a verified Result).
func unresolvedPredecessor(entry *v3Entry) string {
	switch {
	case entry == nil:
		return "is not in the v3 ledger"
	case entry.state == "completed" && entry.barrier == "verified":
		return ""
	case entry.state == "completed" && entry.barrier == "failed":
		return "failed delivery in v3"
	case entry.state == "completed":
		return "completed in v3 without a verified Result"
	case entry.state == "cancelled":
		return "was cancelled in v3"
	case entry.state == "claimed":
		return "was still claimed by a v3 run"
	}
	return "is not carried"
}

// v3Field reads a v3 Work field, keeping an absent one as undefined.
func v3Field(work map[string]any, field string) any {
	if value, present := work[field]; present {
		if _, undefined := value.(v3Undefined); !undefined {
			return value
		}
	}
	return v3Undefined{}
}

func v3Defined(value any) bool {
	_, undefined := value.(v3Undefined)
	return !undefined
}

// v3Nullish is JavaScript `?? `'s left side: null or undefined.
func v3Nullish(value any) bool { return value == nil || !v3Defined(value) }

func v3Edges(operation map[string]any) []map[string]any {
	values, _ := operation["depends_on"].([]any)
	edges := make([]map[string]any, 0, len(values))
	for _, value := range values {
		edge, _ := value.(map[string]any)
		edges = append(edges, edge)
	}
	return edges
}

// v6WorkOperations maps pending v3 Work to validated v6 Work operations.
func v6WorkOperations(tracked *v3Tracked, policy *PolicyEnv, warn func(string)) []map[string]any {
	var pending []*v3Entry
	for _, id := range tracked.ids {
		if entry := tracked.entries[id]; entry.state == "available" {
			pending = append(pending, entry)
		}
	}
	slices.SortStableFunc(pending, func(a, b *v3Entry) int {
		if c := cmp.Compare(a.order[0], b.order[0]); c != 0 {
			return c
		}
		return cmp.Compare(a.order[1], b.order[1])
	})
	for _, id := range tracked.ids {
		if entry := tracked.entries[id]; entry.state == "claimed" {
			warn(fmt.Sprintf("v3 Work %s skipped: it is still claimed by a v3 run that cannot finish into the v6 log", jsText(v3Field(entry.work, "work_id"), true)))
		}
	}
	var carriedIDs []string
	carried := map[string]map[string]any{}
	for _, entry := range pending {
		work := entry.work
		workID := jsText(v3Field(work, "work_id"), true)
		pool, poolNamed := v3Field(work, "pool").(string)
		profile, profileNamed := v3Field(work, "worker_profile").(string)
		_, routed := policy.Pools[pool]
		if !poolNamed || !routed || !profileNamed || !slices.Contains(policy.Workers, profile) {
			warn(fmt.Sprintf("v3 Work %s skipped: pool %s / profile %s is not configured", workID, jsText(v3Field(work, "pool"), true), jsText(v3Field(work, "worker_profile"), true)))
			continue
		}
		if v3Defined(v3Field(work, "expires_at")) {
			warn(fmt.Sprintf("v3 Work %s: its v3 deadline is replaced by the 3-day conversion deadline", workID))
		}
		backing := v3Field(work, "backing_issue")
		if v3Nullish(backing) {
			backing = v3Field(work, "issue_link")
		}
		priority := v3Field(work, "effective_priority")
		if v3Nullish(priority) {
			priority = v3Field(work, "priority")
		}
		dependsOn := v3Field(work, "depends_on")
		if v3Nullish(dependsOn) {
			dependsOn = []any{}
		}
		operation := map[string]any{
			"kind": "Work", "work_id": v3Field(work, "work_id"), "graph_id": v3Field(work, "graph_id"), "node_key": v3Field(work, "node_key"),
			"pool": v3Field(work, "pool"), "priority": priority, "worker_profile": v3Field(work, "worker_profile"),
			"payload": v3Field(work, "payload"), "depends_on": dependsOn, "deadline": json.Number(strconv.Itoa(ConversionDeadlineMinutes)),
		}
		if subject := v3Field(work, "subject"); v3Defined(subject) {
			operation["subject"] = subject
		}
		if v3Defined(backing) {
			operation["tracker"] = backing
		}
		if replacement, ok := v3Field(work, "replacement_of").(map[string]any); ok {
			if replaced, present := replacement["work_id"]; present {
				operation["replacement_of"] = map[string]any{"work_id": replaced}
			}
		}
		if _, err := validateWorkValue(operation); err != nil {
			warn(fmt.Sprintf("v3 Work %s skipped: %s", workID, err.Error()))
			continue
		}
		id, _ := operation["work_id"].(string)
		if _, known := carried[id]; !known {
			carriedIDs = append(carriedIDs, id)
		}
		carried[id] = operation
	}
	for changed := true; changed; {
		changed = false
		for _, id := range carriedIDs {
			operation, live := carried[id]
			if !live {
				continue
			}
			for _, edge := range v3Edges(operation) {
				predecessor, _ := edge["work_id"].(string)
				if _, kept := carried[predecessor]; edge["kind"] != "work" || kept {
					continue
				}
				why := unresolvedPredecessor(tracked.entries[predecessor])
				if why == "" {
					continue
				}
				warn(fmt.Sprintf("v3 Work %s skipped: predecessor %s %s", id, predecessor, why))
				delete(carried, id)
				changed = true
				break
			}
		}
	}
	operations := []map[string]any{}
	keyed := 0
	for _, id := range carriedIDs {
		operation, live := carried[id]
		if !live {
			continue
		}
		var kept []any
		satisfied := false
		for _, edge := range v3Edges(operation) {
			predecessor, _ := edge["work_id"].(string)
			if _, carriedEdge := carried[predecessor]; edge["kind"] == "work" && !carriedEdge {
				warn(fmt.Sprintf("v3 Work %s: predecessor %s completed with a verified v3 Result; the edge is satisfied and the Result is not forwarded", id, predecessor))
				satisfied = true
				continue
			}
			kept = append(kept, edge)
		}
		if satisfied {
			operation = cloneV3Work(operation)
			operation["depends_on"] = append([]any{}, kept...)
		}
		operations = append(operations, operation)
		if entry := tracked.entries[id]; entry != nil {
			if fairness, present := entry.work["fairness_key"]; jsTruthy(fairness, present) {
				keyed++
			}
		}
	}
	if keyed > 0 {
		warn(fmt.Sprintf("%d carried v3 Work item(s) dropped their fairness_key: v6 schedules each pool by priority, then FIFO", keyed))
	}
	return operations
}

// V3Conversion is the replacement v6 log of a v3 log.
type V3Conversion struct {
	Content []byte
	Commits []QueueCommit
	State   Projection
}

// ConvertV3Contents builds the replacement v6 log (empty when no v3 Work is
// pending) of a v3 log as administrator actor at the informational time at; it
// fails with ledger_invalid, before any write, when the v3 log cannot be
// replayed completely.
func ConvertV3Contents(contents string, actor Actor, policy *PolicyEnv, warn func(string), at int64) (V3Conversion, error) {
	var lines []string
	for line := range strings.SplitSeq(contents, "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	tracked, err := replayV3Work(lines)
	if err != nil {
		return V3Conversion{}, err
	}
	operations := v6WorkOperations(tracked, policy, warn)
	conversion := V3Conversion{State: NewProjection(), Commits: []QueueCommit{}}
	for offset := 0; offset < len(operations); offset += OperationsPerCommit {
		chunk := operations[offset:min(offset+OperationsPerCommit, len(operations))]
		ids := make([]string, len(chunk))
		encoded := make([]Operation, len(chunk))
		for index, operation := range chunk {
			ids[index], _ = operation["work_id"].(string)
			if encoded[index], err = Op(operation); err != nil {
				return V3Conversion{}, err
			}
		}
		request, err := NewRequest("migrate", actor, WorkIDsParameters{WorkIDs: ids})
		if err != nil {
			return V3Conversion{}, err
		}
		commit := BuildCommit(conversion.State, actor, request, encoded, at)
		if conversion.State, err = AppendCommit(conversion.State, commit); err != nil {
			return V3Conversion{}, err
		}
		line, err := CanonicalValue(commit)
		if err != nil {
			return V3Conversion{}, err
		}
		conversion.Commits = append(conversion.Commits, commit)
		conversion.Content = append(append(conversion.Content, line...), '\n')
	}
	return conversion, nil
}
