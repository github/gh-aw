//go:build !js && !wasm

package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

// Issue REST and GraphQL calls of the projector, including the
// planning-status reads.

const (
	// issueRecentComments bounds the comments comment-marker idempotence inspects.
	issueRecentComments = 30
	// issueLabelledPages and issuePageSize bound the open labelled Issues inspected.
	issueLabelledPages = 3
	issuePageSize      = 100
)

// issueRecord is the REST Issue as the projector reads it.
type issueRecord struct {
	ID           json.Number        `json:"id"`
	Number       int                `json:"number"`
	Title        string             `json:"title"`
	Body         *string            `json:"body"`
	State        string             `json:"state"`
	Labels       []json.RawMessage  `json:"labels"`
	User         *issueUser         `json:"user"`
	Comments     int                `json:"comments"`
	Status       *issueStatus       `json:"status"`
	PullRequest  json.RawMessage    `json:"pull_request"`
	Dependencies *issueDependencies `json:"issue_dependencies_summary"`
}

// issueDependencies is the REST issue_dependencies_summary; nil where GitHub omits it.
type issueDependencies struct {
	BlockedBy int `json:"blocked_by"`
}

type issueUser struct {
	ID    json.Number `json:"id"`
	Type  string      `json:"type"`
	Login *string     `json:"login"`
}

type issueStatus struct {
	ID       json.Number `json:"id"`
	Name     *string     `json:"name"`
	Category *string     `json:"category"`
}

func (issue issueRecord) body() string {
	if issue.Body == nil {
		return ""
	}
	return *issue.Body
}

// authorID is String(user.id), or "" without one.
func (issue issueRecord) authorID() string {
	if issue.User == nil {
		return ""
	}
	return issue.User.ID.String()
}

func (issue issueRecord) isPullRequest() bool {
	return len(issue.PullRequest) > 0 && string(issue.PullRequest) != "null" && string(issue.PullRequest) != "false"
}

func (issue issueRecord) statusCategory() string {
	if issue.Status == nil || issue.Status.Category == nil {
		return ""
	}
	return *issue.Status.Category
}

// labelNames are the Issue's label names (a label is a string or {name}).
func (issue issueRecord) labelNames() []string {
	names := []string{}
	for _, raw := range issue.Labels {
		var name string
		if json.Unmarshal(raw, &name) != nil {
			var object struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &object); err != nil {
				issuesLog.Printf("label is neither a name nor an object: %v", err)
			}
			name = object.Name
		}
		names = append(names, name)
	}
	return names
}

// issueComment is a recent comment: its ID, body and author account ID.
type issueComment struct {
	ID, Body, Author string
}

// issueAPI addresses the Issues of one repository.
type issueAPI struct {
	client      gitHub
	owner, repo string
}

func (api issueAPI) path(format string, args ...any) string {
	return "/repos/" + url.PathEscape(api.owner) + "/" + url.PathEscape(api.repo) + fmt.Sprintf(format, args...)
}

// repositoryID is the native repository ID.
func (api issueAPI) repositoryID(ctx context.Context) (string, error) {
	var data struct {
		ID json.Number `json:"id"`
	}
	if _, err := restjson(ctx, api.client, http.MethodGet, api.path(""), nil, &data); err != nil {
		return "", err
	}
	return data.ID.String(), nil
}

