//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// Trusted Issue events (work_queue_issue_events.cjs, cancel_work_queue_closed_issue.cjs,
// steer_work_queue_issue.cjs): a closed tracking Issue cancels its Work, a writer's
// comment steers it, and a committed change is projected onto Issues at once.

const issueClosedReason = "tracker_closed"

// issueSteeringRoles are the repository roles whose comments steer Work.
var issueSteeringRoles = []string{"admin", "maintain", "write"}

// issueEventResult is a handler outcome.
type issueEventResult struct {
	Status    string
	Committed bool
}

// issueEventObject is a payload object member, or nil.
func issueEventObject(payload map[string]any, key string) map[string]any {
	object, _ := payload[key].(map[string]any)
	return object
}

// issueMember is String(object[key]) as a template literal renders it.
func issueMember(object map[string]any, key string) string {
	value, present := object[key]
	return jsText(value, present)
}

// issueMemberTruthy is the JavaScript truthiness of object[key].
func issueMemberTruthy(object map[string]any, key string) bool {
	value, present := object[key]
	return jsTruthy(value, present)
}

// issueBackedWork is the Work tracked by the native Issue issueID in repository.
func issueBackedWork(state Projection, repository, issueID string) *WorkState {
	for _, work := range state.Works {
		if issue := work.Tracker; issue != nil && issue.Kind == "issue" && issue.ResourceID == issueID && strings.EqualFold(issue.Repository, repository) {
			return work
		}
	}
	return nil
}

func issueTerminal(work *WorkState) bool {
	return work.State == "completed" || work.State == "cancelled"
}

// cancelClosedIssue cancels the Work backed by a closed Issue: available Work
// directly, claimed Work with its Dispatch released in the same commit.
func cancelClosedIssue(ctx context.Context, runtime *Runtime, client GitHub, eventName string, payload map[string]any) (issueEventResult, error) {
	if eventName != "issues" || payload["action"] != "closed" {
		return issueEventResult{Status: "ignored"}, nil
	}
	issue := issueEventObject(payload, "issue")
	_, hasID := issue["id"]
	number, numberErr := strconv.ParseInt(issueMember(issue, "number"), 10, 64)
	if _, isNumber := issue["number"].(json.Number); issue == nil || issueMemberTruthy(issue, "pull_request") || !hasID || !isNumber || numberErr != nil || number > maxSafeInteger || number < -maxSafeInteger {
		return issueEventResult{}, queueError("issue_binding_invalid", "Issue closure event has no Issue")
	}
	owner, repo, err := runtime.Repository()
	if err != nil {
		return issueEventResult{}, err
	}
	repository := owner + "/" + repo
	issueID := issueMember(issue, "id")
	queue, err := runtime.OpenQueue("producer", nil)
	if err != nil {
		return issueEventResult{}, err
	}
	snapshot, err := queue.Load(ctx)
	if err != nil {
		return issueEventResult{}, err
	}
	work := issueBackedWork(snapshot.State, repository, issueID)
	if work == nil {
		return issueEventResult{Status: "unbound"}, nil
	}
	if work.State != "available" && work.State != "claimed" {
		runtime.Info("Work " + work.WorkID + " is " + work.State + "; Issue closure does not cancel it")
		return issueEventResult{Status: work.State}, nil
	}
	api := issueAPI{client: client, owner: owner, repo: repo}
	// The live Issue is re-read on every publication attempt: a delayed or rerun
	// close event must not cancel Work after its Issue was reopened or replaced.
	stillClosed := func() (bool, error) {
		live, err := api.get(ctx, int(number))
		if err != nil {
			return false, err
		}
		if live.ID.String() == issueID && live.State == "closed" && !live.isPullRequest() {
			return true, nil
		}
		runtime.Info("Issue #" + strconv.FormatInt(number, 10) + " is no longer closed; Work " + work.WorkID + " stays " + work.State)
		return false, nil
	}
	var published Publication
	if work.State == "available" {
		published, err = queue.Publish(ctx, "cancel_work", CancelWorkParameters{WorkIDs: []string{work.WorkID}, Reason: issueClosedReason}, func(latest Projection, _ Request) ([]Operation, error) {
			if current := latest.Works[work.WorkID]; current == nil || current.State != "available" {
				return nil, nil
			}
			if closed, err := stillClosed(); err != nil || !closed {
				return nil, err
			}
			operation, err := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: work.WorkID, Reason: issueClosedReason})
			return []Operation{operation}, err
		})
	} else {
		claimID := work.ClaimID
		dispatchID := snapshot.State.Claims[claimID].DispatchID
		reconciler := queue
		reconciler.Actor.Role = "reconciler"
		published, err = reconciler.Publish(ctx, "release", ReleaseParameters{DispatchID: dispatchID, Reason: "operator"}, func(latest Projection, _ Request) ([]Operation, error) {
			if current := latest.Works[work.WorkID]; current == nil || current.State != "claimed" || current.ClaimID != claimID {
				return nil, nil
			}
			if closed, err := stillClosed(); err != nil || !closed {
				return nil, err
			}
			release, err := Op(ReleaseOperation{Kind: "Release", DispatchID: dispatchID, Reason: "operator"})
			if err != nil {
				return nil, err
			}
			cancellation, err := Op(WorkCancellationOperation{Kind: "WorkCancellation", WorkID: work.WorkID, Reason: issueClosedReason, ClaimID: claimID})
			return []Operation{release, cancellation}, err
		})
	}
	if err != nil {
		return issueEventResult{}, err
	}
	status := "unbound"
	if current := published.State.Works[work.WorkID]; current != nil {
		status = current.State
	}
	runtime.Info("Work queue Issue closure: Work " + work.WorkID + " is " + status)
	return issueEventResult{Status: status, Committed: published.Committed}, nil
}

