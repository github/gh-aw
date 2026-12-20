//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var (
	routeMethodPrefix       = regexp.MustCompile(`^[A-Z]+\s+`)
	absoluteHTTPPattern     = regexp.MustCompile(`(?i)^https?://`)
	schemePattern           = regexp.MustCompile(`(?i)^[a-z][a-z0-9+.-]*:`)
	routeRepositoryPattern  = regexp.MustCompile(`^/repos/([^/{}]+)/([^/{}]+)(?:/|$)`)
	templateRepository      = regexp.MustCompile(`^/repos/\{owner\}/\{repo\}(?:/|$)`)
	concreteNumberPattern   = regexp.MustCompile(`/(?:issues|pulls|discussions)/([1-9][0-9]*)(?:/|$)`)
	commentRoutePattern     = regexp.MustCompile(`/(issues|pulls)/comments/([1-9][0-9]*)(?:/|$)`)
	actionsRunPattern       = regexp.MustCompile(`/actions/runs/([1-9][0-9]*)(?:/|$)`)
	contentsPattern         = regexp.MustCompile(`/contents/`)
	concretePathPattern     = regexp.MustCompile(`/contents/(.+)$`)
	gitRefsPattern          = regexp.MustCompile(`/git/refs(?:/|$)`)
	concreteRefPattern      = regexp.MustCompile(`/git/refs/(.+)$`)
	pullCreationPattern     = regexp.MustCompile(`/pulls/?$`)
	sarifUploadPattern      = regexp.MustCompile(`/code-scanning/sarifs/?$`)
	coverageUploadPattern   = regexp.MustCompile(`/code-coverage/report/?$`)
	coverageRoutePattern    = regexp.MustCompile(`/code-coverage/report(?:$|\?)`)
	commentNamePattern      = regexp.MustCompile(`(?i)comment`)
	commentsRoutePattern    = regexp.MustCompile(`/comments(?:/|$)`)
	checkRunsRoutePattern   = regexp.MustCompile(`/repos/[^/]+/[^/]+/check-runs(?:/|$)`)
	releasesRoutePattern    = regexp.MustCompile(`/repos/[^/]+/[^/]+/releases(?:/|$)`)
	deploymentsRoutePattern = regexp.MustCompile(`/repos/[^/]+/[^/]+/deployments(?:/|$)`)
	issuesRoutePattern      = regexp.MustCompile(`/repos/[^/]+/[^/]+/issues(?:/|$)`)
	pullsRoutePattern       = regexp.MustCompile(`/repos/[^/]+/[^/]+/pulls(?:/|$)`)
	gitTreesPattern         = regexp.MustCompile(`/git/trees/?$`)
	gitObjectsPattern       = regexp.MustCompile(`/git/(?:blobs|trees|commits)/?$`)
	releaseAssetPattern     = regexp.MustCompile(`/releases/[1-9][0-9]*/assets/?$`)
	semanticUploadPattern   = regexp.MustCompile(`/(?:code-scanning/sarifs|code-coverage/report)/?$`)
	headsTagsPattern        = regexp.MustCompile(`^(?:heads|tags)/`)
)

// expectedEffectFields are body fields copied into an effect's expected state.
var expectedEffectFields = []string{"title", "body", "state", "state_reason", "milestone", "labels", "assignees"}

// gitEffectKinds are the native Git write kinds by Octokit method.
var gitEffectKinds = map[string]string{"createBlob": "git_blob", "createTree": "git_tree", "createCommit": "git_commit", "createRef": "git_ref", "updateRef": "git_ref"}

// restEffectCall is one REST call of a Claim effect client after Octokit
// resolved it (endpoint.merge / endpoint.parse).
type restEffectCall struct {
	// Names is the property path from the client root, e.g. rest.issues.update or request.
	Names []string `json:"names"`
	// Method is the resolved HTTP method.
	Method string `json:"method"`
	// Route is the requested route: an explicit url, the string route or the endpoint template.
	Route string `json:"route"`
	// URL is the resolved request URL.
	URL string `json:"url"`
	// Params are the resolved parameters: merged options without native selectors, plus body fields.
	Params object `json:"params"`
	// Body is the JSON request body (nil when none).
	Body any `json:"body"`
}

