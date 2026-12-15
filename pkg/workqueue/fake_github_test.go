package workqueue

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// fakeGitHub is the GitHub of differential scenarios. Go code reaches it through
// Do; JavaScript reaches it over HTTP (ServeHTTP). Both see the same routes, the
// same canned data and the same write log. The queue ledger lives in its Git
// Data API (refs/commits/trees/blobs), which Go reaches through ledgerStore.
type fakeGitHub struct {
	mu sync.Mutex
	// data is the scenario's canned GitHub state ("github" member), mutable by routes.
	data map[string]any
	// writes records every non-GET request outside the ledger's Git Data traffic.
	writes []fakeWrite
	// failures are injected HTTP failures, consumed in order of match.
	failures []fakeFailure
	// races are ledgers a concurrent writer commits just before each of the next
	// queue-branch updates, so that update loses its compare-and-swap.
	races []string

	owner, repo, branch string
	serial              int
	blobs               map[string]string
	trees               map[string]fakeTree
	commits             map[string]fakeGitCommit
	refs                map[string]string
	runSerial           int
	// scope selects the scenario file's own routes ahead of the shared ones.
	scope string
}

type fakeTree struct{ entries []fakeTreeEntry }

type fakeTreeEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
}

type fakeGitCommit struct {
	tree    string
	parents []string
	message string
}

// fakeWrite is one recorded API write: method, path with query, JSON body.
type fakeWrite struct {
	Method string `json:"method"`
	Route  string `json:"route"`
	Params any    `json:"params"`
}

type fakeFailure struct {
	Method string `json:"method"`
	Route  string `json:"route"`
	Status int    `json:"status"`
	Times  int    `json:"times"`
	Body   any    `json:"body"`
}

// fakeRequest is one request as routes see it.
type fakeRequest struct {
	Method string
	Path   string
	Query  url.Values
	Body   any
	// Match holds the route pattern's submatches.
	Match []string
}

// fakeRoute serves one method and path pattern; it returns status and body.
type fakeRoute struct {
	method  string
	pattern *regexp.Regexp
	serve   func(f *fakeGitHub, request fakeRequest) (int, any)
	// ledger marks Git Data traffic of the queue ledger, excluded from writes.
	ledger bool
	// scope is the scenario file that owns the route; "" routes are shared.
	scope string
}

// fakeRoutes are the routes of every fake; scenario test files append theirs.
var fakeRoutes = []fakeRoute{}

// currentFakeScope is the scope routes and scenarios registered now belong to.
var currentFakeScope string

// scenarioScopes are the fake route scopes of scoped scenarios by name.
var scenarioScopes = map[string]string{}

// fakeScope makes the routes and scenarios an init registers until the returned
// function runs private to scope: its scenarios see them ahead of the shared
// routes, and no other scenario sees them. Use `defer fakeScope("x")()`.
func fakeScope(scope string) func() {
	existing := map[string]bool{}
	for name := range scenarios {
		existing[name] = true
	}
	currentFakeScope = scope
	return func() {
		for name := range scenarios {
			if !existing[name] {
				scenarioScopes[name] = scope
			}
		}
		currentFakeScope = ""
	}
}

func registerFakeRoute(method, pattern string, ledger bool, serve func(f *fakeGitHub, request fakeRequest) (int, any)) {
	fakeRoutes = append(fakeRoutes, fakeRoute{method: method, pattern: regexp.MustCompile("^" + pattern + "$"), serve: serve, ledger: ledger, scope: currentFakeScope})
}

// routes are the routes f serves in match order: its scope's, then the shared.
func (f *fakeGitHub) routes() []fakeRoute {
	ordered := make([]fakeRoute, 0, len(fakeRoutes))
	for _, route := range fakeRoutes {
		if f.scope != "" && route.scope == f.scope {
			ordered = append(ordered, route)
		}
	}
	for _, route := range fakeRoutes {
		if route.scope == "" {
			ordered = append(ordered, route)
		}
	}
	return ordered
}

func newFakeGitHub(repository, branch string, data map[string]any, ledger string) *fakeGitHub {
	owner, repo, _ := strings.Cut(repository, "/")
	if data == nil {
		data = map[string]any{}
	}
	f := &fakeGitHub{data: data, owner: owner, repo: repo, branch: branch, blobs: map[string]string{}, trees: map[string]fakeTree{}, commits: map[string]fakeGitCommit{}, refs: map[string]string{}, runSerial: 200}
	if failures, ok := data["fail"]; ok {
		encoded, _ := json.Marshal(failures)
		_ = json.Unmarshal(encoded, &f.failures)
	}
	if races, ok := data["race"].([]any); ok {
		for _, race := range races {
			f.races = append(f.races, fakeString(race))
		}
	}
	if refs, ok := data["refs"].(map[string]any); ok {
		for ref, sha := range refs {
			f.refs[ref] = fakeString(sha)
		}
	}
	if ledger != "" {
		f.installLedger(ledger, "")
	}
	return f
}

