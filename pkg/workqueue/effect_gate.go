//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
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
	routeTemplateField      = regexp.MustCompile(`\{([A-Za-z_][A-Za-z_0-9]*)\}`)
	headsTagsPattern        = regexp.MustCompile(`^(?:heads|tags)/`)
)

// readEffectMethods are Octokit method names that read; any other unspecified
// method defaults to POST.
var readEffectMethods = []string{"get", "list", "getSarif", "getAnalysis", "getComment", "getCommit", "getRef", "getTree", "getBlob", "getArtifact", "getBranch", "getByUsername", "getWorkflowRun", "getWorkflowRunAttempt", "compareCommits"}

// expectedEffectFields are body fields copied into an effect's expected state.
var expectedEffectFields = []string{"title", "body", "state", "state_reason", "milestone", "labels", "assignees"}

// gitEffectKinds are the native Git write kinds by Octokit method.
var gitEffectKinds = map[string]string{"createBlob": "git_blob", "createTree": "git_tree", "createCommit": "git_commit", "createRef": "git_ref", "updateRef": "git_ref"}

// RESTEffectCall is one REST call of a Claim effect client after Octokit
// resolved it (endpoint.merge / endpoint.parse).
type RESTEffectCall struct {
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

// jsURL is new URL(value, base): an absolute URL or one resolved against base.
func jsURL(value, base string) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err == nil && base != "" && !parsed.IsAbs() {
		var root *url.URL
		if root, err = url.Parse(base); err == nil {
			parsed = root.ResolveReference(parsed)
		}
	}
	if err != nil || !parsed.IsAbs() || parsed.Host == "" && (parsed.Scheme == "http" || parsed.Scheme == "https") {
		return nil, plainError("Claim API target is not a valid URL")
	}
	return parsed, nil
}

// jsOrigin is URL.origin.
func jsOrigin(parsed *url.URL) string {
	origin := strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Hostname())
	if port := urlPort(parsed); port != "" {
		origin += ":" + port
	}
	return origin
}

// jsPathname is URL.pathname ("/" for an empty path).
func jsPathname(parsed *url.URL) string {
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
		parsed, err := jsURL(target, "")
		if err != nil {
			return "", err
		}
		pathname = jsPathname(parsed)
	} else if index := strings.IndexAny(target, "?#"); index >= 0 {
		pathname = target[:index]
	}
	segments := strings.Split(pathname, "/")
	for index, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		if err != nil || !utf8.ValidString(decoded) {
			return "", plainError("Claim native target has malformed path encoding")
		}
		segments[index] = decoded
	}
	return strings.Join(segments, "/"), nil
}

// RepositoryFromRoute is the repository a REST route addresses: its concrete
// /repos/{owner}/{repo} segment, else the owner and repo parameters of a templated route.
func RepositoryFromRoute(env map[string]string, route string, parameters object) (string, error) {
	approved, err := jsURL(envAPIRaw(env), "")
	if err != nil {
		return "", err
	}
	if absoluteHTTPPattern.MatchString(route) {
		absolute, err := jsURL(route, "")
		if err != nil {
			return "", err
		}
		if jsOrigin(absolute) != jsOrigin(approved) {
			return "", plainError("Claim effects cannot use an unapproved API origin")
		}
	}
	decoded, err := nativePathname(route)
	if err != nil {
		return "", err
	}
	prefix := strings.TrimSuffix(jsPathname(approved), "/")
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
		return "", plainError("Claim effect has no independently resolved repository target")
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
	approved, err := jsURL(envAPIRaw(env), "")
	if err != nil {
		return err
	}
	if base, ok := parameters["baseUrl"]; ok {
		text, _ := base.(string)
		parsed, err := jsURL(text, "")
		if err != nil {
			return err
		}
		if strings.TrimSuffix(parsed.String(), "/") != strings.TrimSuffix(approved.String(), "/") {
			return plainError("Claim clients cannot override the approved API base URL")
		}
	}
	target := routeMethodPrefix.ReplaceAllString(route, "")
	if strings.HasPrefix(target, "//") {
		return plainError("Claim clients cannot use an unapproved API origin")
	}
	if schemePattern.MatchString(target) {
		parsed, err := jsURL(target, "")
		if err != nil {
			return err
		}
		if jsOrigin(parsed) != jsOrigin(approved) {
			return plainError("Claim clients cannot use an unapproved API origin")
		}
	}
	return nil
}