// parseURL parses an absolute URL, or one resolved against base.
func parseURL(value, base string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err == nil && base != "" && !parsed.IsAbs() {
		var root *url.URL
		if root, err = url.Parse(base); err == nil {
			parsed = root.ResolveReference(parsed)
		}
	}
	if err != nil || !parsed.IsAbs() || parsed.Host == "" && (parsed.Scheme == "http" || parsed.Scheme == "https") {
		return nil, protocol.PlainError("Claim API target is not a valid URL")
	}
	return parsed, nil
}

// urlOrigin is the URL origin: scheme, host and non-default port.
func urlOrigin(parsed *url.URL) string {
	origin := strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Hostname())
	if port := urlPort(parsed); port != "" {
		origin += ":" + port
	}
	return origin
}

// urlPathname is the escaped URL path ("/" for an empty path).
func urlPathname(parsed *url.URL) string {
	if path := parsed.EscapedPath(); path != "" {
		return path
	}
	return "/"
}

// nativePathname is the decoded path of a route or URL.
func nativePathname(route string) (string, error) {
	target := routeMethodPrefix.ReplaceAllString(route, "")
	pathname := target
	if absoluteHTTPPattern.MatchString(target) {
		parsed, err := parseURL(target, "")
		if err != nil {
			return "", err
		}
		pathname = urlPathname(parsed)
	} else if index := strings.IndexAny(target, "?#"); index >= 0 {
		pathname = target[:index]
	}
	segments := strings.Split(pathname, "/")
	for index, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		if err != nil || !utf8.ValidString(decoded) {
			return "", protocol.PlainError("Claim native target has malformed path encoding")
		}
		segments[index] = decoded
	}
	return strings.Join(segments, "/"), nil
}

// repositoryFromRoute is the repository a REST route addresses: its concrete
// /repos/{owner}/{repo} segment, else the owner and repo parameters of a templated route.
func repositoryFromRoute(env map[string]string, route string, parameters object) (string, error) {
	approved, err := parseURL(envAPIRaw(env), "")
	if err != nil {
		return "", err
	}
	if absoluteHTTPPattern.MatchString(route) {
		absolute, err := parseURL(route, "")
		if err != nil {
			return "", err
		}
		if urlOrigin(absolute) != urlOrigin(approved) {
			return "", protocol.PlainError("Claim effects cannot use an unapproved API origin")
		}
	}
	decoded, err := nativePathname(route)
	if err != nil {
		return "", err
	}
	prefix := strings.TrimSuffix(urlPathname(approved), "/")
	pathname := decoded
	if prefix != "" && strings.HasPrefix(decoded, prefix+"/") {
		pathname = decoded[len(prefix):]
	}
	if match := routeRepositoryPattern.FindStringSubmatch(pathname); match != nil {
		return match[1] + "/" + match[2], nil
	}
	owner, ownerOK := parameters["owner"].(string)
	repo, repoOK := parameters["repo"].(string)
	if (pathname != "" && !templateRepository.MatchString(pathname)) || !ownerOK || !repoOK {
		return "", protocol.PlainError("Claim effect has no independently resolved repository target")
	}
	return owner + "/" + repo, nil
}

// envAPIRaw is GITHUB_API_URL or the public API URL.
func envAPIRaw(env map[string]string) string {
	if value := env["GITHUB_API_URL"]; value != "" {
		return value
	}
	return "https://api.github.com"
}

// assertAPIOrigin refuses base URL overrides and foreign-origin routes.
func assertAPIOrigin(env map[string]string, route string, parameters object) error {
	approved, err := parseURL(envAPIRaw(env), "")
	if err != nil {
		return err
	}
	if base, ok := parameters["baseUrl"]; ok {
		text, _ := base.(string)
		parsed, err := parseURL(text, "")
		if err != nil {
			return err
		}
		if strings.TrimSuffix(parsed.String(), "/") != strings.TrimSuffix(approved.String(), "/") {
			return protocol.PlainError("Claim clients cannot override the approved API base URL")
		}
	}
	target := routeMethodPrefix.ReplaceAllString(route, "")
	if strings.HasPrefix(target, "//") {
		return protocol.PlainError("Claim clients cannot use an unapproved API origin")
	}
	if schemePattern.MatchString(target) {
		parsed, err := parseURL(target, "")
		if err != nil {
			return err
		}
		if urlOrigin(parsed) != urlOrigin(approved) {
			return protocol.PlainError("Claim clients cannot use an unapproved API origin")
		}
	}
	return nil
}

