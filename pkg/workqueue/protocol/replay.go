package protocol

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var replayLog = logger.New("workqueue:replay")

var commitShape = shapeOf[QueueCommit]()

var operationIdentityFields = []string{"work_id", "claim_id", "dispatch_id", "handle", "claim_handle", "observation_id", "comment_id", "update_id", "prior_tip"}

func validateObservationValue(operation object) error {
	resource, err := ValidateResourceValue(operation["resource"])
	if err != nil {
		return err
	}
	kind := resource.Kind
	condition, isCondition := operation["condition"].(string)
	state, isState := operation["state"].(string)
	if !isCondition || !isState || !slices.Contains(conditionsFor(kind), condition) || !slices.Contains(ObservationStates, state) {
		return QueueError("observation_invalid", "typed condition/state is invalid")
	}
	if Has(operation, "state_reason") {
		if reason, ok := operation["state_reason"].(string); !ok || !slices.Contains([]string{"completed", "not_planned", "reopened"}, reason) {
			return QueueError("observation_invalid", "invalid Issue state_reason")
		}
	}
	if Has(operation, "merged") {
		if _, ok := operation["merged"].(bool); !ok {
			return QueueError("observation_invalid", "merged must be boolean")
		}
	}
	if Has(operation, "merge_commit") {
		if _, err := Identity(operation["merge_commit"], "merge commit"); err != nil {
			return err
		}
	}
	if kind == "issue" && (Has(operation, "merged") || Has(operation, "merge_commit")) {
		return QueueError("observation_invalid", "an Issue cannot carry pull request merge evidence")
	}
	// A ready approval names the writer who closed the Issue as completed; nothing else carries a closer.
	approval := condition == "approved" && state == "ready"
	if approval != Has(operation, "approved_by") {
		return QueueError("observation_invalid", "approved_by belongs exactly to a ready approved Issue gate")
	}
	if approval {
		if _, err := Decimal(operation["approved_by"], "approved_by", "observation_invalid"); err != nil {
			return err
		}
	}
	if state == "ready" {
		if kind == "pull_request" && (operation["merged"] != true || operation["merge_commit"] == nil || operation["merge_commit"] == "") {
			return QueueError("observation_invalid", "a ready pull request gate requires its merge commit")
		}
		if (condition == "completed" || approval) && operation["state_reason"] != "completed" {
			return QueueError("observation_invalid", "a ready completed Issue gate requires state_reason completed")
		}
	}
	return nil
}

// operationRecord is one validated generic operation: its kind, its Work identity
// (when present) and, once part of a commit, its canonical bytes.
type operationRecord struct {
	value  object
	kind   string
	workID string
	data   Operation
}

// ValidateOperationValue checks an operation's fields against its kind.
func ValidateOperationValue(value any) (operationRecord, error) {
	operation, ok := value.(map[string]any)
	kind, isString := operation["kind"].(string)
	strategy, known := OperationKindTable[kind]
	if !ok || !isString || !known {
		return operationRecord{}, QueueError("request_invalid", "unknown queue operation")
	}
	if _, err := Closed(operation, strategy.Shape.Required, strategy.Shape.Optional, kind, "request_invalid"); err != nil {
		return operationRecord{}, err
	}
	record := operationRecord{value: operation, kind: kind}
	for _, field := range operationIdentityFields {
		if !Has(operation, field) {
			continue
		}
		text, err := Identity(operation[field], field)
		if err != nil {
			return operationRecord{}, err
		}
		if field == "work_id" {
			record.workID = text
		}
	}
	if strategy.validate == nil {
		return record, nil
	}
	return record, strategy.validate(operation)
}

func authorizeOperation(role, requestKind string, operation operationRecord) error {
	kind := operation.kind
	if !slices.Contains(RequestKindTable[requestKind].Operations, kind) {
		return QueueError("request_invalid", "%s cannot carry %s", requestKind, kind)
	}
	unauthorized := QueueError("unauthorized_operation", "%s cannot publish %s through %s", role, kind, requestKind)
	if !slices.Contains(OperationKindTable[kind].Roles, role) {
		return unauthorized
	}
	if kind == "WorkCancellation" && (role == "worker" && requestKind != "finish" || role == "dispatcher" && requestKind != "launch") {
		return unauthorized
	}
	if kind == "Release" && role == "dispatcher" && operation.value["reason"] != "launch_failed" {
		return unauthorized
	}
	if requestKind == "migrate" && role != "administrator" {
		return unauthorized
	}
	// Only a finish hands off: submit and migrate cannot mint a continuation (or, structurally, its approval gate).
	if kind == "Work" && requestKind != "finish" && Has(operation.value, "continuation") {
		return QueueError("request_invalid", "%s cannot carry a continuation", requestKind)
	}
	return nil
}

