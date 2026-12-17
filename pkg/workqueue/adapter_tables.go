package workqueue

import (
	"regexp"
	"slices"
)

// Claim adapter tables and patterns, shared with workflow compilation.
var (
	// AdapterEffects are the effect types a Claim adapter may declare.
	AdapterEffects = []string{"create_issue", "update_issue", "close_issue", "add_comment", "add_labels", "remove_labels", "replace_label", "github_rest", "git_tree", "github_graphql"}
	// AdapterWritePermissions are the native write permissions of REST and GraphQL adapters.
	AdapterWritePermissions = []string{"checks", "contents", "issues", "pull-requests", "deployments", "discussions"}
	// AdapterFieldPattern is a mapped message or effect field name.
	AdapterFieldPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*$`)
	// RESTAdapterMethods are the mutation methods of a github_rest adapter.
	RESTAdapterMethods = []string{"POST", "PUT", "PATCH"}
	// RESTReservedFields are the names a github_rest adapter cannot declare.
	RESTReservedFields = []string{"owner", "repo", "method", "url", "baseUrl", "headers", "request", "token", "auth", "data", "mediaType", "__proto__", "constructor", "prototype", "claim_handle", "claim_id", "work_id", "dispatch_id", "receipt_id"}
	// RESTRoutePattern is a fixed repository-relative REST route.
	RESTRoutePattern = regexp.MustCompile(`^/repos/\{owner\}/\{repo\}/[A-Za-z0-9_{}./-]+$`)
	// RouteTemplateField is one {selector} of a REST route.
	RouteTemplateField = regexp.MustCompile(`\{([A-Za-z_][A-Za-z_0-9]*)\}`)
	// GraphQLReservedFields are the names a github_graphql adapter cannot declare.
	GraphQLReservedFields = []string{"owner", "repo", "repositoryId", "repositoryNameWithOwner", "query", "variables", "method", "url", "baseUrl", "headers", "request", "token", "auth", "data", "mediaType", "constructor", "prototype", "claim_handle", "claim_id", "work_id", "dispatch_id", "receipt_id"}
	// GraphQLRepositoryInputs are the repository bindings of a github_graphql adapter.
	GraphQLRepositoryInputs = []string{"none", "repositoryId", "repositoryNameWithOwner"}
	// GraphQLNamePattern is a GraphQL operation, type or field name.
	GraphQLNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z_0-9]*$`)
	// GraphQLPathPattern is a dotted path of at most eight GraphQL field names.
	GraphQLPathPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z_0-9]*(?:\.[A-Za-z][A-Za-z_0-9]*){0,7}$`)
	// GitRevisionPattern is an immutable SHA-1 or SHA-256 git revision.
	GitRevisionPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
	// GitBranchPattern is a git_tree branch namespace.
	GitBranchPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*$`)

	resourceNumberFields  = []string{"item_number", "issue_number", "pull_request_number"}
	builtinAdapterEffects = map[string][]string{"create_issue": {"title", "body", "labels", "assignees", "milestone"}, "update_issue": {"title", "body", "labels", "assignees", "milestone", "state", "status", "state_reason"}, "close_issue": {"state_reason"}, "add_comment": {"body"}, "add_labels": {"labels"}, "remove_labels": {"labels"}, "replace_label": {"label_to_add", "label_to_remove"}}
)

// BuiltinAdapterFields are the effect fields a built-in adapter type may set; nil
// for the native adapters.
func BuiltinAdapterFields(kind string) []string {
	fields, ok := builtinAdapterEffects[kind]
	if !ok {
		return nil
	}
	if kind == "create_issue" {
		return fields
	}
	return append(slices.Clone(fields), resourceNumberFields...)
}