// restEffectKind classifies a REST write by its Octokit method and route.
func restEffectKind(names []string, route string, parameters object) string {
	name := names[len(names)-1]
	namespace := ""
	if len(names) > 1 {
		namespace = names[1]
	}
	if kind, ok := gitEffectKinds[name]; ok && namespace == "git" {
		return kind
	}
	switch {
	case coverageRoutePattern.MatchString(route):
		return "code_coverage"
	case namespace == "codeScanning" && name == "uploadSarif":
		return "sarif"
	case protocol.ScalarText(parameters["comment_id"]) != "" || commentNamePattern.MatchString(name) || commentsRoutePattern.MatchString(route):
		return "comment"
	case namespace == "pulls":
		return "pull_request"
	case namespace == "issues":
		return "issue"
	case checkRunsRoutePattern.MatchString(route):
		return "check_run"
	case releasesRoutePattern.MatchString(route):
		return "release"
	case deploymentsRoutePattern.MatchString(route):
		return "deployment"
	case issuesRoutePattern.MatchString(route):
		return "issue"
	case pullsRoutePattern.MatchString(route):
		return "pull_request"
	}
	return "unknown"
}

// resolveRESTResource independently resolves the native target of a REST write:
// only selectors the endpoint consumes supply authority.
func (x *claimExecution) resolveRESTResource(ctx context.Context, route string, parameters object, namespace string, compiled []object) (*int64, object, error) {
	env := x.rt.Env
	pathname, err := nativePathname(route)
	if err != nil {
		return nil, nil, err
	}
	concrete := pathname != "" && !strings.Contains(pathname, "{")
	refs := gitRefsPattern.MatchString(pathname)
	resource := object{}
	for _, field := range []string{"review_id", "release_id", "tag_name", "workflow_id", "check_run_id", "deployment_id"} {
		if value, ok := parameters[field]; ok {
			resource[field] = value
		}
	}
	if value, ok := parameters["ref"]; ok && (refs || sarifUploadPattern.MatchString(pathname) || coverageUploadPattern.MatchString(pathname) || (pathname == "" && (namespace == "git" || namespace == "codeScanning"))) {
		resource["ref"] = value
	}
	if value, ok := parameters["path"]; ok && (contentsPattern.MatchString(pathname) || (pathname == "" && namespace == "repos")) {
		resource["path"] = value
	}
	pullCreation := pullCreationPattern.MatchString(pathname) || (pathname == "" && namespace == "pulls")
	if pullCreation && slices.ContainsFunc(compiled, func(target object) bool { return protocol.Has(target, "ref") }) {
		head, _ := parameters["head"].(string)
		if head == "" || strings.Contains(head, ":") || parameters["head_repo"] != nil {
			return nil, nil, protocol.PlainError("Claim pull head requires an independently resolved native branch repository")
		}
		resource["ref"] = "refs/heads/" + head
	}
	if match := concretePathPattern.FindStringSubmatch(pathname); match != nil && !strings.Contains(match[1], "{") {
		if existing, ok := resource["path"]; ok && existing != match[1] {
			return nil, nil, protocol.PlainError("Claim native file path conflicts with its request selector")
		}
		resource["path"] = match[1]
	}
	if match := concreteRefPattern.FindStringSubmatch(pathname); match != nil && !strings.Contains(match[1], "{") {
		if existing, ok := resource["ref"]; ok {
			text, ok := existing.(string)
			if !ok {
				return nil, nil, protocol.QueueError("request_invalid", "resource.ref must be a string")
			}
			if strings.TrimPrefix(text, "refs/") != strings.TrimPrefix(match[1], "refs/") {
				return nil, nil, protocol.PlainError("Claim native ref conflicts with its request selector")
			}
		}
		resource["ref"] = match[1]
	}
	if _, ok := resource["ref"]; refs && !ok {
		return nil, nil, protocol.PlainError("Claim native ref has no resolved effect selector")
	}
	if branch, ok := parameters["branch"]; ok && protocol.Has(resource, "path") {
		text, _ := branch.(string)
		if text == "" {
			return nil, nil, protocol.PlainError("Claim native branch is not a resolved string")
		}
		ref := "refs/heads/" + text
		if existing, ok := resource["ref"]; ok && existing != ref {
			return nil, nil, protocol.PlainError("Claim native branch conflicts with its request selector")
		}
		resource["ref"] = ref
	}
	var number any
	hasNumber := false
	if match := concreteNumberPattern.FindStringSubmatch(pathname); match != nil {
		number, hasNumber = match[1], true
	} else if !concrete {
		for _, key := range []string{"issue_number", "pull_number", "discussion_number"} {
			if value := parameters[key]; value != nil {
				number, hasNumber = value, true
				break
			}
		}
	}
	commentRoute := commentRoutePattern.FindStringSubmatch(pathname)
	var commentID any
	if commentRoute != nil {
		commentID = commentRoute[2]
	} else if !concrete {
		commentID = parameters["comment_id"]
	}
	if commentID != nil {
		commentText := protocol.ScalarText(commentID)
		if commentText == "" {
			return nil, nil, protocol.QueueError("request_invalid", "comment_id must be a string or an integer")
		}
		repository, err := repositoryFromRoute(env, route, parameters)
		if err != nil {
			return nil, nil, err
		}
		owner, name := splitRepository(repository)
		pulls := namespace == "pulls"
		if commentRoute != nil {
			pulls = commentRoute[1] == "pulls"
		}
		collection, parentField := "issues", "issue_url"
		if pulls {
			collection, parentField = "pulls", "pull_request_url"
		}
		data, err := restGet(ctx, x.client, "/repos/"+owner+"/"+name+"/"+collection+"/comments/"+encodeURIComponent(commentText))
		if err != nil {
			return nil, nil, err
		}
		if data == nil || protocol.ScalarText(data["id"]) != commentText {
			return nil, nil, protocol.PlainError("Claim comment target identity mismatch")
		}
		parent, _ := data[parentField].(string)
		prefix := envAPIBase(env) + "/repos/" + repository + "/" + collection + "/"
		if !strings.HasPrefix(parent, prefix) || !protocol.DecimalPattern.MatchString(parent[len(prefix):]) {
			return nil, nil, protocol.PlainError("Claim comment target has no independently resolved parent")
		}
		number, hasNumber = parent[len(prefix):], true
		resource["comment_id"] = commentID
	}
	var resolvedNumber *int64
	if hasNumber {
		identity, err := nativeDecimalIdentity(number)
		if err != nil {
			return nil, nil, err
		}
		value, ok := protocol.SafeInteger(jsonNumber(identity))
		if !ok || value < 1 {
			return nil, nil, protocol.PlainError("Claim resource number is invalid")
		}
		resolvedNumber = &value
		repository, err := repositoryFromRoute(env, route, parameters)
		if err != nil {
			return nil, nil, err
		}
		owner, name := splitRepository(repository)
		pulls := namespace == "pulls" || strings.Contains(pathname, "/pulls/")
		collection, kind := "issues", "issue"
		if pulls {
			collection, kind = "pulls", "pull_request"
		}
		data, err := restGet(ctx, x.client, "/repos/"+owner+"/"+name+"/"+collection+"/"+identity)
		if err != nil {
			return nil, nil, err
		}
		if actual, ok := protocol.SafeInteger(data["number"]); data == nil || !ok || actual != value {
			return nil, nil, protocol.PlainError("Claim effect parent identity mismatch")
		}
		parent, err := resolveParentResourceTarget(ctx, env, x.client, object{"repository": repository, "kind": kind, "number": value}, data)
		if err != nil {
			return nil, nil, err
		}
		maps.Copy(resource, parent)
	}
	if match := actionsRunPattern.FindStringSubmatch(pathname); match != nil {
		resource["target_run_id"] = match[1]
	} else if value, ok := parameters["run_id"]; ok && !concrete {
		resource["target_run_id"] = value
	}
	if ref, ok := resource["ref"].(string); ok && headsTagsPattern.MatchString(ref) {
		resource["ref"] = "refs/" + ref
	}
	repository, err := repositoryFromRoute(env, route, parameters)
	if err != nil {
		return nil, nil, err
	}
	target := object{}
	maps.Copy(target, resource)
	target["repository"] = repository
	if resolvedNumber != nil {
		target["number"] = *resolvedNumber
	}
	if _, ok := resource["repository_id"]; !ok {
		resolved, err := resolveRepositoryTarget(ctx, env, x.client, target)
		return resolvedNumber, resolved, err
	}
	resolved, err := canonicalResourceTarget(env, target)
	return resolvedNumber, resolved, err
}