// RESTEffectKind classifies a REST write by its Octokit method and route.
func RESTEffectKind(names []string, route string, parameters object) string {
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
	case jsTruthy(parameters["comment_id"], true) || commentNamePattern.MatchString(name) || commentsRoutePattern.MatchString(route):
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

// jsString is String(value) of a generic JSON scalar.
func jsString(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case nil:
		return "undefined"
	case bool:
		if value {
			return "true"
		}
		return "false"
	case int64:
		return jsNumberString(value)
	case int:
		return jsNumberString(int64(value))
	}
	data, _ := canonicalGeneric(value)
	return strings.Trim(string(data), `"`)
}

// firstTruthy is JavaScript `a || b || c`: the first truthy value, else the last.
func firstTruthy(record object, keys ...string) (any, bool) {
	var last any
	present := false
	for _, key := range keys {
		value, ok := record[key]
		if jsTruthy(value, true) {
			return value, true
		}
		last, present = value, ok
	}
	return last, present && last != nil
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
	if pullCreation && slices.ContainsFunc(compiled, func(target object) bool { return has(target, "ref") }) {
		head, _ := parameters["head"].(string)
		if head == "" || strings.Contains(head, ":") || parameters["head_repo"] != nil {
			return nil, nil, plainError("Claim pull head requires an independently resolved native branch repository")
		}
		resource["ref"] = "refs/heads/" + head
	}
	if match := concretePathPattern.FindStringSubmatch(pathname); match != nil && !strings.Contains(match[1], "{") {
		if existing, ok := resource["path"]; ok && existing != match[1] {
			return nil, nil, plainError("Claim native file path conflicts with its request selector")
		}
		resource["path"] = match[1]
	}
	if match := concreteRefPattern.FindStringSubmatch(pathname); match != nil && !strings.Contains(match[1], "{") {
		if existing, ok := resource["ref"]; ok {
			text, ok := existing.(string)
			if !ok {
				return nil, nil, typeError("resource.ref.replace is not a function")
			}
			if strings.TrimPrefix(text, "refs/") != strings.TrimPrefix(match[1], "refs/") {
				return nil, nil, plainError("Claim native ref conflicts with its request selector")
			}
		}
		resource["ref"] = match[1]
	}
	if _, ok := resource["ref"]; refs && !ok {
		return nil, nil, plainError("Claim native ref has no resolved effect selector")
	}
	if branch, ok := parameters["branch"]; ok && has(resource, "path") {
		text, _ := branch.(string)
		if text == "" {
			return nil, nil, plainError("Claim native branch is not a resolved string")
		}
		ref := "refs/heads/" + text
		if existing, ok := resource["ref"]; ok && existing != ref {
			return nil, nil, plainError("Claim native branch conflicts with its request selector")
		}
		resource["ref"] = ref
	}
	var number any
	hasNumber := false
	if match := concreteNumberPattern.FindStringSubmatch(pathname); match != nil {
		number, hasNumber = match[1], true
	} else if !concrete {
		number, hasNumber = firstTruthy(parameters, "issue_number", "pull_number", "discussion_number")
	}
	commentRoute := commentRoutePattern.FindStringSubmatch(pathname)
	var commentID any
	if commentRoute != nil {
		commentID = commentRoute[2]
	} else if !concrete {
		commentID = parameters["comment_id"]
	}
	if jsTruthy(commentID, true) {
		repository, err := RepositoryFromRoute(env, route, parameters)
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
		data, err := restGet(ctx, x.client, "/repos/"+owner+"/"+name+"/"+collection+"/comments/"+encodeURIComponent(jsString(commentID)))
		if err != nil {
			return nil, nil, err
		}
		if data == nil || jsString(data["id"]) != jsString(commentID) {
			return nil, nil, plainError("Claim comment target identity mismatch")
		}
		parent, _ := data[parentField].(string)
		prefix := envAPIBase(env) + "/repos/" + repository + "/" + collection + "/"
		if !strings.HasPrefix(parent, prefix) || !decimalPattern.MatchString(parent[len(prefix):]) {
			return nil, nil, plainError("Claim comment target has no independently resolved parent")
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
		value, ok := jsSafeInteger(jsonNumber(identity))
		if !ok || value < 1 {
			return nil, nil, plainError("Claim resource number is invalid")
		}
		resolvedNumber = &value
		repository, err := RepositoryFromRoute(env, route, parameters)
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
		if actual, ok := jsSafeInteger(data["number"]); data == nil || !ok || actual != value {
			return nil, nil, plainError("Claim effect parent identity mismatch")
		}
		parent, err := resolveParentResourceTarget(ctx, env, x.client, object{"repository": repository, "kind": kind, "number": value}, data)
		if err != nil {
			return nil, nil, err
		}
		for key, nested := range parent {
			resource[key] = nested
		}
	}
	if match := actionsRunPattern.FindStringSubmatch(pathname); match != nil {
		resource["target_run_id"] = match[1]
	} else if value, ok := parameters["run_id"]; ok && !concrete {
		resource["target_run_id"] = value
	}
	if ref, ok := resource["ref"].(string); ok && headsTagsPattern.MatchString(ref) {
		resource["ref"] = "refs/" + ref
	}
	repository, err := RepositoryFromRoute(env, route, parameters)
	if err != nil {
		return nil, nil, err
	}
	target := object{}
	for key, value := range resource {
		target[key] = value
	}
	target["repository"] = repository
	if resolvedNumber != nil {
		target["number"] = *resolvedNumber
	}
	if _, ok := resource["repository_id"]; !ok {
		resolved, err := resolveRepositoryTarget(ctx, env, x.client, target)
		return resolvedNumber, resolved, err
	}
	resolved, err := CanonicalResourceTarget(env, target)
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
		return nil, plainError("Claim adapter effect target conflicts with its fixed repository")
	}
	message := object{}
	for key, value := range resource {
		if key != "run_id" {
			message[key] = value
		}
	}
	message["type"], message["claim_handle"], message["repo"] = "work_queue_resource_effect", x.identity.ClaimHandle, repository
	targetFields := object{}
	for key, value := range resource {
		targetFields[key] = value
	}
	targetFields["repository"] = repository
	if jsTruthy(number, true) {
		message["item_number"] = number
		targetFields["number"] = number
	}
	target, err := CanonicalResourceTarget(x.rt.Env, targetFields)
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

// EffectRecord is the inventory entry of a gated write before it runs.
type EffectRecord struct {
	Repository any    `json:"repository"`
	Number     any    `json:"number"`
	Kind       string `json:"kind"`
	Expected   object `json:"expected,omitempty"`
}

// EffectGate is the decision of the effect gate on one client call.
type EffectGate struct {
	// Kind is "read" (forwarded unchanged) or "write" (recorded, after authorization).
	Kind    string        `json:"kind"`
	Record  *EffectRecord `json:"record,omitempty"`
	Targets []object      `json:"targets,omitempty"`
	// CommitOnBranch marks a single createCommitOnBranch mutation, whose
	// response commit is recorded with the effect.
	CommitOnBranch bool `json:"commit_on_branch,omitempty"`
}

// compiledRESTResources are the compiled adapter targets of a REST call, if any.
func (x *claimExecution) compiledRESTResources(call RESTEffectCall) []object {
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
func (x *claimExecution) gateREST(ctx context.Context, call RESTEffectCall) (EffectGate, *int64, error) {
	env := x.rt.Env
	if call.Params == nil {
		call.Params = object{}
	}
	if len(call.Names) > 0 && call.Names[0] == "paginate" {
		if call.Method != http.MethodGet {
			return EffectGate{}, nil, plainError("Claim effect clients only paginate explicit read endpoints")
		}
		return EffectGate{Kind: "read"}, nil, assertAPIOrigin(env, call.Route, call.Params)
	}
	if err := assertAPIOrigin(env, call.Route, call.Params); err != nil {
		return EffectGate{}, nil, err
	}
	if call.Method == http.MethodGet || call.Method == http.MethodHead || call.Method == http.MethodOptions {
		return EffectGate{Kind: "read"}, nil, nil
	}
	if err := assertAPIOrigin(env, call.URL, call.Params); err != nil {
		return EffectGate{}, nil, err
	}
	repository, err := RepositoryFromRoute(env, call.URL, call.Params)
	if err != nil {
		return EffectGate{}, nil, err
	}
	kind := RESTEffectKind(call.Names, call.Route, call.Params)
	compiled := x.compiledRESTResources(call)
	namespace, name := "", call.Names[len(call.Names)-1]
	if len(call.Names) > 1 {
		namespace = call.Names[1]
	}
	number, resource, err := x.resolveRESTResource(ctx, call.URL, call.Params, namespace, compiled)
	if err != nil {
		return EffectGate{}, nil, err
	}
	pathname, err := nativePathname(call.URL)
	if err != nil {
		return EffectGate{}, nil, err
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
	gate := EffectGate{Kind: "write", Targets: []object{}}
	for _, target := range resources {
		if compiled != nil {
			for field, value := range resource {
				if target[field] != value {
					return EffectGate{}, nil, plainError("Native adapter operation conflicts with its independently resolved Claim target")
				}
			}
			for field := range target {
				semanticSelector := (field == "path" && semanticFileAdapter) || (field == "ref" && (stagedGitObject || releaseAsset))
				if _, ok := resource[field]; !ok && !semanticSelector {
					return EffectGate{}, nil, plainError("Native adapter operation omits its protected Claim target selector")
				}
			}
		}
		if !treeMutation || compiled != nil {
			authorized, err := x.authorizeTarget(ctx, repository, optionalNumber(number), target)
			if err != nil {
				return EffectGate{}, nil, err
			}
			gate.Targets = append(gate.Targets, authorized)
		}
	}
	if treeMutation {
		entries, ok := call.Params["tree"].([]any)
		if !ok || len(entries) < 1 || len(entries) > 4096 {
			return EffectGate{}, nil, plainError("Claim git tree requires a bounded concrete path set")
		}
		for _, value := range entries {
			entry, _ := value.(object)
			path, _ := entry["path"].(string)
			if path == "" {
				return EffectGate{}, nil, plainError("Claim git tree has an unresolved effect path")
			}
			matched := 0
			for _, target := range resources {
				if existing, ok := target["path"]; ok && existing != path {
					continue
				}
				matched++
				scoped := object{}
				for key, nested := range target {
					scoped[key] = nested
				}
				scoped["path"] = path
				authorized, err := x.authorizeTarget(ctx, repository, optionalNumber(number), scoped)
				if err != nil {
					return EffectGate{}, nil, err
				}
				gate.Targets = append(gate.Targets, authorized)
			}
			if matched == 0 {
				return EffectGate{}, nil, plainError("Claim git tree path is outside its protected adapter target set")
			}
		}
	}
	record := &EffectRecord{Repository: repository, Number: nil, Kind: kind, Expected: object{}}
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
func (x *claimExecution) restWrite(ctx context.Context, call RESTEffectCall) (object, error) {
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
	request := APIRequest{Method: call.Method, Path: apiRequestPath(x.rt.Env, call.URL)}
	if call.Body != nil {
		request.Body = call.Body
	}
	response, err := x.client.Do(ctx, request)
	if err != nil {
		claimsLog.Printf("effect.mutate.failed status=%d", HTTPStatus(err))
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
		if jsTruthy(data["number"], true) {
			attempt.fields["number"] = data["number"]
		}
		if jsTruthy(data["id"], true) {
			attempt.fields["id"] = jsString(data["id"])
		}
		if strings.HasPrefix(gate.Record.Kind, "git_") {
			nested, _ := data["object"].(object)
			if jsTruthy(data["sha"], true) {
				attempt.fields["id"] = jsString(data["sha"])
			} else if jsTruthy(nested["sha"], true) {
				attempt.fields["id"] = jsString(nested["sha"])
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
	path := routeTemplateField.ReplaceAllStringFunc(template, func(field string) string {
		key := field[1 : len(field)-1]
		used[key] = true
		value, ok := parameters[key]
		if !ok {
			failure = plainError("Claim native request is missing its " + key + " parameter")
			return ""
		}
		return encodeURIComponent(jsString(value))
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
	for key, value := range body {
		merged[key] = value
	}
	call := RESTEffectCall{Names: names, Method: method, Route: template, URL: envAPIBase(x.rt.Env) + path, Params: merged}
	if method != http.MethodGet && len(body) > 0 {
		call.Body = body
	}
	if names[0] == "request" {
		call.Route = method + " " + template
	}
	return x.restWrite(ctx, call)
}