func (f *fakeGitHub) id(prefix string) string {
	f.serial++
	sum := sha1.Sum([]byte(fmt.Sprintf("%s-%d", prefix, f.serial)))
	return hex.EncodeToString(sum[:])
}

// installLedger commits contents as the queue log on top of parent ("" = root).
func (f *fakeGitHub) installLedger(contents, parent string) string {
	blob, tree, commit := f.id("blob"), f.id("tree"), f.id("commit")
	f.blobs[blob] = contents
	f.trees[tree] = fakeTree{entries: []fakeTreeEntry{{Path: FileName, Mode: "100644", Type: "blob", SHA: blob}}}
	parents := []string{}
	if parent != "" {
		parents = append(parents, parent)
	}
	f.commits[commit] = fakeGitCommit{tree: tree, parents: parents}
	f.refs["heads/"+f.branch] = commit
	return commit
}

// ledger returns the queue log at the branch head, or "" without a branch.
func (f *fakeGitHub) ledger() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	head, ok := f.refs["heads/"+f.branch]
	if !ok {
		return ""
	}
	for _, entry := range f.trees[f.commits[head].tree].entries {
		if entry.Path == FileName {
			return f.blobs[entry.SHA]
		}
	}
	return ""
}

// Do serves a Go request.
func (f *fakeGitHub) Do(_ context.Context, request APIRequest) (APIResponse, error) {
	var body any
	if request.Body != nil {
		data, err := json.Marshal(request.Body)
		if err != nil {
			return APIResponse{}, err
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			return APIResponse{}, err
		}
	}
	status, headers, data := f.serve(request.Method, request.Path, body)
	if status < 200 || status > 299 {
		return APIResponse{}, newHTTPError(request, status, headers, data)
	}
	return APIResponse{Status: status, Headers: headers, Body: data}, nil
}

// ServeHTTP serves a JavaScript request.
func (f *fakeGitHub) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	var body any
	data, _ := io.ReadAll(request.Body)
	if len(bytes.TrimSpace(data)) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&body); err != nil {
			http.Error(writer, `{"message":"invalid JSON body"}`, http.StatusBadRequest)
			return
		}
	}
	path := request.URL.EscapedPath()
	if request.URL.RawQuery != "" {
		path += "?" + request.URL.RawQuery
	}
	status, headers, response := f.serve(request.Method, path, body)
	for key, values := range headers {
		writer.Header()[key] = values
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_, _ = writer.Write(response)
}

func (f *fakeGitHub) serve(method, rawPath string, body any) (int, http.Header, []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path, rawQuery, _ := strings.Cut(rawPath, "?")
	query, _ := url.ParseQuery(rawQuery)
	route := path
	if rawQuery != "" {
		route += "?" + canonicalQuery(query)
	}
	headers := http.Header{"X-Github-Request-Id": {"0001:0002:0003:0004:0005"}}
	for _, candidate := range f.routes() {
		if candidate.method != method {
			continue
		}
		match := candidate.pattern.FindStringSubmatch(path)
		if match == nil {
			continue
		}
		if !candidate.ledger && method != http.MethodGet {
			f.writes = append(f.writes, fakeWrite{Method: method, Route: route, Params: body})
		}
		for index := range f.failures {
			failure := &f.failures[index]
			if failure.Times >= 0 && failure.Method == method && failure.Route == route {
				if failure.Times > 0 {
					failure.Times--
					if failure.Times == 0 {
						failure.Times = -1
					}
				}
				response, _ := json.Marshal(failure.Body)
				if failure.Body == nil {
					response = []byte(`{"message":"injected failure"}`)
				}
				return failure.Status, headers, response
			}
		}
		status, response := candidate.serve(f, fakeRequest{Method: method, Path: path, Query: query, Body: body, Match: match})
		data, _ := json.Marshal(response)
		if response == nil {
			data = []byte("{}")
		}
		return status, headers, data
	}
	return http.StatusNotFound, headers, []byte(`{"message":"Not Found"}`)
}

// canonicalQuery renders a query with sorted keys.
func canonicalQuery(query url.Values) string { return query.Encode() }