// jsonNumber wraps a decimal string as a JSON number.
func jsonNumber(text string) any { return json.Number(text) }

// decodeResponseObject decodes a JSON API response, keeping numbers exact.
func decodeResponseObject(data []byte) (object, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	record, _ := value.(object)
	return record, nil
}

// authorizeTarget is the effect client's authorize: one resolved target of an
// effect, re-proved against the ledger and the profile's effect scope.
func (x *claimExecution) authorizeTarget(ctx context.Context, repository string, number any, resource object) (object, error) {
	if x.targetRepository != "" && repository != x.targetRepository {
		return nil, protocol.PlainError("Claim adapter effect target conflicts with its fixed repository")
	}
	message := object{}
	for key, value := range resource {
		if key != "run_id" {
			message[key] = value
		}
	}
	message["type"], message["claim_handle"], message["repo"] = "work_queue_resource_effect", x.identity.ClaimHandle, repository
	targetFields := object{}
	maps.Copy(targetFields, resource)
	targetFields["repository"] = repository
	if number != nil {
		message["item_number"] = number
		targetFields["number"] = number
	}
	target, err := canonicalResourceTarget(x.rt.Env, targetFields)
	if err != nil {
		return nil, err
	}
	if _, _, err := x.authorize(ctx, message, claimAuthorizeOptions{effect: true, resource: target, hasResource: true, requireCompletion: true}); err != nil {
		return nil, err
	}
	return target, nil
}