// writerID is the numeric account ID of the token's principal (GraphQL viewer).
func (api issueAPI) writerID(ctx context.Context) (string, error) {
	var envelope struct {
		Data struct {
			Viewer struct {
				DatabaseID json.Number `json:"databaseId"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []graphQLErrorItem `json:"errors"`
	}
	if _, err := restjson(ctx, api.client, http.MethodPost, "/graphql", map[string]string{"query": "query { viewer { databaseId } }"}, &envelope); err != nil {
		return "", err
	}
	if len(envelope.Errors) > 0 {
		return "", &graphQLError{Errors: envelope.Errors}
	}
	id, err := strconv.ParseInt(envelope.Data.Viewer.DatabaseID.String(), 10, 64)
	if err != nil || id <= 0 || id > protocol.MaxSafeInteger {
		return "", errors.New("projector identity is unverified")
	}
	return strconv.FormatInt(id, 10), nil
}

// issueResourceOf is the queue resource of a REST Issue.
func issueResourceOf(issue issueRecord, host, repository, repositoryID string) protocol.Resource {
	return protocol.Resource{Kind: "issue", Host: host, Repository: repository, RepositoryID: repositoryID, ResourceID: issue.ID.String(), Number: strconv.Itoa(issue.Number)}
}

func (api issueAPI) create(ctx context.Context, title, body string, labels []string) (issueRecord, error) {
	var issue issueRecord
	_, err := restjson(ctx, api.client, http.MethodPost, api.path("/issues"), map[string]any{"title": title, "labels": labels, "body": body}, &issue)
	return issue, err
}

// update patches an Issue; fields are only those JavaScript sends.
func (api issueAPI) update(ctx context.Context, number int, fields map[string]any, headers ...string) (issueRecord, error) {
	var issue issueRecord
	_, err := restjson(ctx, api.client, http.MethodPatch, api.path("/issues/%d", number), fields, &issue, headers...)
	return issue, err
}

func (api issueAPI) get(ctx context.Context, number int) (issueRecord, error) {
	var issue issueRecord
	_, err := restjson(ctx, api.client, http.MethodGet, api.path("/issues/%d", number), nil, &issue)
	return issue, err
}

// close closes an Issue, with state_reason when reason is set.
func (api issueAPI) close(ctx context.Context, number int, reason string) error {
	fields := map[string]any{"state": "closed"}
	if reason != "" {
		fields["state_reason"] = reason
	}
	_, err := api.update(ctx, number, fields)
	return err
}

func (api issueAPI) addLabels(ctx context.Context, number int, labels []string) error {
	_, err := restjson(ctx, api.client, http.MethodPost, api.path("/issues/%d/labels", number), map[string]any{"labels": labels}, nil)
	return err
}

// blockedBy lists the IDs of the Issues an Issue is blocked by.
func (api issueAPI) blockedBy(ctx context.Context, number int) ([]string, error) {
	var data []struct {
		ID json.Number `json:"id"`
	}
	query := url.Values{"per_page": {strconv.Itoa(issuePageSize)}}
	if _, err := restjson(ctx, api.client, http.MethodGet, api.path("/issues/%d/dependencies/blocked_by?%s", number, query.Encode()), nil, &data); err != nil {
		return nil, err
	}
	ids := make([]string, len(data))
	for index, item := range data {
		ids[index] = item.ID.String()
	}
	return ids, nil
}

// addBlockedBy marks an Issue as blocked by the Issue with database ID blockerID.
func (api issueAPI) addBlockedBy(ctx context.Context, number int, blockerID string) error {
	_, err := restjson(ctx, api.client, http.MethodPost, api.path("/issues/%d/dependencies/blocked_by", number), map[string]any{"issue_id": json.Number(blockerID)}, nil)
	return err
}

// comment posts a comment body and returns its ID.
func (api issueAPI) comment(ctx context.Context, number int, body string) (issueComment, error) {
	var data struct {
		ID json.Number `json:"id"`
	}
	if _, err := restjson(ctx, api.client, http.MethodPost, api.path("/issues/%d/comments", number), map[string]any{"body": body}, &data); err != nil {
		return issueComment{}, err
	}
	return issueComment{ID: data.ID.String(), Body: body}, nil
}

// recentComments are the last issueRecentComments comments of an Issue with total comments.
func (api issueAPI) recentComments(ctx context.Context, number, total int) ([]issueComment, error) {
	if total == 0 {
		return nil, nil
	}
	last := (total + issueRecentComments - 1) / issueRecentComments
	pages := []int{last}
	if total%issueRecentComments != 0 && last > 1 {
		pages = []int{last - 1, last}
	}
	comments := []issueComment{}
	for _, page := range pages {
		var data []struct {
			ID   json.Number     `json:"id"`
			Body json.RawMessage `json:"body"`
			User *struct {
				ID json.Number `json:"id"`
			} `json:"user"`
		}
		query := url.Values{"per_page": {strconv.Itoa(issueRecentComments)}, "page": {strconv.Itoa(page)}}
		if _, err := restjson(ctx, api.client, http.MethodGet, api.path("/issues/%d/comments?%s", number, query.Encode()), nil, &data); err != nil {
			return nil, err
		}
		for _, item := range data {
			comment := issueComment{ID: item.ID.String()}
			if err := json.Unmarshal(item.Body, &comment.Body); err != nil {
				issuesLog.Printf("comment %s body is not a string: %v", comment.ID, err)
			}
			if item.User != nil {
				comment.Author = item.User.ID.String()
			}
			comments = append(comments, comment)
		}
	}
	return comments[max(0, len(comments)-issueRecentComments):], nil
}

// listLabelledOpen lists open non-PR Issues carrying label (bounded pages).
func (api issueAPI) listLabelledOpen(ctx context.Context, label string) ([]issueRecord, error) {
	issues := []issueRecord{}
	for page := 1; page <= issueLabelledPages; page++ {
		var data []issueRecord
		query := url.Values{"labels": {label}, "state": {"open"}, "per_page": {strconv.Itoa(issuePageSize)}, "page": {strconv.Itoa(page)}}
		if _, err := restjson(ctx, api.client, http.MethodGet, api.path("/issues?%s", query.Encode()), nil, &data); err != nil {
			return nil, err
		}
		for _, issue := range data {
			if !issue.isPullRequest() {
				issues = append(issues, issue)
			}
		}
		if len(data) < issuePageSize {
			break
		}
	}
	return issues, nil
}

// statusNames maps each planning-status category to its first non-Draft status name.
func (api issueAPI) statusNames(ctx context.Context) (map[string]string, error) {
	response, err := restjson(ctx, api.client, http.MethodGet, api.path("/planning-statuses"), nil, nil, "X-GitHub-Api-Version", apiVersion)
	if err != nil {
		if httpStatus(err) == http.StatusNotFound {
			return nil, errors.New("ERR_API: Native issue planning statuses are unavailable for this repository (public preview)")
		}
		return nil, err
	}
	var statuses []json.RawMessage
	if json.Unmarshal(response.Body, &statuses) != nil || statuses == nil {
		return nil, errors.New("ERR_API: Invalid planning-statuses response; native issue statuses are unavailable")
	}
	names := map[string]string{}
	for _, raw := range statuses {
		var status struct {
			Name     any `json:"name"`
			Category any `json:"category"`
		}
		if json.Unmarshal(raw, &status) != nil {
			continue
		}
		name, nameOK := status.Name.(string)
		category, categoryOK := status.Category.(string)
		if !nameOK || !categoryOK || strings.EqualFold(strings.TrimSpace(name), "Draft") {
			continue
		}
		if _, seen := names[category]; !seen {
			names[category] = name
		}
	}
	return names, nil
}

// setStatus sets an Issue's native planning status by name.
func (api issueAPI) setStatus(ctx context.Context, number int, name string) error {
	_, err := api.update(ctx, number, map[string]any{"status": name}, "X-GitHub-Api-Version", apiVersion)
	return err
}

// react adds a reaction to an Issue comment.
func (api issueAPI) react(ctx context.Context, commentID, content string) error {
	_, err := restjson(ctx, api.client, http.MethodPost, api.path("/issues/comments/%s/reactions", commentID), map[string]any{"content": content}, nil)
	return err
}

// permission is a collaborator's repository role.
func (api issueAPI) permission(ctx context.Context, username string) (repositoryRole, error) {
	var data struct {
		Permission string `json:"permission"`
		RoleName   string `json:"role_name"`
	}
	if _, err := restjson(ctx, api.client, http.MethodGet, api.path("/collaborators/%s/permission", url.PathEscape(username)), nil, &data); err != nil {
		return repositoryRole{}, err
	}
	return resolveRepositoryRole(data.Permission, data.RoleName), nil
}

// issueErrorMessage is a failure as JavaScript reports it: an API error is the
// Octokit message of its response body.
func issueErrorMessage(err error) string {
	var httpErr *httpError
	if !errors.As(err, &httpErr) {
		return err.Error()
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(httpErr.Body, &data) != nil {
		if len(httpErr.Body) > 0 {
			return string(httpErr.Body)
		}
		return "Unknown error"
	}
	message, ok := data["message"]
	if !ok {
		return "Unknown error: " + strings.TrimSpace(string(httpErr.Body))
	}
	var text string
	if json.Unmarshal(message, &text) != nil {
		text = string(message)
	}
	var errorsList []json.RawMessage
	if raw, ok := data["errors"]; ok && json.Unmarshal(raw, &errorsList) == nil {
		parts := make([]string, len(errorsList))
		for index, item := range errorsList {
			parts[index] = string(item)
		}
		text += ": " + strings.Join(parts, ", ")
	}
	if raw, ok := data["documentation_url"]; ok {
		var documentation string
		if json.Unmarshal(raw, &documentation) != nil {
			documentation = string(raw)
		}
		text += " - " + documentation
	}
	return text
}
