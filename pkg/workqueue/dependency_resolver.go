//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// External dependency reads (work_queue_dependency_resolver.cjs and the
// resolver part of work_queue_control_adapter.cjs): read-only Issue and pull
// request observations for external edges, subjects and trackers.

var (
	dependencyCommitSHA        = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)
	dependencyHostPattern      = regexp.MustCompile(`^[a-z0-9.-]+$`)
	dependencyRepoPattern      = regexp.MustCompile(`^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`)
	dependencyExternalCode     = regexp.MustCompile(`^external_[a-z_]+$`)
	dependencyAccountPattern   = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	dependencyCredentialRepo   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9._-]+$`)
	dependencyCredentialEnvVar = regexp.MustCompile(`^GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_(?:0|[1-9][0-9]*)$`)
	// dependencyApproverRoles are the repository roles whose "Close as completed"
	// approves one continuation successor.
	dependencyApproverRoles = []string{"write", "maintain", "admin"}
)

// dependencyLogin mirrors /^[A-Za-z0-9](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){0,38}$/.
func dependencyLogin(value any) (string, bool) {
	login, ok := value.(string)
	if !ok || len(login) < 1 || len(login) > 39 || strings.Contains(login, "--") || strings.HasSuffix(login, "-") || login[0] == '-' {
		return "", false
	}
	for _, char := range []byte(login) {
		if !(char == '-' || char >= '0' && char <= '9' || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z') {
			return "", false
		}
	}
	return login, true
}

// dependencyScope is one readable repository of a GitHub host.
type dependencyScope struct {
	Host       string `json:"host"`
	Repository string `json:"repository"`
}

// dependencyClient is a read-only repository client; collaborators exposes the
// collaborator permission read that verifies continuation approvals.
type dependencyClient struct {
	client        GitHub
	collaborators bool
}

// dependencyResolver reads external references within its repository scopes.
type dependencyResolver struct {
	scopes    []dependencyScope
	getClient func(scope dependencyScope) (*dependencyClient, error)
}

// dependencyResult is the resolution of one reference: its binding and fresh
// Observation, or the external_* code it failed with.
type dependencyResult struct {
	resource    object
	binding     object
	observation object
	err         string
}

// dependencyResolution is every result in reference order, and the reads spent.
type dependencyResolution struct {
	keys    []string
	results map[string]dependencyResult
	reads   int
}

// dependencyReadToken mirrors validToken of the control adapter.
func dependencyReadToken(token string) bool {
	return token != "" && utf16Length(token) <= 16384 && !strings.ContainsFunc(token, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// utf16Length is the JavaScript length of s.
func utf16Length(s string) int {
	length := 0
	for _, r := range s {
		length++
		if r > 0xffff {
			length++
		}
	}
	return length
}

// dependencyCredential binds one repository to the env variable of its read token.
type dependencyCredential struct {
	repository string
	variable   string
}

// dependencyCredentialBindings parses GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS:
// a JSON object of at most 64 "owner/repo" → GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_<n>.
func dependencyCredentialBindings(raw string) (map[string]dependencyCredential, error) {
	bindings := map[string]dependencyCredential{}
	if raw == "" {
		return bindings, nil
	}
	value, err := decodeStrict([]byte(raw))
	if err != nil {
		return nil, err
	}
	record, ok := value.(object)
	if !ok || len(record) > 64 {
		return nil, plainError("E001: work_queue_dependency_credentials_invalid")
	}
	for _, repository := range orderedObjectKeys([]byte(raw)) {
		variable, ok := record[repository].(string)
		if !dependencyCredentialRepo.MatchString(repository) || !ok || !dependencyCredentialEnvVar.MatchString(variable) {
			return nil, plainError("work_queue_dependency_credentials_invalid")
		}
		key := strings.ToLower(repository)
		if _, exists := bindings[key]; exists {
			return nil, plainError("work_queue_dependency_credentials_conflict")
		}
		bindings[key] = dependencyCredential{repository: repository, variable: variable}
	}
	return bindings, nil
}

// orderedObjectKeys lists the members of a strictly valid top-level JSON object
// in JavaScript Object.keys order: integer-like keys ascending, then the rest
// in document order.
func orderedObjectKeys(data []byte) []string {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil
	}
	integers, others := []string{}, []string{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil
		}
		key, _ := token.(string)
		var skipped json.RawMessage
		if err := decoder.Decode(&skipped); err != nil {
			return nil
		}
		if arrayIndexKey(key) {
			integers = append(integers, key)
		} else {
			others = append(others, key)
		}
	}
	slices.SortFunc(integers, func(a, b string) int {
		x, _ := strconv.ParseUint(a, 10, 32)
		y, _ := strconv.ParseUint(b, 10, 32)
		return int(x) - int(y)
	})
	return append(integers, others...)
}

// arrayIndexKey reports a JavaScript array-index property name.
func arrayIndexKey(key string) bool {
	if key == "0" {
		return true
	}
	if key == "" || key[0] < '1' || key[0] > '9' {
		return false
	}
	value, err := strconv.ParseUint(key, 10, 32)
	return err == nil && value < 4294967295
}

// newCompilerDependencyResolver is createCompilerDependencyResolver: the queue's
// own repository through the job client, plus every repository bound to a
// GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_<n>.
func newCompilerDependencyResolver(runtime *Runtime, jobClient GitHub) (*dependencyResolver, error) {
	serverRaw := runtime.Getenv("GITHUB_SERVER_URL")
	if serverRaw == "" {
		serverRaw = "https://github.com"
	}
	server, err := dependencyURL(serverRaw)
	if err != nil {
		return nil, err
	}
	serverHost := strings.ToLower(server.Hostname())
	apiRaw := runtime.Getenv("GITHUB_API_URL")
	if apiRaw == "" {
		apiRaw = "https://" + serverHost + "/api/v3"
		if serverHost == "github.com" {
			apiRaw = "https://api.github.com"
		}
	}
	api, err := dependencyURL(apiRaw)
	if err != nil {
		return nil, err
	}
	apiHost := strings.ToLower(api.Hostname())
	if server.Scheme != "https" || api.Scheme != "https" || server.User != nil || api.User != nil || (apiHost != serverHost && apiHost != "api."+serverHost) {
		return nil, plainError("work_queue_dependency_host_invalid")
	}
	bindings, err := dependencyCredentialBindings(runtime.Getenv("GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS"))
	if err != nil {
		return nil, err
	}
	own, err := runtime.FullRepository()
	if err != nil {
		return nil, err
	}
	repositories := map[string]string{strings.ToLower(own): own}
	for key, binding := range bindings {
		repositories[key] = binding.repository
	}
	scopes := make([]dependencyScope, 0, len(repositories))
	for _, repository := range repositories {
		scopes = append(scopes, dependencyScope{Host: serverHost, Repository: repository})
	}
	slices.SortFunc(scopes, func(a, b dependencyScope) int { return strings.Compare(a.Repository, b.Repository) })
	clients := map[string]*dependencyClient{}
	resolver := &dependencyResolver{scopes: scopes}
	resolver.getClient = func(scope dependencyScope) (*dependencyClient, error) {
		key := strings.ToLower(scope.Repository)
		approved := slices.ContainsFunc(scopes, func(candidate dependencyScope) bool {
			return candidate.Host == scope.Host && strings.ToLower(candidate.Repository) == key
		})
		if !approved {
			return nil, plainError("external_not_allowlisted")
		}
		if client, ok := clients[key]; ok {
			return client, nil
		}
		token := ""
		if binding, ok := bindings[key]; ok {
			token = runtime.Getenv(binding.variable)
		}
		var client GitHub
		switch {
		case token != "":
			if !dependencyReadToken(token) {
				return nil, plainError("work_queue_dependency_credentials_invalid")
			}
			if client, err = runtime.NewGitHub(token); err != nil {
				return nil, err
			}
		case key == strings.ToLower(own):
			client = jobClient
		default:
			return nil, nil
		}
		clients[key] = &dependencyClient{client: client, collaborators: token == ""}
		return clients[key], nil
	}
	return resolver, nil
}

// dependencyURL parses an absolute URL as `new URL` requires.
func dependencyURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, typeError("Invalid URL")
	}
	return parsed, nil
}

// dependencyKey is the stable key of an external reference, with or without its
// numeric identities.
func dependencyKey(resource object) (string, error) {
	if has(resource, "repository_id") && has(resource, "resource_id") {
		repositoryID, err := NativeID(resource["repository_id"], "external repository ID")
		if err != nil {
			return "", err
		}
		resourceID, err := NativeID(resource["resource_id"], "external resource ID")
		if err != nil {
			return "", err
		}
		return dependencyCanonical(object{"host": resource["host"], "repository_id": repositoryID, "resource_id": resourceID, "kind": resource["kind"], "condition": resource["condition"]}, resource, "host", "kind", "condition")
	}
	repository, ok := resource["repository"].(string)
	if !ok {
		return "", jsMethodError(resource["repository"], has(resource, "repository"), "resource.repository", "toLowerCase")
	}
	number, err := NativeID(resource["number"], "external resource number")
	if err != nil {
		return "", err
	}
	return dependencyCanonical(object{"kind": resource["kind"], "host": resource["host"], "condition": resource["condition"], "repository": strings.ToLower(repository), "number": number}, resource, "kind", "host", "condition")
}

// dependencyCanonical is canonical(record); a member copied from an absent
// resource field is JavaScript undefined, which canonical rejects.
func dependencyCanonical(record, resource object, copied ...string) (string, error) {
	for _, field := range copied {
		if !has(resource, field) {
			return "", queueError("codec_invalid", "expected JSON data")
		}
	}
	data, err := canonicalGeneric(record)
	return string(data), err
}

// jsMethodError is the TypeError of calling method on a non-string JSON value.
func jsMethodError(value any, present bool, expression, method string) error {
	switch {
	case !present:
		return typeError("Cannot read properties of undefined (reading '" + method + "')")
	case value == nil:
		return typeError("Cannot read properties of null (reading '" + method + "')")
	}
	return typeError(expression + "." + method + " is not a function")
}

// jsStringValue is JavaScript String(value) of a JSON value; absent is "undefined".
func jsStringValue(value any, present bool) string {
	if !present {
		return "undefined"
	}
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case json.Number:
		return value.String()
	case []any:
		parts := make([]string, len(value))
		for index, item := range value {
			if item != nil {
				parts[index] = jsStringValue(item, true)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}

// allowedScope is the readable repository scope of a reference.
func (resolver *dependencyResolver) allowedScope(resource object) (dependencyScope, error) {
	kind, _ := resource["kind"].(string)
	host, hostOK := resource["host"].(string)
	repository, hasRepository := resource["repository"]
	if (kind != "issue" && kind != "pull_request") || !hostOK || !dependencyHostPattern.MatchString(host) || !dependencyRepoPattern.MatchString(jsStringValue(repository, hasRepository)) {
		return dependencyScope{}, typeError("external_resource_invalid")
	}
	if _, err := NativeID(resource["number"], "external resource number"); err != nil {
		return dependencyScope{}, err
	}
	conditions := []string{"merged"}
	if kind == "issue" {
		conditions = []string{"completed", "closed", "approved"}
	}
	if condition, ok := resource["condition"].(string); !ok || !slices.Contains(conditions, condition) {
		return dependencyScope{}, typeError("external_condition_invalid")
	}
	name, ok := repository.(string)
	if !ok {
		return dependencyScope{}, jsMethodError(repository, hasRepository, "resource.repository", "toLowerCase")
	}
	for _, scope := range resolver.scopes {
		if scope.Host == host && strings.ToLower(scope.Repository) == strings.ToLower(name) {
			return scope, nil
		}
	}
	return dependencyScope{}, plainError("external_not_allowlisted")
}

// dependencyFields are the Observation fields of one resource read; ready is
// the only satisfying state.
type dependencyFields struct {
	State       string `json:"state"`
	StateReason string `json:"state_reason,omitempty"`
	Merged      *bool  `json:"merged,omitempty"`
	MergeCommit string `json:"merge_commit,omitempty"`
	ApprovedBy  string `json:"approved_by,omitempty"`
}

// dependencyPredicate is the Observation of an Issue or pull request read.
func dependencyPredicate(resource, data object) (dependencyFields, error) {
	if resource["kind"] == "issue" {
		if has(data, "pull_request") {
			return dependencyFields{}, plainError("external_resource_type_mismatch")
		}
		if data["state"] == "open" {
			return dependencyFields{State: "waiting", StateReason: "reopened"}, nil
		}
		if data["state"] != "closed" {
			return dependencyFields{State: "unknown"}, nil
		}
		reason, _ := data["state_reason"].(string)
		if reason != "completed" && reason != "not_planned" {
			reason = ""
		}
		if resource["condition"] == "closed" || reason == "completed" {
			return dependencyFields{State: "ready", StateReason: reason}, nil
		}
		if reason == "not_planned" {
			return dependencyFields{State: "failed", StateReason: reason}, nil
		}
		return dependencyFields{State: "unknown"}, nil
	}
	merged, ok := data["merged"].(bool)
	if !ok {
		return dependencyFields{State: "unknown"}, nil
	}
	if merged {
		if sha, ok := data["merge_commit_sha"].(string); ok && dependencyCommitSHA.MatchString(sha) {
			return dependencyFields{State: "ready", Merged: &merged, MergeCommit: sha}, nil
		}
		return dependencyFields{State: "unknown", Merged: &merged}, nil
	}
	switch data["state"] {
	case "closed":
		return dependencyFields{State: "failed", Merged: &merged}, nil
	case "open":
		return dependencyFields{State: "waiting", Merged: &merged}, nil
	}
	return dependencyFields{State: "unknown", Merged: &merged}, nil
}

// dependencyAccountID is a positive decimal account ID, or "".
func dependencyAccountID(value any) string {
	switch value := value.(type) {
	case json.Number:
		if number, err := strconv.ParseFloat(value.String(), 64); err == nil && number > 0 && number <= float64(maxSafeInteger) && number == float64(int64(number)) {
			return strconv.FormatInt(int64(number), 10)
		}
	case string:
		if dependencyAccountPattern.MatchString(value) {
			return value
		}
	}
	return ""
}

// dependencyApproval is the Observation of a continuation approval gate: only a
// GitHub User with write, maintain or admin permission closing the Issue as
// completed approves it; a bot or non-writer close fails, and missing closer
// evidence or an indeterminate permission read stays unknown.
func dependencyApproval(data object, permissionOf func(login string) (object, error)) (dependencyFields, error) {
	if has(data, "pull_request") {
		return dependencyFields{}, plainError("external_resource_type_mismatch")
	}
	if data["state"] == "open" {
		return dependencyFields{State: "waiting", StateReason: "reopened"}, nil
	}
	if data["state"] != "closed" {
		return dependencyFields{State: "unknown"}, nil
	}
	if data["state_reason"] == "not_planned" {
		return dependencyFields{State: "failed", StateReason: "not_planned"}, nil
	}
	if data["state_reason"] != "completed" {
		return dependencyFields{State: "unknown"}, nil
	}
	closer, ok := data["closed_by"].(object)
	closerType, typed := closer["type"].(string)
	if !ok || !typed {
		return dependencyFields{State: "unknown"}, nil
	}
	if closerType != "User" {
		return dependencyFields{State: "failed", StateReason: "completed"}, nil
	}
	id := dependencyAccountID(closer["id"])
	login, valid := dependencyLogin(closer["login"])
	if id == "" || !valid {
		return dependencyFields{State: "unknown"}, nil
	}
	permission, err := permissionOf(login)
	if err != nil {
		if err.Error() == "external_read_budget_exhausted" {
			return dependencyFields{}, err
		}
		return dependencyFields{State: "unknown"}, nil
	}
	user, _ := permission["user"].(object)
	userLogin, loginOK := user["login"].(string)
	level, levelOK := permission["permission"].(string)
	if user == nil || dependencyAccountID(user["id"]) != id || !loginOK || strings.ToLower(userLogin) != strings.ToLower(login) || !levelOK {
		return dependencyFields{State: "unknown"}, nil
	}
	roleName, _ := permission["role_name"].(string)
	if ResolveRepositoryRole(level, roleName).MatchesRepositoryRole(dependencyApproverRoles) {
		return dependencyFields{State: "ready", StateReason: "completed", ApprovedBy: id}, nil
	}
	return dependencyFields{State: "failed", StateReason: "completed"}, nil
}

// dependencyStatusError is a non-200 read response.
type dependencyStatusError struct{ status int }

func (e *dependencyStatusError) Error() string { return "external read failed" }

// dependencyFailureCode maps an unreadable reference to its external_* code.
func dependencyFailureCode(err error) string {
	var script *ScriptError
	if errors.As(err, &script) && dependencyExternalCode.MatchString(script.Message) {
		return script.Message
	}
	status := HTTPStatus(err)
	var statusErr *dependencyStatusError
	if errors.As(err, &statusErr) {
		status = statusErr.status
	}
	switch status {
	case 401, 403:
		return "external_access_denied"
	case 404:
		return "external_not_found"
	case 429:
		return "external_rate_limited"
	}
	return "external_unavailable"
}

// resolve reads external references within maxResources distinct references
// and maxReads API reads. Each result carries the resolved binding and its
// Observation, or the code it failed with; API failures never fail the call.
func (resolver *dependencyResolver) resolve(ctx context.Context, resources []object, maxResources, maxReads int) (dependencyResolution, error) {
	if maxResources < 1 || maxResources > 256 || maxReads < 1 || maxReads > 512 {
		return dependencyResolution{}, typeError("external_resolver_budget_invalid")
	}
	resolution := dependencyResolution{results: map[string]dependencyResult{}}
	normalized := map[string]object{}
	for _, resource := range resources {
		key, err := dependencyKey(resource)
		if err != nil {
			return dependencyResolution{}, err
		}
		if _, seen := normalized[key]; !seen {
			resolution.keys = append(resolution.keys, key)
		}
		normalized[key] = resource
	}
	if len(resolution.keys) > maxResources {
		return dependencyResolution{}, typeError("external_resolver_budget_exceeded")
	}
	repositories := map[string]object{}
	spend := func() error {
		if resolution.reads >= maxReads {
			return plainError("external_read_budget_exhausted")
		}
		resolution.reads++
		return nil
	}
	for _, key := range resolution.keys {
		resource := normalized[key]
		binding, observation, err := resolver.resolveOne(ctx, resource, repositories, spend)
		if err != nil {
			resolution.results[key] = dependencyResult{resource: resource, err: dependencyFailureCode(err)}
			continue
		}
		resolution.results[key] = dependencyResult{resource: resource, binding: binding, observation: observation}
	}
	return resolution, nil
}

// dependencyGet is one bounded read-only GET of a dependency client.
func dependencyGet(ctx context.Context, client GitHub, path string) (object, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	data := object{}
	response, err := RESTJSON(ctx, client, http.MethodGet, path, nil, &data, "X-GitHub-Api-Version", APIVersion)
	if err != nil {
		return nil, err
	}
	if response.Status != http.StatusOK {
		return nil, &dependencyStatusError{status: response.Status}
	}
	return data, nil
}

// resolveOne reads and verifies one reference; spend charges one API read.
func (resolver *dependencyResolver) resolveOne(ctx context.Context, resource object, repositories map[string]object, spend func() error) (object, object, error) {
	scope, err := resolver.allowedScope(resource)
	if err != nil {
		return nil, nil, err
	}
	client, err := resolver.getClient(scope)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		return nil, nil, plainError("external_read_credentials_missing")
	}
	owner, repo, _ := strings.Cut(scope.Repository, "/")
	base := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	read := func(path string) (object, error) {
		if err := spend(); err != nil {
			return nil, err
		}
		return dependencyGet(ctx, client.client, path)
	}
	repoKey := strings.ToLower(scope.Repository)
	repository, cached := repositories[repoKey]
	if !cached {
		if repository, err = read(base); err != nil {
			return nil, nil, err
		}
		repositories[repoKey] = repository
	}
	fullName, ok := repository["full_name"].(string)
	if !ok || strings.ToLower(fullName) != repoKey {
		return nil, nil, plainError("external_redirect_not_allowlisted")
	}
	repositoryID, err := NativeID(repository["id"], "external repository ID")
	if err != nil {
		return nil, nil, err
	}
	if has(resource, "repository_id") {
		claimed, err := NativeID(resource["repository_id"], "native ID")
		if err != nil {
			return nil, nil, err
		}
		if claimed != repositoryID {
			return nil, nil, plainError("external_identity_mismatch")
		}
	}
	number, err := NativeID(resource["number"], "external resource number")
	if err != nil {
		return nil, nil, err
	}
	kind := resource["kind"].(string)
	collection := "/pulls/"
	if kind == "issue" {
		collection = "/issues/"
	}
	data, err := read(base + collection + number)
	if err != nil {
		return nil, nil, err
	}
	resourceID, err := NativeID(data["id"], "external resource ID")
	if err != nil {
		return nil, nil, err
	}
	dataNumber, err := NativeID(data["number"], "external resource number")
	if err != nil {
		return nil, nil, err
	}
	if dataNumber != number {
		return nil, nil, plainError("external_identity_mismatch")
	}
	if has(resource, "resource_id") {
		claimed, err := NativeID(resource["resource_id"], "native ID")
		if err != nil {
			return nil, nil, err
		}
		if claimed != resourceID {
			return nil, nil, plainError("external_identity_mismatch")
		}
	}
	if kind == "pull_request" {
		baseRef, _ := data["base"].(object)
		baseRepo, _ := baseRef["repo"].(object)
		id, present := baseRepo["id"]
		if jsStringValue(id, present) != repositoryID {
			return nil, nil, plainError("external_resource_type_mismatch")
		}
	}
	condition := resource["condition"].(string)
	binding := object{"kind": kind, "host": resource["host"], "repository": fullName, "repository_id": repositoryID, "resource_id": resourceID, "number": number}
	var fields dependencyFields
	if condition == "approved" {
		fields, err = dependencyApproval(data, func(login string) (object, error) {
			if err := spend(); err != nil {
				return nil, err
			}
			if !client.collaborators {
				return nil, typeError("client.rest.repos.getCollaboratorPermissionLevel is not a function")
			}
			return dependencyGet(ctx, client.client, base+"/collaborators/"+url.PathEscape(login)+"/permission")
		})
	} else {
		fields, err = dependencyPredicate(resource, data)
	}
	if err != nil {
		return nil, nil, err
	}
	operation := object{"kind": "Observation", "resource": binding, "condition": condition}
	encoded, err := genericValue(fields)
	if err != nil {
		return nil, nil, err
	}
	for field, value := range encoded.(object) {
		operation[field] = value
	}
	digest, err := canonicalGeneric(operation)
	if err != nil {
		return nil, nil, err
	}
	observation := object{"observation_id": "observation:" + hashBytes(digest)}
	for field, value := range operation {
		observation[field] = value
	}
	return binding, observation, nil
}

// resolveExternalEdges returns fresh Observations of fully identified external
// edges; unreadable edges produce none (the edge stays unsatisfied).
func (resolver *dependencyResolver) resolveExternalEdges(ctx context.Context, edges []Dependency, maxResources, maxReads int) ([]ObservationOperation, error) {
	resources := make([]object, len(edges))
	for index, edge := range edges {
		resource := edge.Resource
		resources[index] = object{"kind": resource.Kind, "host": resource.Host, "repository": resource.Repository, "repository_id": resource.RepositoryID, "resource_id": resource.ResourceID, "number": resource.Number, "condition": edge.Condition}
	}
	resolution, err := resolver.resolve(ctx, resources, maxResources, maxReads)
	if err != nil {
		return nil, err
	}
	observations := []ObservationOperation{}
	for _, key := range resolution.keys {
		result := resolution.results[key]
		if result.observation == nil {
			continue
		}
		var observation ObservationOperation
		if err := decodeInto(result.observation, &observation); err != nil {
			return nil, err
		}
		observations = append(observations, observation)
	}
	return observations, nil
}