// optionalNumber is a resolved resource number, or nil (undefined).
func optionalNumber(number *int64) any {
	if number == nil {
		return nil
	}
	return *number
}

// effectRecord is the inventory entry of a gated write before it runs. A
// createCommitOnBranch mutation also carries its operation, branch and expected
// head (see commitOnBranch); the client records its response commit.
type effectRecord struct {
	Repository      any    `json:"repository"`
	Number          any    `json:"number"`
	Kind            string `json:"kind"`
	Expected        object `json:"expected,omitempty"`
	Operation       string `json:"operation,omitempty"`
	BranchName      any    `json:"branch_name,omitempty"`
	ExpectedHeadOID any    `json:"expected_head_oid,omitempty"`
}

// effectGate is the decision of the effect gate on one client call.
type effectGate struct {
	// Kind is "read" (forwarded unchanged) or "write" (recorded, after authorization).
	Kind    string        `json:"kind"`
	Record  *effectRecord `json:"record,omitempty"`
	Targets []object      `json:"targets,omitempty"`
}

// compiledRESTResources are the compiled adapter targets of a REST call, if any.
func (x *claimExecution) compiledRESTResources(call restEffectCall) []object {
	if targets := x.resourceEffects(strings.Join(call.Names, ".")); targets != nil {
		return targets
	}
	if targets := x.resourceEffects("request:" + call.Method + " " + routeMethodPrefix.ReplaceAllString(call.Route, "")); targets != nil {
		return targets
	}
	return x.resourceEffects("request:" + call.Method + " " + routeMethodPrefix.ReplaceAllString(call.URL, ""))
}

