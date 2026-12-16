package workqueue

import "encoding/json"

const (
	FileName      = "work-queue.jsonl"
	DefaultBranch = "work-queue"
	// Version is the ledger protocol version; replay rejects every other version.
	Version = 6

	// Protocol v6 bounds shared with the JS runtime.
	OperationsPerCommit       = 256
	LedgerBytes               = 64 * 1024 * 1024
	DeadlineMinutesMax        = 525600
	ConversionDeadlineMinutes = 4320
)

// Closed cancellation and release reasons.
var (
	WorkCancellationReasons = []string{"attempts_exhausted", "operator", "tracker_closed", "worker_contract_obsolete", "deadline_exceeded", "dependency_failed"}
	ReleaseReasons          = []string{"launch_failed", "worker_terminated", "run_terminal", "run_missing", "operator"}
)

// Actor is built from the publishing job's own context; write access to the
// queue branch is the only authority v6 relies on.
type Actor struct {
	Role       string `json:"role"`
	Repository string `json:"repository"`
	Workflow   string `json:"workflow,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	RunAttempt int    `json:"run_attempt,omitempty"`
}

// Request binds an actor, a closed request kind and its parameters.
type Request struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Parameters json.RawMessage `json:"parameters"`
}

// Operation is the canonical JSON of one closed ledger operation.
type Operation = json.RawMessage

// QueueCommit is one line of work-queue.jsonl. At is read only for Work admission and deadline_exceeded.
type QueueCommit struct {
	Version    int         `json:"version"`
	ID         string      `json:"id"`
	Previous   *string     `json:"previous"`
	Request    Request     `json:"request"`
	Actor      Actor       `json:"actor"`
	At         int64       `json:"at"`
	Operations []Operation `json:"operations"`
}

type Resource struct {
	Kind         string `json:"kind"`
	Host         string `json:"host"`
	Repository   string `json:"repository"`
	RepositoryID string `json:"repository_id"`
	ResourceID   string `json:"resource_id"`
	Number       string `json:"number"`
}

// Dependency is either a Work edge (WorkID) or an external Issue/Pull Request gate.
type Dependency struct {
	Kind      string    `json:"kind"`
	WorkID    string    `json:"work_id,omitempty"`
	Resource  *Resource `json:"resource,omitempty"`
	Condition string    `json:"condition,omitempty"`
}

// workEdge and externalEdge are the two closed wire forms of a Dependency.
// They are field-set sources only; Dependency is the decoded form.
type workEdge struct {
	Kind   string `json:"kind"`
	WorkID string `json:"work_id"`
}

type externalEdge struct {
	Kind      string   `json:"kind"`
	Resource  Resource `json:"resource"`
	Condition string   `json:"condition"`
}

type Replacement struct {
	WorkID string `json:"work_id"`
}

// WorkContinuation is the remaining-work context a finish hands to its successor,
// kept beside (never inside) the inherited payload.
type WorkContinuation struct {
	Route     string `json:"route"`
	Message   string `json:"message"`
	Remaining int    `json:"remaining"`
}

// WorkDefinition is the immutable Work operation.
type WorkDefinition struct {
	Kind          string            `json:"kind"`
	WorkID        string            `json:"work_id"`
	GraphID       string            `json:"graph_id"`
	NodeKey       string            `json:"node_key"`
	Pool          string            `json:"pool"`
	Priority      int               `json:"priority"`
	WorkerProfile string            `json:"worker_profile"`
	Payload       json.RawMessage   `json:"payload"`
	DependsOn     []Dependency      `json:"depends_on"`
	Subject       *Resource         `json:"subject,omitempty"`
	Tracker       *Resource         `json:"tracker,omitempty"`
	ReplacementOf *Replacement      `json:"replacement_of,omitempty"`
	Continuation  *WorkContinuation `json:"continuation,omitempty"`
	Deadline      int               `json:"deadline,omitempty"`
}

type ObservationOperation struct {
	Kind          string   `json:"kind"`
	ObservationID string   `json:"observation_id"`
	Resource      Resource `json:"resource"`
	Condition     string   `json:"condition"`
	State         string   `json:"state"`
	StateReason   string   `json:"state_reason,omitempty"`
	Merged        *bool    `json:"merged,omitempty"`
	MergeCommit   string   `json:"merge_commit,omitempty"`
	// ApprovedBy is the account ID of the writer whose close as completed approved the gate.
	ApprovedBy string `json:"approved_by,omitempty"`
}

type ClaimOperation struct {
	Kind       string `json:"kind"`
	WorkID     string `json:"work_id"`
	ClaimID    string `json:"claim_id"`
	DispatchID string `json:"dispatch_id"`
	Handle     string `json:"handle"`
}

type DispatchOperation struct {
	Kind       string `json:"kind"`
	DispatchID string `json:"dispatch_id"`
	State      string `json:"state"`
	RunID      string `json:"run_id"`
	Revision   string `json:"revision"`
}

type BoundOperation struct {
	Kind       string `json:"kind"`
	DispatchID string `json:"dispatch_id"`
	RunID      string `json:"run_id"`
	RunAttempt int    `json:"run_attempt"`
}

type CompletionOperation struct {
	Kind        string          `json:"kind"`
	WorkID      string          `json:"work_id"`
	ClaimID     string          `json:"claim_id"`
	DispatchID  string          `json:"dispatch_id"`
	ClaimHandle string          `json:"claim_handle"`
	Effects     json.RawMessage `json:"effects"`
}

type ClaimCancellationOperation struct {
	Kind    string `json:"kind"`
	WorkID  string `json:"work_id"`
	ClaimID string `json:"claim_id"`
	Reason  string `json:"reason"`
	Message string `json:"message,omitempty"`
}

type WorkCancellationOperation struct {
	Kind    string `json:"kind"`
	WorkID  string `json:"work_id"`
	Reason  string `json:"reason"`
	ClaimID string `json:"claim_id,omitempty"`
}

type ReleaseOperation struct {
	Kind       string `json:"kind"`
	DispatchID string `json:"dispatch_id"`
	Reason     string `json:"reason"`
}

type CheckpointOperation struct {
	Kind     string          `json:"kind"`
	PriorTip string          `json:"prior_tip"`
	State    json.RawMessage `json:"state"`
}

type TrackerLinkOperation struct {
	Kind    string   `json:"kind"`
	WorkID  string   `json:"work_id"`
	Tracker Resource `json:"tracker"`
	ClaimID string   `json:"claim_id,omitempty"`
}

type TrackerUpdateOperation struct {
	Kind     string `json:"kind"`
	WorkID   string `json:"work_id"`
	UpdateID string `json:"update_id"`
	ClaimID  string `json:"claim_id,omitempty"`
}

// WorkSteerOperation records one maintainer instruction posted on a Work's Issue.
type WorkSteerOperation struct {
	Kind      string `json:"kind"`
	WorkID    string `json:"work_id"`
	CommentID string `json:"comment_id"`
	Message   string `json:"message"`
}

// WorkSteering is one recorded steering message of a Work.
type WorkSteering struct {
	CommentID string `json:"comment_id"`
	Message   string `json:"message"`
}

// Request parameters (closed per request kind).

type WorkIDsParameters struct {
	WorkIDs []string `json:"work_ids"`
}

type DispatchProfile struct {
	Workflow string `json:"workflow"`
}

type DispatchParameters struct {
	Pool          string                     `json:"pool"`
	MaxClaims     int                        `json:"max_claims"`
	MaxDispatches int                        `json:"max_dispatches"`
	Concurrency   int                        `json:"concurrency"`
	Profiles      map[string]DispatchProfile `json:"profiles"`
}

type DispatchIDParameters struct {
	DispatchID string `json:"dispatch_id"`
}

type ReleaseParameters struct {
	DispatchID string `json:"dispatch_id"`
	Reason     string `json:"reason"`
}

type CancelWorkParameters struct {
	WorkIDs []string `json:"work_ids"`
	Reason  string   `json:"reason"`
}

type CheckpointParameters struct {
	PriorTip string `json:"prior_tip"`
}

type TrackerLinkParameters struct {
	Operations []Operation `json:"operations"`
}

// Projection records (also the checkpoint state format).

type Position struct {
	Commit    int `json:"commit"`
	Operation int `json:"operation"`
}

type WorkState struct {
	WorkDefinition
	State                string          `json:"state"`
	Position             Position        `json:"position"`
	Attempts             int             `json:"attempts"`
	AdmittedAt           int64           `json:"admitted_at"`
	ClaimID              string          `json:"claim_id,omitempty"`
	CompletionID         string          `json:"completion_id,omitempty"`
	Effects              json.RawMessage `json:"effects,omitempty"`
	CancellationReason   string          `json:"cancellation_reason,omitempty"`
	CancellationCommitID string          `json:"cancellation_commit_id,omitempty"`
	TrackerUpdate        string          `json:"tracker_update,omitempty"`
	Steering             []WorkSteering  `json:"steering,omitempty"`
}

type ClaimState struct {
	ClaimID             string          `json:"claim_id"`
	WorkID              string          `json:"work_id"`
	DispatchID          string          `json:"dispatch_id"`
	Handle              string          `json:"handle"`
	State               string          `json:"state"`
	CommitID            string          `json:"commit_id"`
	RequestID           string          `json:"request_id"`
	Attempt             int             `json:"attempt,omitempty"`
	TerminalCommitID    string          `json:"terminal_commit_id,omitempty"`
	CancellationReason  string          `json:"cancellation_reason,omitempty"`
	CancellationMessage string          `json:"cancellation_message,omitempty"`
	Effects             json.RawMessage `json:"effects,omitempty"`
	TrackerUpdate       string          `json:"tracker_update,omitempty"`
}

type RunBinding struct {
	RunID      string `json:"run_id"`
	RunAttempt int    `json:"run_attempt"`
}

// LaunchRecord is the run and head revision a dispatcher recorded launching for a Dispatch.
type LaunchRecord struct {
	RunID    string `json:"run_id"`
	Revision string `json:"revision"`
}

type DispatchState struct {
	DispatchID    string `json:"dispatch_id"`
	RequestID     string `json:"request_id"`
	CommitID      string `json:"commit_id"`
	Pool          string `json:"pool"`
	WorkerProfile string `json:"worker_profile"`
	Workflow      string `json:"workflow"`
	// ReservedBy is the dispatcher run attempt whose dispatch_next reserved the Dispatch;
	// only it records the launch, so maintenance judges a reserved Dispatch by its state.
	ReservedBy RunBinding    `json:"reserved_by"`
	State      string        `json:"state"`
	Run        *RunBinding   `json:"run"`
	Launch     *LaunchRecord `json:"launch"`
	// Claims holds the Dispatch's sole Claim: one Claim per Dispatch is a replay rule.
	Claims [1]string `json:"claims"`
}

type Stats struct {
	Work         int `json:"work"`
	Available    int `json:"available"`
	Claimed      int `json:"claimed"`
	Completed    int `json:"completed"`
	Cancelled    int `json:"cancelled"`
	Claims       int `json:"claims"`
	Dispatches   int `json:"dispatches"`
	Transactions int `json:"transactions"`
	Nodes        int `json:"nodes"`
}

// Projection is the state derived by replaying the ledger in file order.
// Its JSON-tagged fields define the CheckpointState wire record.
type Projection struct {
	Repository string `json:"repository"`
	Tip        string `json:"tip"`
	// Commits is the ordinal of the next commit, including history folded into a checkpoint.
	Commits      int                             `json:"commits"`
	Works        map[string]*WorkState           `json:"works"`
	Claims       map[string]*ClaimState          `json:"claims"`
	Dispatches   map[string]*DispatchState       `json:"dispatches"`
	Observations map[string]ObservationOperation `json:"observations"`
	Requests     []string                        `json:"requests"`
	WorkCreators map[string]Actor                `json:"work_creators"`
	Stats        Stats                           `json:"-"`
	View         ProjectionView                  `json:"-"`
	Canonical    json.RawMessage                 `json:"-"`
}

// ProjectionView carries precomputed read-only views from the JS runtime.
type ProjectionView struct {
	DispatchOrder []string                    `json:"dispatch_order"`
	Dependencies  map[string]DependencyStatus `json:"dependencies"`
	Eligible      map[string][]string         `json:"eligible"`
	Gates         map[string][]string         `json:"gates"`
}

// DependencyStatus reports whether an available Work's dependencies are satisfied.
type DependencyStatus struct {
	Ready  bool   `json:"ready"`
	Reason string `json:"reason"`
}

// DispatchOrder returns Dispatch IDs in causal admission order.
func (state Projection) DispatchOrder() []string {
	return state.View.DispatchOrder
}

// DependencyStatus returns the precomputed dependency status for an available Work.
func (state Projection) DependencyStatus(work *WorkState) (bool, string) {
	if work == nil {
		return false, ""
	}
	status, ok := state.View.Dependencies[work.WorkID]
	if !ok {
		return false, ""
	}
	return status.Ready, status.Reason
}

// EligibleWork returns pool Work in dispatch order: priority ascending, then causal FIFO.
func (state Projection) EligibleWork(pool string) []*WorkState {
	ids := state.View.Eligible[pool]
	eligible := make([]*WorkState, 0, len(ids))
	for _, id := range ids {
		if work, ok := state.Works[id]; ok {
			eligible = append(eligible, work)
		}
	}
	return eligible
}

// FIFOCompare orders Work by causal admission position.
func FIFOCompare(a, b Position) int {
	if a.Commit != b.Commit {
		return a.Commit - b.Commit
	}
	return a.Operation - b.Operation
}

// Assignment is the worker's view of one Dispatch.
type Assignment struct {
	DispatchID string            `json:"dispatch_id"`
	Claims     []AssignmentClaim `json:"claims"`
}

type AssignmentClaim struct {
	Handle       string            `json:"handle"`
	ClaimID      string            `json:"claim_id"`
	WorkID       string            `json:"work_id"`
	Work         json.RawMessage   `json:"work"`
	ResultRefs   []ResultReference `json:"result_refs"`
	Continuation *WorkContinuation `json:"continuation,omitempty"`
	Steering     []WorkSteering    `json:"steering,omitempty"`
}

type ResultReference struct {
	WorkID         string          `json:"work_id"`
	ResultCommitID string          `json:"result_commit_id"`
	Descriptor     json.RawMessage `json:"descriptor"`
}