// object returns the canned object at path (e.g. "runs", "200"), creating maps.
func (f *fakeGitHub) object(keys ...string) map[string]any {
	current := f.data
	for _, key := range keys {
		next, ok := current[key].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[key] = next
		}
		current = next
	}
	return current
}

func notFound() (int, any) { return http.StatusNotFound, map[string]any{"message": "Not Found"} }

func fakeString(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	}
	return ""
}

func init() {
	repo := `/repos/([^/]+)/([^/]+)`
	registerFakeRoute(http.MethodGet, repo, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		repository := map[string]any{"id": json.Number("1"), "node_id": "R_1", "full_name": f.owner + "/" + f.repo, "default_branch": "main", "size": json.Number("1")}
		for key, value := range f.object("repository") {
			repository[key] = value
		}
		return http.StatusOK, repository
	})
	registerFakeRoute(http.MethodGet, repo+`/git/ref/(.+)`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		ref, _ := url.PathUnescape(request.Match[3])
		if ref == "heads/main" {
			return http.StatusOK, map[string]any{"ref": "refs/heads/main", "object": map[string]any{"sha": strings.Repeat("a", 40), "type": "commit"}}
		}
		sha, ok := f.refs[ref]
		if !ok {
			return notFound()
		}
		return http.StatusOK, map[string]any{"ref": "refs/" + ref, "object": map[string]any{"sha": sha, "type": "commit"}}
	})
	registerFakeRoute(http.MethodGet, repo+`/git/commits/([0-9a-f]+)`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		commit, ok := f.commits[request.Match[3]]
		if !ok {
			return notFound()
		}
		parents := []any{}
		for _, parent := range commit.parents {
			parents = append(parents, map[string]any{"sha": parent})
		}
		return http.StatusOK, map[string]any{"sha": request.Match[3], "tree": map[string]any{"sha": commit.tree}, "parents": parents, "message": commit.message}
	})
	registerFakeRoute(http.MethodGet, repo+`/git/trees/([0-9a-f]+)`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		tree, ok := f.trees[request.Match[3]]
		if !ok {
			return notFound()
		}
		return http.StatusOK, map[string]any{"sha": request.Match[3], "truncated": false, "tree": tree.entries}
	})
	registerFakeRoute(http.MethodGet, repo+`/git/blobs/([0-9a-f]+)`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		text, ok := f.blobs[request.Match[3]]
		if !ok {
			return notFound()
		}
		return http.StatusOK, map[string]any{"sha": request.Match[3], "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(text)), "size": len(text)}
	})
	registerFakeRoute(http.MethodPost, repo+`/git/blobs`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		content := fakeString(body["content"])
		if body["encoding"] == "base64" {
			decoded, _ := base64.StdEncoding.DecodeString(content)
			content = string(decoded)
		}
		sha := f.id("blob")
		f.blobs[sha] = content
		return http.StatusCreated, map[string]any{"sha": sha}
	})
	registerFakeRoute(http.MethodPost, repo+`/git/trees`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		entries := map[string]fakeTreeEntry{}
		if base, ok := body["base_tree"].(string); ok {
			for _, entry := range f.trees[base].entries {
				entries[entry.Path] = entry
			}
		}
		items, _ := body["tree"].([]any)
		for _, item := range items {
			entry, _ := item.(map[string]any)
			entries[fakeString(entry["path"])] = fakeTreeEntry{Path: fakeString(entry["path"]), Mode: fakeString(entry["mode"]), Type: fakeString(entry["type"]), SHA: fakeString(entry["sha"])}
		}
		tree := fakeTree{}
		for _, entry := range entries {
			tree.entries = append(tree.entries, entry)
		}
		sha := f.id("tree")
		f.trees[sha] = tree
		return http.StatusCreated, map[string]any{"sha": sha}
	})
	registerFakeRoute(http.MethodPost, repo+`/git/commits`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		parents := []string{}
		items, _ := body["parents"].([]any)
		for _, parent := range items {
			parents = append(parents, fakeString(parent))
		}
		sha := f.id("commit")
		f.commits[sha] = fakeGitCommit{tree: fakeString(body["tree"]), parents: parents, message: fakeString(body["message"])}
		return http.StatusCreated, map[string]any{"sha": sha}
	})
	registerFakeRoute(http.MethodPost, repo+`/git/refs`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		body, _ := request.Body.(map[string]any)
		ref := strings.TrimPrefix(fakeString(body["ref"]), "refs/")
		if _, exists := f.refs[ref]; exists {
			return http.StatusUnprocessableEntity, map[string]any{"message": "Reference already exists"}
		}
		f.refs[ref] = fakeString(body["sha"])
		return http.StatusCreated, map[string]any{"ref": "refs/" + ref}
	})
	// Leased ref deletion (test-only ?sha= lease): Claim-branch pruning.
	registerFakeRoute(http.MethodDelete, repo+`/git/(refs/.+)`, false, func(f *fakeGitHub, request fakeRequest) (int, any) {
		ref := strings.TrimPrefix(request.Match[3], "refs/")
		if f.refs[ref] == "" || f.refs[ref] != request.Query.Get("sha") {
			return http.StatusUnprocessableEntity, map[string]any{"message": "stale info"}
		}
		delete(f.refs, ref)
		return http.StatusNoContent, nil
	})
	// All advertised branch refs (the scenario harness's ls-remote).
	registerFakeRoute(http.MethodGet, repo+`/git/matching-refs/heads/?`, true, func(f *fakeGitHub, _ fakeRequest) (int, any) {
		refs := []any{}
		for ref, sha := range f.refs {
			if strings.HasPrefix(ref, "heads/") {
				refs = append(refs, map[string]any{"ref": "refs/" + ref, "object": map[string]any{"sha": sha}})
			}
		}
		return http.StatusOK, refs
	})
	registerFakeRoute(http.MethodPatch, repo+`/git/refs/(.+)`, true, func(f *fakeGitHub, request fakeRequest) (int, any) {
		ref, _ := url.PathUnescape(request.Match[3])
		if ref == "heads/"+f.branch {
			f.race()
		}
		body, _ := request.Body.(map[string]any)
		sha := fakeString(body["sha"])
		if force, _ := body["force"].(bool); !force {
			fastForward := false
			for _, parent := range f.commits[sha].parents {
				fastForward = fastForward || parent == f.refs[ref]
			}
			if !fastForward {
				return http.StatusUnprocessableEntity, map[string]any{"message": "Update is not a fast forward"}
			}
		}
		f.refs[ref] = sha
		return http.StatusOK, map[string]any{"ref": "refs/" + ref}
	})
}