// gateREST decides one REST call: reads pass, writes are resolved and every
// target is authorized before the write is recorded.
func (x *claimExecution) gateREST(ctx context.Context, call restEffectCall) (effectGate, *int64, error) {
	env := x.rt.Env
	if call.Params == nil {
		call.Params = object{}
	}
	if len(call.Names) > 0 && call.Names[0] == "paginate" {
		if call.Method != http.MethodGet {
			return effectGate{}, nil, protocol.PlainError("Claim effect clients only paginate explicit read endpoints")
		}
		return effectGate{Kind: "read"}, nil, assertAPIOrigin(env, call.Route, call.Params)
	}
	if err := assertAPIOrigin(env, call.Route, call.Params); err != nil {
		return effectGate{}, nil, err
	}
	if call.Method == http.MethodGet || call.Method == http.MethodHead || call.Method == http.MethodOptions {
		return effectGate{Kind: "read"}, nil, nil
	}
	if err := assertAPIOrigin(env, call.URL, call.Params); err != nil {
		return effectGate{}, nil, err
	}
	repository, err := repositoryFromRoute(env, call.URL, call.Params)
	if err != nil {
		return effectGate{}, nil, err
	}
	kind := restEffectKind(call.Names, call.Route, call.Params)
	compiled := x.compiledRESTResources(call)
	namespace, name := "", call.Names[len(call.Names)-1]
	if len(call.Names) > 1 {
		namespace = call.Names[1]
	}
	number, resource, err := x.resolveRESTResource(ctx, call.URL, call.Params, namespace, compiled)
	if err != nil {
		return effectGate{}, nil, err
	}
	pathname, err := nativePathname(call.URL)
	if err != nil {
		return effectGate{}, nil, err
	}
	treeMutation := (namespace == "git" && name == "createTree") || gitTreesPattern.MatchString(pathname)
	stagedGitObject := (namespace == "git" && slices.Contains([]string{"createBlob", "createTree", "createCommit"}, name)) || gitObjectsPattern.MatchString(pathname)
	releaseAsset := releaseAssetPattern.MatchString(pathname)
	semanticFileAdapter := stagedGitObject || (namespace == "git" && (name == "createRef" || name == "updateRef")) ||
		((call.Method == http.MethodPost || call.Method == http.MethodPatch) && gitRefsPattern.MatchString(pathname)) ||
		kind == "sarif" || kind == "code_coverage" || (namespace == "pulls" && name == "create") ||
		(call.Method == http.MethodPost && pullCreationPattern.MatchString(pathname)) || semanticUploadPattern.MatchString(pathname) || releaseAsset
	resources := compiled
	if resources == nil {
		resources = []object{resource}
	}
	gate := effectGate{Kind: "write", Targets: []object{}}
	for _, target := range resources {
		if compiled != nil {
			for field, value := range resource {
				if target[field] != value {
					return effectGate{}, nil, protocol.PlainError("Native adapter operation conflicts with its independently resolved Claim target")
				}
			}
			for field := range target {
				semanticSelector := (field == "path" && semanticFileAdapter) || (field == "ref" && (stagedGitObject || releaseAsset))
				if _, ok := resource[field]; !ok && !semanticSelector {
					return effectGate{}, nil, protocol.PlainError("Native adapter operation omits its protected Claim target selector")
				}
			}
		}
		if !treeMutation || compiled != nil {
			authorized, err := x.authorizeTarget(ctx, repository, optionalNumber(number), target)
			if err != nil {
				return effectGate{}, nil, err
			}
			gate.Targets = append(gate.Targets, authorized)
		}
	}
	if treeMutation {
		entries, ok := call.Params["tree"].([]any)
		if !ok || len(entries) < 1 || len(entries) > 4096 {
			return effectGate{}, nil, protocol.PlainError("Claim git tree requires a bounded concrete path set")
		}
		for _, value := range entries {
			entry, _ := value.(object)
			path, _ := entry["path"].(string)
			if path == "" {
				return effectGate{}, nil, protocol.PlainError("Claim git tree has an unresolved effect path")
			}
			matched := 0
			for _, target := range resources {
				if existing, ok := target["path"]; ok && existing != path {
					continue
				}
				matched++
				if compiled != nil && target["path"] == path {
					// The compiled target was already authorized with this exact path.
					continue
				}
				scoped := object{}
				maps.Copy(scoped, target)
				scoped["path"] = path
				authorized, err := x.authorizeTarget(ctx, repository, optionalNumber(number), scoped)
				if err != nil {
					return effectGate{}, nil, err
				}
				gate.Targets = append(gate.Targets, authorized)
			}
			if matched == 0 {
				return effectGate{}, nil, protocol.PlainError("Claim git tree path is outside its protected adapter target set")
			}
		}
	}
	record := &effectRecord{Repository: repository, Number: nil, Kind: kind, Expected: object{}}
	if number != nil {
		record.Number = *number
	}
	body, _ := call.Body.(object)
	for _, field := range expectedEffectFields {
		if value, ok := body[field]; ok {
			record.Expected[field] = jsonClone(value)
		}
	}
	if kind == "git_ref" {
		if ref, ok := resource["ref"]; ok {
			record.Expected["ref"] = ref
		}
		if sha, ok := body["sha"]; ok {
			record.Expected["sha"] = sha
		}
	}
	gate.Record = record
	return gate, number, nil
}