// commitRecord is one validated commit with its validated operations in order.
type commitRecord struct {
	commit     QueueCommit
	operations []operationRecord
}

// validateCommitRecord validates one generic commit record and returns its typed form.
func validateCommitRecord(value any) (commitRecord, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return commitRecord{}, QueueError("ledger_invalid", "QueueCommit must be an object")
	}
	id, previous, err := validateCommitHeader(record)
	if err != nil {
		return commitRecord{}, err
	}
	actor, role, err := ValidateActorValue(record["actor"])
	if err != nil {
		return commitRecord{}, err
	}
	request, err := validateRequestValue(record["request"], actor)
	if err != nil {
		return commitRecord{}, err
	}
	operations, err := validateCommitOperations(record["operations"], role, request.kind)
	if err != nil {
		return commitRecord{}, err
	}
	if request.kind == "tracker_link" {
		if err := requireSameOperations(request.parameters["operations"], record["operations"]); err != nil {
			return commitRecord{}, err
		}
	}
	if id != CommitID(previous, request.id) {
		return commitRecord{}, QueueError("ledger_invalid", "commit ID does not bind its predecessor and request")
	}
	var commit QueueCommit
	if err := DecodeInto(record, &commit); err != nil {
		return commitRecord{}, QueueError("ledger_invalid", "QueueCommit: %v", err)
	}
	commit.Operations = make([]Operation, 0, len(operations))
	for _, operation := range operations {
		commit.Operations = append(commit.Operations, operation.data)
	}
	return commitRecord{commit: commit, operations: operations}, nil
}

const OlderLedgerRecovery = "If the ledger is older, no conversion is available. Pause all queue writers and wait for in-flight runs to finish. Follow the work-queue reference (Older ledgers) to record pending Work, archive and delete the queue branch, then restage the Work you need."

// UnsupportedProtocol rejects a ledger of another protocol version.
func UnsupportedProtocol() error {
	return QueueError("unsupported_protocol", "work queue protocol v6 required. "+OlderLedgerRecovery)
}

// validateCommitHeader checks the protocol version, the closed commit fields, the
// commit identity, its predecessor and its informational time.
func validateCommitHeader(record object) (string, *string, error) {
	if recorded, isNumber := record["version"].(json.Number); !isNumber || string(recorded) != strconv.Itoa(Version) {
		return "", nil, UnsupportedProtocol()
	}
	if _, err := Closed(record, commitShape.Required, commitShape.Optional, "QueueCommit", "ledger_invalid"); err != nil {
		return "", nil, err
	}
	id, err := Identity(record["id"], "commit ID")
	if err != nil {
		return "", nil, err
	}
	var previous *string
	if record["previous"] != nil {
		text, err := Identity(record["previous"], "predecessor")
		if err != nil {
			return "", nil, err
		}
		previous = &text
	}
	if _, err := Integer(record["at"], 0, MaxSafeInteger, "commit time"); err != nil {
		return "", nil, err
	}
	return id, previous, nil
}