// store returns a ledgerStore over the fake's queue branch.
func (f *fakeGitHub) store() ledgerStore { return fakeGitHubLedger{f} }

type fakeGitHubLedger struct{ f *fakeGitHub }

func (s fakeGitHubLedger) head(context.Context) (string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.f.refs["heads/"+s.f.branch], nil
}

func (s fakeGitHubLedger) read(_ context.Context, head string) ([]byte, string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	commit, ok := s.f.commits[head]
	if !ok {
		return nil, "", fmt.Errorf("unknown commit %s", head)
	}
	for _, entry := range s.f.trees[commit.tree].entries {
		if entry.Path == FileName {
			return []byte(s.f.blobs[entry.SHA]), commit.tree, nil
		}
	}
	return nil, "", queueError("ledger_invalid", "existing queue must contain exactly one regular log")
}

func (s fakeGitHubLedger) write(_ context.Context, parent, _ string, content []byte, message string) (string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.race()
	if s.f.refs["heads/"+s.f.branch] != parent {
		return "", errLedgerConflict
	}
	sha := s.f.installLedger(string(content), parent)
	commit := s.f.commits[sha]
	commit.message = message
	s.f.commits[sha] = commit
	return sha, nil
}

func (s fakeGitHubLedger) close() {}

func (s fakeGitHubLedger) defaultBranch(context.Context) (string, error) { return "main", nil }

func (s fakeGitHubLedger) advertisedRef(_ context.Context, ref string) (string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.f.refs[strings.TrimPrefix(ref, "refs/")], nil
}

// deleteRef goes through the leased-deletion route JavaScript uses, so both
// sides record the same write.
func (s fakeGitHubLedger) deleteRef(_ context.Context, ref, expected string) error {
	path := "/repos/" + s.f.owner + "/" + s.f.repo + "/git/" + ref + "?sha=" + expected
	status, headers, body := s.f.serve(http.MethodDelete, path, nil)
	if status < 200 || status > 299 {
		return newHTTPError(APIRequest{Method: http.MethodDelete, Path: path}, status, headers, body)
	}
	return nil
}

// nextRunID allocates a workflow run ID for a launched dispatch.
func (f *fakeGitHub) nextRunID() string {
	f.runSerial++
	return strconv.Itoa(f.runSerial - 1)
}

// race commits the next racing ledger on the queue branch head (caller holds mu).
func (f *fakeGitHub) race() {
	if len(f.races) == 0 {
		return
	}
	content := f.races[0]
	f.races = f.races[1:]
	f.installLedger(content, f.refs["heads/"+f.branch])
}