// steerIssueWork records a writer's comment on a tracking Issue as a WorkSteer
// of its Work; reactions acknowledge it (eyes recorded, confused rejected).
func steerIssueWork(ctx context.Context, runtime *Runtime, client GitHub, eventName string, payload map[string]any) (issueEventResult, error) {
	issue := issueEventObject(payload, "issue")
	comment := issueEventObject(payload, "comment")
	user := issueEventObject(comment, "user")
	if eventName != "issue_comment" || payload["action"] != "created" || issue == nil || issueMemberTruthy(issue, "pull_request") || comment == nil || user["type"] == "Bot" {
		return issueEventResult{Status: "ignored"}, nil
	}
	body := ""
	if value := comment["body"]; value != nil {
		body = issueMember(comment, "body")
	}
	message := reportTrim(strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n"))
	if message == "" {
		return issueEventResult{Status: "ignored"}, nil
	}
	owner, repo, err := runtime.Repository()
	if err != nil {
		return issueEventResult{}, err
	}
	queue, err := runtime.OpenQueue("projector", nil)
	if err != nil {
		return issueEventResult{}, err
	}
	snapshot, err := queue.Load(ctx)
	if err != nil {
		return issueEventResult{}, err
	}
	work := issueBackedWork(snapshot.State, owner+"/"+repo, issueMember(issue, "id"))
	if work == nil {
		return issueEventResult{Status: "unbound"}, nil
	}
	api := issueAPI{client: client, owner: owner, repo: repo}
	commentID := issueMember(comment, "id")
	login := issueMember(user, "login")
	// Any permission lookup failure denies.
	if role, err := api.permission(ctx, login); err != nil || !role.MatchesRepositoryRole(issueSteeringRoles) {
		runtime.Info("Comment " + commentID + " on Issue #" + issueMember(issue, "number") + " is not from a writer; Work " + work.WorkID + " is not steered")
		return issueEventResult{Status: "unauthorized"}, nil
	}
	react := func(content string) {
		if err := api.react(ctx, commentID, content); err != nil {
			runtime.Warning("Work queue steering reaction failed: " + issueErrorMessage(err))
		}
	}
	rejected := func(reason string) (issueEventResult, error) {
		runtime.Info("Comment " + commentID + " does not steer Work " + work.WorkID + ": " + reason)
		react("confused")
		return issueEventResult{Status: "rejected"}, nil
	}
	if err := validateSteerMessage(message); err != nil {
		return rejected(err.Error())
	}
	if issueTerminal(work) {
		return rejected("Work is " + work.State)
	}
	operation, err := Op(WorkSteerOperation{Kind: "WorkSteer", WorkID: work.WorkID, CommentID: commentID, Message: message})
	if err != nil {
		return issueEventResult{}, err
	}
	recorded := func(work *WorkState) bool {
		for _, entry := range work.Steering {
			if entry.CommentID == commentID {
				return true
			}
		}
		return false
	}
	published, err := queue.Publish(ctx, "tracker_link", TrackerLinkParameters{Operations: []Operation{operation}}, func(latest Projection, _ Request) ([]Operation, error) {
		current := latest.Works[work.WorkID]
		if current == nil || issueTerminal(current) || recorded(current) || len(current.Steering) >= SteerMessages {
			return nil, nil
		}
		return []Operation{operation}, nil
	})
	if err != nil {
		return issueEventResult{}, err
	}
	if current := published.State.Works[work.WorkID]; current == nil || !recorded(current) {
		state := "gone"
		if current != nil {
			state = current.State
		}
		return rejected("Work is " + state + " or holds " + strconv.Itoa(SteerMessages) + " steering messages")
	}
	react("eyes")
	runtime.Info("Work queue steering: comment " + commentID + " recorded on Work " + work.WorkID)
	return issueEventResult{Status: "steered", Committed: published.Committed}, nil
}

// HandleIssueEvent routes a trusted Issue event: closed → cancel, comment → steer.
// A committed change is projected onto Issues.
func HandleIssueEvent(ctx context.Context, runtime *Runtime) error {
	payload, err := runtime.Event()
	if err != nil {
		return err
	}
	eventName := runtime.Getenv("GITHUB_EVENT_NAME")
	handler := cancelClosedIssue
	switch {
	case eventName == "issues" && payload["action"] == "closed":
	case eventName == "issue_comment" && payload["action"] == "created":
		handler = steerIssueWork
	default:
		return nil
	}
	client, err := runtime.GitHub(TokenQueue)
	if err != nil {
		return err
	}
	result, err := handler(ctx, runtime, client, eventName, payload)
	if err != nil || !result.Committed {
		return err
	}
	policy, err := ReadPolicyEnv(runtime.Env)
	if err != nil {
		runtime.Warning("Work queue Issue projection skipped: " + issueErrorMessage(err))
		return nil
	}
	projector, err := runtime.GitHub(TokenProjector)
	if err != nil {
		return err
	}
	ProjectIssues(ctx, runtime, projector, policy, nil)
	return nil
}
