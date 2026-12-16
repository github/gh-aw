//go:build !js && !wasm

package workqueue

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var (
	effectResourceFields  = []string{"repository", "kind", "host", "repository_id", "resource_id", "number", "comment_id", "run_id", "ref", "path"}
	effectDecimalFields   = []string{"repository_id", "resource_id", "number", "comment_id", "run_id"}
	effectReceiptKinds    = []string{"comment", "release", "check_run", "deployment", "repository", "unknown", "graphql", "git_blob", "git_tree", "git_commit", "git_ref", "queue_commit", "sarif", "code_coverage"}
	effectIdentityKinds   = []string{"issue", "pull_request", "release", "check_run", "deployment", "comment"}
	canonicalRepository   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	nativeDecimalPattern  = regexp.MustCompile(`^[1-9][0-9]{0,255}$`)
	gitRemoteURLPattern   = regexp.MustCompile(`^(?:https?|ssh)://`)
	scpRemotePattern      = regexp.MustCompile(`^(?:[^@/:]+@)?([^/:]+):(.+)$`)
	gitRemoteAliasPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,256}$`)
)

// envServerHost is expectedGitHubHost of env, as a JavaScript Error.
func envServerHost(env map[string]string) (string, error) {
	host, err := expectedGitHubHost(env["GITHUB_SERVER_URL"])
	if err != nil {
		return "", plainError(err.Error())
	}
	return host, nil
}

// envAPIBase is GITHUB_API_URL (default https://api.github.com) without a trailing slash.
func envAPIBase(env map[string]string) string {
	base := env["GITHUB_API_URL"]
	if base == "" {
		base = "https://api.github.com"
	}
	return strings.TrimSuffix(base, "/")
}

// envAPITrusted is isTrustedGitHubApiUrl of env.
func envAPITrusted(env map[string]string) (bool, error) {
	apiURL := env["GITHUB_API_URL"]
	if apiURL == "" {
		apiURL = "https://api.github.com"
	}
	trusted, err := trustedGitHubAPIURL(env["GITHUB_SERVER_URL"], apiURL)
	if err != nil {
		return false, plainError(err.Error())
	}
	return trusted, nil
}

// invalidIdentityText reports control characters (Go strings cannot hold the
// lone surrogates JavaScript also rejects).
func invalidIdentityText(value string) bool {
	return strings.ContainsFunc(value, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

// sameNativeNumber is `data && nativeDecimalIdentity(data.number) === number`.
func sameNativeNumber(data object, number string) (bool, error) {
	if data == nil {
		return false, nil
	}
	actual, err := nativeDecimalIdentity(data["number"])
	if err != nil {
		return false, err
	}
	return actual == number, nil
}

// ValidateEffectResource checks a closed effect target: a canonical repository
// plus bounded identity fields, decimal native IDs, the configured host, an
// Issue or Pull Request kind and a nontraversing path.
func ValidateEffectResource(env map[string]string, resource any) (object, error) {
	record, ok := resource.(object)
	repository, _ := record["repository"].(string)
	if !ok || !canonicalRepository.MatchString(repository) {
		return nil, queueError("claim_scope_invalid", "effect target requires a canonical repository")
	}
	validated := object{"repository": repository}
	keys := make([]string, 0, len(record))
	for key := range record {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(left, right string) int {
		return cmp.Compare(slices.Index(effectResourceFields, left), slices.Index(effectResourceFields, right))
	})
	for _, field := range keys {
		value, ok := record[field].(string)
		if !slices.Contains(effectResourceFields, field) || !ok || value == "" || len(value) > 256 || invalidIdentityText(value) {
			return nil, queueError("claim_scope_invalid", "effect target fields must be closed bounded nonempty identities")
		}
		if slices.Contains(effectDecimalFields, field) && !decimalPattern.MatchString(value) {
			return nil, queueError("claim_scope_invalid", "effect resource IDs must be positive canonical decimals")
		}
		if field == "host" {
			host, err := envServerHost(env)
			if err != nil {
				return nil, err
			}
			if value != host {
				return nil, queueError("claim_scope_invalid", "effect target host is unsupported")
			}
		}
		if field == "kind" && value != "issue" && value != "pull_request" {
			return nil, queueError("claim_scope_invalid", "effect target has an unknown resource kind")
		}
		if field == "path" && (strings.HasPrefix(value, "/") || strings.Contains(value, `\`) || slices.ContainsFunc(strings.Split(value, "/"), func(part string) bool { return part == "" || part == "." || part == ".." })) {
			return nil, queueError("claim_scope_invalid", "effect paths must be exact nontraversing repository-relative paths")
		}
		validated[field] = value
	}
	return validated, nil
}

// nativeDecimalIdentity is a lossless positive native ID: a safe integer or a
// canonical decimal string.
func nativeDecimalIdentity(value any) (string, error) {
	if number, ok := jsSafeInteger(value); ok {
		value = jsNumberString(number)
	}
	text, ok := value.(string)
	if !ok || !nativeDecimalPattern.MatchString(text) {
		return "", plainError("Claim effect target requires a lossless positive native identity")
	}
	return text, nil
}

func jsNumberString(number int64) string {
	return strconv.FormatInt(number, 10)
}

// CanonicalResourceTarget converts an independently resolved native target into
// a validated effect resource; receipt kinds and display fields are dropped.
func CanonicalResourceTarget(env map[string]string, resource any) (object, error) {
	record, ok := resource.(object)
	if !ok {
		return nil, plainError("Claim effect target requires an independently resolved resource")
	}
	target := object{}
	keys := make([]string, 0, len(record))
	for key := range record {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, field := range keys {
		value := record[field]
		if field == "id" || field == "url" {
			continue
		}
		key := field
		if field == "target_run_id" {
			key = "run_id"
		}
		if !slices.Contains(effectResourceFields, key) {
			return nil, plainError("Unsupported Claim effect target field: " + field)
		}
		if kind, ok := value.(string); key == "kind" && ok && slices.Contains(effectReceiptKinds, kind) {
			continue
		}
		if slices.Contains(effectDecimalFields, key) {
			identity, err := nativeDecimalIdentity(value)
			if err != nil {
				return nil, err
			}
			value = identity
		}
		target[key] = value
	}
	if id, ok := record["id"]; ok {
		if kind, _ := record["kind"].(string); slices.Contains(effectIdentityKinds, kind) {
			field := "resource_id"
			if kind == "comment" {
				field = "comment_id"
			}
			identity, err := nativeDecimalIdentity(id)
			if err != nil {
				return nil, err
			}
			if existing, ok := target[field]; ok && existing != identity {
				return nil, plainError("Claim effect target contains conflicting native identities")
			}
			target[field] = identity
		}
	}
	if _, err := ValidateEffectResource(env, target); err != nil {
		return nil, err
	}
	return target, nil
}

// splitRepository splits owner/name.
func splitRepository(repository string) (string, string) {
	owner, name, _ := strings.Cut(repository, "/")
	return owner, name
}

// encodeURIComponent is JavaScript's encodeURIComponent.
func encodeURIComponent(value string) string {
	escaped := url.QueryEscape(value)
	escaped = strings.ReplaceAll(escaped, "+", "%20")
	for _, keep := range []string{"!", "'", "(", ")", "*"} {
		escaped = strings.ReplaceAll(escaped, url.QueryEscape(keep), keep)
	}
	return escaped
}

// restGet reads one REST object.
func restGet(ctx context.Context, client GitHub, path string) (object, error) {
	var data object
	if _, err := RESTJSON(ctx, client, http.MethodGet, path, nil, &data); err != nil {
		return nil, err
	}
	return data, nil
}

// resolveRepositoryTarget binds a target to its repository's host and native ID.
func resolveRepositoryTarget(ctx context.Context, env map[string]string, client GitHub, resource any) (object, error) {
	target, err := CanonicalResourceTarget(env, resource)
	if err != nil {
		return nil, err
	}
	trusted, err := envAPITrusted(env)
	if err != nil {
		return nil, err
	}
	if !trusted {
		return nil, plainError("Claim effect API endpoint does not match the configured GitHub server")
	}
	if target["host"], err = envServerHost(env); err != nil {
		return nil, err
	}
	repository, _ := target["repository"].(string)
	owner, name := splitRepository(repository)
	data, err := restGet(ctx, client, "/repos/"+encodeURIComponent(owner)+"/"+encodeURIComponent(name))
	if err != nil {
		return nil, err
	}
	if data == nil || data["full_name"] != repository {
		return nil, plainError("Claim effect repository identity mismatch")
	}
	identity, err := nativeDecimalIdentity(data["id"])
	if err != nil {
		return nil, err
	}
	if existing, ok := target["repository_id"]; ok && existing != identity {
		return nil, plainError("Claim effect repository identity changed")
	}
	target["repository_id"] = identity
	return target, nil
}

// resolveParentResourceTarget binds an Issue or Pull Request target to the
// native identity read back as data.
func resolveParentResourceTarget(ctx context.Context, env map[string]string, client GitHub, resource object, data object) (object, error) {
	number, err := nativeDecimalIdentity(resource["number"])
	if err != nil {
		return nil, err
	}
	same, err := sameNativeNumber(data, number)
	if err != nil {
		return nil, err
	}
	if !same {
		return nil, plainError("Claim effect parent identity mismatch")
	}
	kind := resource["kind"]
	repository, _ := resource["repository"].(string)
	if kind == "issue" && jsTruthy(data["pull_request"], true) {
		pull, _ := data["pull_request"].(object)
		if pull == nil || pull["url"] != envAPIBase(env)+"/repos/"+repository+"/pulls/"+number {
			return nil, plainError("Claim Pull Request target cannot be independently resolved")
		}
		owner, name := splitRepository(repository)
		if data, err = restGet(ctx, client, "/repos/"+owner+"/"+name+"/pulls/"+number); err != nil {
			return nil, err
		}
		same, err := sameNativeNumber(data, number)
		if err != nil {
			return nil, err
		}
		if !same {
			return nil, plainError("Claim Pull Request parent identity mismatch")
		}
		kind = "pull_request"
	}
	resourceID, err := nativeDecimalIdentity(data["id"])
	if err != nil {
		return nil, err
	}
	merged := object{}
	for key, value := range resource {
		merged[key] = value
	}
	merged["kind"], merged["resource_id"], merged["number"] = kind, resourceID, number
	target, err := resolveRepositoryTarget(ctx, env, client, merged)
	if err != nil {
		return nil, err
	}
	if kind == "pull_request" {
		if base, ok := data["base"].(object); ok {
			if repo, ok := base["repo"].(object); ok && jsTruthy(base["repo"], true) {
				if repo["full_name"] != target["repository"] {
					return nil, plainError("Claim Pull Request repository identity mismatch")
				}
				identity, err := nativeDecimalIdentity(repo["id"])
				if err != nil {
					return nil, err
				}
				if existing, ok := target["repository_id"]; ok && existing != identity {
					return nil, plainError("Claim Pull Request repository identity changed")
				}
				target["repository_id"] = identity
			}
		}
	}
	return target, nil
}

// GitPushRepository is the owner/name a git push URL targets on the configured
// GitHub server.
func GitPushRepository(env map[string]string, remote string) (string, error) {
	serverURL := env["GITHUB_SERVER_URL"]
	if serverURL == "" {
		serverURL = "https://github.com"
	}
	expected, err := url.Parse(serverURL)
	if err != nil {
		return "", typeError("Invalid URL")
	}
	var hostname, pathname string
	if gitRemoteURLPattern.MatchString(remote) {
		parsed, err := url.Parse(remote)
		if err != nil {
			return "", typeError("Invalid URL")
		}
		hostname, pathname = parsed.Hostname(), parsed.EscapedPath()
		if urlPort(parsed) != urlPort(expected) {
			return "", plainError("Claim git push uses an unapproved server")
		}
	} else {
		match := scpRemotePattern.FindStringSubmatch(remote)
		if match == nil {
			return "", plainError("Claim git push target is not a canonical GitHub remote")
		}
		hostname, pathname = match[1], match[2]
	}
	if !strings.EqualFold(hostname, expected.Hostname()) {
		return "", plainError("Claim git push uses an unapproved server")
	}
	repository := strings.TrimSuffix(strings.TrimLeft(pathname, "/"), ".git")
	if !canonicalRepository.MatchString(repository) {
		return "", plainError("Claim git push repository is invalid")
	}
	return repository, nil
}

// urlPort is WHATWG URL.port: empty for the scheme's default port.
func urlPort(parsed *url.URL) string {
	port := parsed.Port()
	defaults := map[string]string{"http": "80", "https": "443", "ssh": ""}
	if port == defaults[strings.ToLower(parsed.Scheme)] {
		return ""
	}
	return port
}

// withGitEffects is withGitClaimEffects: it authorizes a push to branch of
// repository and binds the branch's file targets to native Git write operations.
func (x *claimExecution) withGitEffects(ctx context.Context, repository, branch string, paths []string, fn func() error) error {
	message := object{"type": "work_queue_git_effect", "claim_handle": x.identity.ClaimHandle, "repo": repository, "branch_name": branch}
	if _, err := x.assertAuthorized(ctx, message, true); err != nil {
		return err
	}
	ref := "refs/heads/" + branch
	unique := []string{}
	for _, path := range paths {
		if !slices.Contains(unique, path) {
			unique = append(unique, path)
		}
	}
	target, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, object{"repository": repository, "ref": ref})
	if err != nil {
		return err
	}
	resources := []object{}
	if len(unique) == 0 {
		resources = append(resources, target)
	}
	for _, path := range unique {
		resource := object{}
		for key, value := range target {
			resource[key] = value
		}
		resource["path"] = path
		resources = append(resources, resource)
	}
	return x.withResourceEffects(ctx, resources, []string{"rest.git.createBlob", "rest.git.createTree", "rest.git.createCommit", "rest.git.createRef", "git.push"}, fn)
}

// authorizeGitPush is assertGitPushAuthorized: every push URL of remote must
// target a repository the Claim may write, on its branch.
func (x *claimExecution) authorizeGitPush(ctx context.Context, remote, cwd, branch string) ([]string, error) {
	if remote == "" {
		remote = "origin"
	}
	direct := gitRemoteURLPattern.MatchString(remote) || strings.Contains(remote, ":")
	if !direct && !gitRemoteAliasPattern.MatchString(remote) {
		return nil, plainError("Claim git remote alias is invalid")
	}
	suffix := make([]byte, 16)
	_, _ = rand.Read(suffix)
	alias := "gh-aw-scope-" + hex.EncodeToString(suffix)
	args := []string{"remote", "get-url", "--push", "--all", "--", remote}
	if direct {
		args = []string{"-c", "remote." + alias + ".url=" + remote, "remote", "-v"}
	}
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = cwd
	output, err := command.Output()
	if err != nil {
		return nil, plainError("Failed to resolve Claim git remote: " + err.Error())
	}
	resolved := string(output)
	if len(resolved) > 8192 {
		return nil, plainError("Claim git remote targets exceed the byte bound")
	}
	urls := []string{}
	if direct {
		for _, line := range strings.Split(resolved, "\n") {
			if strings.HasPrefix(line, alias+"\t") && strings.HasSuffix(line, " (push)") {
				urls = append(urls, strings.TrimSuffix(strings.TrimPrefix(line, alias+"\t"), " (push)"))
			}
		}
	} else {
		for _, line := range strings.Split(strings.TrimSpace(resolved), "\n") {
			if line != "" {
				urls = append(urls, line)
			}
		}
	}
	if len(urls) == 0 || len(urls) > 128 {
		return nil, plainError("Claim git remote targets exceed the count bound")
	}
	repositories := []string{}
	for _, remoteURL := range urls {
		repository, err := GitPushRepository(x.rt.Env, remoteURL)
		if err != nil {
			return nil, err
		}
		if err := x.withGitEffects(ctx, repository, branch, nil, func() error { return nil }); err != nil {
			return nil, err
		}
		repositories = append(repositories, repository)
	}
	return repositories, nil
}