// apiRequestPath is the path of a resolved request URL relative to the API base.
func apiRequestPath(env map[string]string, requestURL string) string {
	target := routeMethodPrefix.ReplaceAllString(requestURL, "")
	if base := envAPIBase(env); strings.HasPrefix(target, base) {
		return target[len(base):]
	}
	return target
}

// restWrite gates, records and performs one REST call, returning its data.
func (x *claimExecution) restWrite(ctx context.Context, call restEffectCall) (object, error) {
	gate, _, err := x.gateREST(ctx, call)
	if err != nil {
		return nil, err
	}
	var attempt *effectAttempt
	if gate.Kind == "write" {
		claimsLog.Printf("effect.mutate.start graphql=false")
		attempt = x.record(object{"repository": gate.Record.Repository, "number": gate.Record.Number, "kind": gate.Record.Kind, "expected": gate.Record.Expected, "outcome": "unknown"})
	}
	var data object
	request := apiRequest{Method: call.Method, Path: apiRequestPath(x.rt.Env, call.URL)}
	if call.Body != nil {
		request.Body = call.Body
	}
	response, err := x.client.Do(ctx, request)
	if err != nil {
		claimsLog.Printf("effect.mutate.failed status=%d", httpStatus(err))
		return nil, err
	}
	if len(strings.TrimSpace(string(response.Body))) > 0 {
		decoded, err := decodeResponseObject(response.Body)
		if err != nil {
			return nil, err
		}
		data = decoded
	}
	if attempt != nil {
		attempt.fields["outcome"] = "succeeded"
		if number, ok := protocol.MemberInt(data, "number"); ok && number != 0 {
			attempt.fields["number"] = data["number"]
		}
		if id := protocol.ScalarText(data["id"]); id != "" && id != "0" {
			attempt.fields["id"] = id
		}
		if strings.HasPrefix(gate.Record.Kind, "git_") {
			nested, _ := data["object"].(object)
			if sha := protocol.MemberString(data, "sha"); sha != "" {
				attempt.fields["id"] = sha
			} else if sha := protocol.MemberString(nested, "sha"); sha != "" {
				attempt.fields["id"] = sha
			}
		}
	}
	return data, nil
}

// restCall builds and performs an Octokit endpoint call: template is the route
// with {placeholders}, parameters the method arguments (URL fields and body).
func (x *claimExecution) restCall(ctx context.Context, names []string, method, template string, parameters object) (object, error) {
	used := map[string]bool{}
	var failure error
	path := RouteTemplateField.ReplaceAllStringFunc(template, func(field string) string {
		key := field[1 : len(field)-1]
		used[key] = true
		value, ok := parameters[key]
		if !ok {
			failure = protocol.PlainError("Claim native request is missing its " + key + " parameter")
			return ""
		}
		text := protocol.ScalarText(value)
		if text == "" {
			failure = protocol.QueueError("request_invalid", "Claim native request parameter %s must be a non-empty string or an integer", key)
			return ""
		}
		return encodeURIComponent(text)
	})
	if failure != nil {
		return nil, failure
	}
	body := object{}
	for key, value := range parameters {
		if !used[key] {
			body[key] = value
		}
	}
	merged := object{}
	for key, value := range parameters {
		if !slices.Contains([]string{"branch", "ref", "path", "tree", "head", "head_repo"}, key) {
			merged[key] = value
		}
	}
	maps.Copy(merged, body)
	call := restEffectCall{Names: names, Method: method, Route: template, URL: envAPIBase(x.rt.Env) + path, Params: merged}
	if method != http.MethodGet && len(body) > 0 {
		call.Body = body
	}
	if names[0] == "request" {
		call.Route = method + " " + template
	}
	return x.restWrite(ctx, call)
}