// validateCommitOperations validates, authorizes and canonicalizes every operation
// of a commit.
func validateCommitOperations(value any, role, requestKind string) ([]operationRecord, error) {
	operations, isArray := value.([]any)
	if !isArray || len(operations) < 1 || len(operations) > OperationsPerCommit {
		return nil, QueueError("request_invalid", "QueueCommit requires 1..%d operations", OperationsPerCommit)
	}
	records := make([]operationRecord, 0, len(operations))
	for _, operation := range operations {
		record, err := ValidateOperationValue(operation)
		if err != nil {
			return nil, err
		}
		if err := authorizeOperation(role, requestKind, record); err != nil {
			return nil, err
		}
		if record.data, err = CanonicalGeneric(record.value); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// requireSameOperations requires an tracker_link commit to carry exactly the
// Operations its request names.
func requireSameOperations(requested, committed any) error {
	left, err := CanonicalGeneric(requested)
	if err != nil {
		return err
	}
	right, err := CanonicalGeneric(committed)
	if err != nil {
		return err
	}
	if !bytes.Equal(left, right) {
		return QueueError("request_invalid", "tracker_link operations differ from its request")
	}
	return nil
}

// ApplyCommitValue validates and applies one generic commit to state in place.
func (state *Projection) ApplyCommitValue(value any) error {
	record, err := validateCommitRecord(value)
	if err != nil {
		return err
	}
	commit := record.commit
	if slices.ContainsFunc(record.operations, func(operation operationRecord) bool { return operation.kind == "Checkpoint" }) {
		return QueueError("checkpoint_invalid", "a Checkpoint must be the sole first line of the log")
	}
	if err := state.checkCommitLineage(commit); err != nil {
		return err
	}
	// submit/migrate admit their batch up front (forward references); a finish
	// admits each continuation right after its paired Completion.
	if commit.Request.Kind != "finish" {
		if err := state.admitFreshWork(record.operations); err != nil {
			return err
		}
	}
	ordinal := state.Commits
	var previous *operationRecord
	for index, operation := range record.operations {
		if operation.kind == "Work" && commit.Request.Kind == "finish" {
			if err := state.admitContinuation(commit, operation, previous); err != nil {
				return err
			}
		}
		if err := state.applyOperation(operation.kind, operation.data, commit, ordinal, index); err != nil {
			return err
		}
		previous = &record.operations[index]
	}
	state.Requests[commit.Request.ID] = struct{}{}
	state.Tip = commit.ID
	state.Commits++
	state.Transactions = append(state.Transactions, commit)
	return nil
}

// admitContinuation admits a finish-carried Work: fresh, immediately after its
// parent's Completion (previous) of the request's Dispatch, exactly ContinuationChild
// of that parent, and validated against the projection that already counts the
// parent as completed.
func (state *Projection) admitContinuation(commit QueueCommit, operation operationRecord, previous *operationRecord) error {
	parameters, err := decodeParameters[DispatchIDParameters](commit.Request)
	if err != nil {
		return err
	}
	if previous == nil || previous.kind != "Completion" || previous.value["dispatch_id"] != parameters.DispatchID {
		return QueueError("request_invalid", "a finish-carried Work must immediately follow its parent's Completion of the request's Dispatch")
	}
	if _, exists := state.Works[operation.workID]; exists {
		return QueueError("request_invalid", "a continuation must be fresh Work")
	}
	parentID, ok := previous.value["work_id"].(string)
	if !ok {
		return QueueError("request_invalid", "a finish-carried Work must be the continuation of a Completion in this commit")
	}
	parent := state.Works[parentID]
	var work WorkDefinition
	if err := DecodeInto(operation.value, &work); err != nil {
		return err
	}
	if work.Continuation == nil || parent == nil || parent.CompletionID != commit.ID {
		return QueueError("request_invalid", "a finish-carried Work must be the continuation of a Completion in this commit")
	}
	var approval *Resource
	for _, edge := range work.DependsOn {
		if edge.Kind == "issue" && edge.Condition == "approved" {
			approval = edge.Resource
			break
		}
	}
	child, err := ContinuationChild(parent.WorkDefinition, *work.Continuation, approval)
	if err != nil {
		return err
	}
	expected, err := CanonicalValue(child)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, operation.data) {
		return QueueError("request_invalid", "a continuation must inherit exactly from its parent")
	}
	// An automatic hop spends one unit of its parent's budget; a zero balance cannot hand off.
	if work.Continuation.Route == "workqueue" && parent.Continuation != nil && work.Continuation.Remaining >= parent.Continuation.Remaining {
		return QueueError("request_invalid", "an automatic continuation must decrease its remaining budget")
	}
	return state.validateGraphAdmission([]any{operation.value})
}

// checkCommitLineage requires a commit to extend the causal tip from the queue
// repository with a fresh request, and migrate commits to form the genesis.
func (state *Projection) checkCommitLineage(commit QueueCommit) error {
	if (commit.Previous == nil) != (state.Tip == "") || commit.Previous != nil && *commit.Previous != state.Tip {
		return QueueError("ledger_invalid", "commit does not extend the causal tip")
	}
	if state.Tip == "" {
		if commit.Actor.Role == "worker" {
			return QueueError("actor_unauthorized", "a worker cannot create the queue genesis")
		}
		state.Repository = commit.Actor.Repository
	} else if commit.Actor.Repository != state.Repository {
		return QueueError("actor_unauthorized", "foreign queue repository")
	}
	if _, reused := state.Requests[commit.Request.ID]; reused {
		return QueueError("request_reused", "request is already committed")
	}
	if commit.Request.Kind == "migrate" && slices.ContainsFunc(state.Transactions, func(prior QueueCommit) bool { return prior.Request.Kind != "migrate" }) {
		return QueueError("request_invalid", "migrate commits must form the log genesis")
	}
	return nil
}

// admitFreshWork validates graph admission of the Work a commit introduces.
func (state *Projection) admitFreshWork(operations []operationRecord) error {
	fresh := map[string][]any{}
	freshOrder := []string{}
	for _, operation := range operations {
		if operation.kind != "Work" {
			continue
		}
		if _, exists := state.Works[operation.workID]; exists {
			continue
		}
		if _, seen := fresh[operation.workID]; !seen {
			freshOrder = append(freshOrder, operation.workID)
		}
		fresh[operation.workID] = append(fresh[operation.workID], operation.value)
	}
	if len(freshOrder) == 0 {
		return nil
	}
	nodes := []any{}
	for _, id := range freshOrder {
		nodes = append(nodes, fresh[id]...)
	}
	return state.validateGraphAdmission(nodes)
}

func isCheckpointRecord(value any) bool {
	record, ok := value.(map[string]any)
	if !ok {
		return false
	}
	operations, ok := record["operations"].([]any)
	if ok && len(operations) > 0 {
		first, isObject := operations[0].(map[string]any)
		return isObject && first["kind"] == "Checkpoint"
	}
	return false
}

// ReplayValues replays generic commit records in file order. A Checkpoint may only be line 1.
func ReplayValues(records []any) (Projection, error) {
	state := NewProjection()
	for index, record := range records {
		if index == 0 && isCheckpointRecord(record) {
			restored, err := restoreCheckpointValue(record)
			if err != nil {
				return Projection{}, err
			}
			state = restored
			continue
		}
		if err := state.ApplyCommitValue(record); err != nil {
			return Projection{}, err
		}
	}
	state.ProjectStats()
	return state, nil
}

// Replay replays typed commits in order.
func Replay(commits []QueueCommit) (Projection, error) {
	values := make([]any, 0, len(commits))
	for _, commit := range commits {
		value, err := GenericValue(commit)
		if err != nil {
			return Projection{}, err
		}
		values = append(values, value)
	}
	return ReplayValues(values)
}

func parseRecords(data []byte) ([]any, error) {
	if len(data) > LedgerBytes {
		return nil, QueueError("resource_limit", "ledger exceeds its byte bound")
	}
	if len(data) == 0 || !bytes.HasSuffix(data, []byte{'\n'}) {
		return nil, QueueError("ledger_invalid", "queue log must be nonempty and newline terminated")
	}
	records := []any{}
	for number, line := range bytes.Split(data[:len(data)-1], []byte{'\n'}) {
		if strings.TrimSpace(string(line)) == "" {
			return nil, QueueError("ledger_invalid", "empty or truncated log record at line %d", number+1)
		}
		value, err := DecodeStrict(line)
		if err != nil {
			if ErrorCode(err) == "" {
				return nil, QueueError("codec_invalid", "line %d: %v", number+1, err)
			}
			return nil, err
		}
		records = append(records, value)
	}
	return records, nil
}

// ReplayLedger parses and replays the bytes of work-queue.jsonl.
func ReplayLedger(data []byte) (Projection, error) {
	records, err := parseRecords(data)
	if err != nil {
		return Projection{}, err
	}
	state, err := ReplayValues(records)
	if err != nil {
		return Projection{}, err
	}
	replayLog.Printf("replayed %d commits, %d works", len(state.Transactions), len(state.Works))
	return state, nil
}

// Serialize replays commits and returns their canonical newline-terminated log.
func Serialize(commits []QueueCommit) ([]byte, error) {
	state, err := Replay(commits)
	if err != nil {
		return nil, err
	}
	return SerializeTransactions(state.Transactions)
}

func SerializeTransactions(commits []QueueCommit) ([]byte, error) {
	var buffer bytes.Buffer
	for _, commit := range commits {
		data, err := CanonicalValue(commit)
		if err != nil {
			return nil, err
		}
		buffer.Write(data)
		buffer.WriteByte('\n')
	}
	return buffer.Bytes(), nil
}

// AppendCommit validates commit against a copy of state and returns the new projection.
func AppendCommit(state Projection, commit QueueCommit) (Projection, error) {
	next := state.Clone()
	value, err := GenericValue(commit)
	if err != nil {
		return Projection{}, err
	}
	if err := next.ApplyCommitValue(value); err != nil {
		return Projection{}, err
	}
	next.ProjectStats()
	return next, nil
}
