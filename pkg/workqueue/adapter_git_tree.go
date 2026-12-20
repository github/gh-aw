//go:build !js && !wasm

package workqueue

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
)

var (
	gitTreeWriteOps = []string{"rest.git.createBlob", "rest.git.createTree", "rest.git.createCommit", "rest.git.createRef"}
)

// validateGitTreeAdapter checks a git_tree adapter: a parentless memory snapshot
// or trusted code on an immutable base revision.
func validateGitTreeAdapter(adapter object) error {
	config, _ := adapter["git-tree"].(object)
	if memoryPath, ok := config["orphan-memory-path"]; ok {
		if _, err := protocol.Closed(config, []string{"orphan-memory-path", "branch-prefix"}, nil, "parentless memory adapter", "ledger_invalid"); err != nil {
			return err
		}
		path, _ := memoryPath.(string)
		fieldMap, _ := adapter["field-map"].(object)
		if adapter["mode"] != "script" || !validGitPath(memoryPath) || !strings.HasSuffix(path, ".json") || fieldMap["files"] != "files" || protocol.Has(adapter, "expected") {
			return protocol.PlainError("Parentless memory requires a fixed JSON path and memory script")
		}
	} else {
		if _, err := protocol.Closed(adapter["git-tree"], []string{"base-revision", "branch-prefix"}, []string{"pull-request", "base-branch"}, "trusted code adapter", "ledger_invalid"); err != nil {
			return err
		}
		if revision, ok := config["base-revision"].(string); !ok || !GitRevisionPattern.MatchString(revision) {
			return protocol.PlainError("E001: Trusted code adapter requires an immutable base revision")
		}
	}
	if prefix, ok := config["branch-prefix"].(string); !ok || !GitBranchPattern.MatchString(prefix) || len(prefix) > 128 {
		return protocol.PlainError("E001: Trusted code adapter requires an immutable base revision and fixed branch namespace")
	}
	pull, hasPull := config["pull-request"]
	if _, ok := pull.(bool); hasPull && !ok {
		return protocol.PlainError("Trusted code adapter pull-request must be boolean")
	}
	if pull == true {
		if base, ok := config["base-branch"].(string); !ok || !GitBranchPattern.MatchString(base) || len(base) > 128 {
			return protocol.PlainError("Trusted code adapter pull request requires a fixed base branch")
		}
	}
	allowed := []string{"files"}
	if pull == true {
		allowed = append(allowed, "title", "body")
	}
	fields := adapterDeclarations(adapter)
	if !slices.Contains(fields, "files") || slices.ContainsFunc(fields, func(field string) bool { return !slices.Contains(allowed, field) }) || (pull == true && !slices.Contains(fields, "title")) {
		return protocol.PlainError("Trusted code adapter requires complete declared file and pull request fields")
	}
	return nil
}

// validGitPath is a clean repository-relative path without a .git component.
func validGitPath(value any) bool {
	text, ok := value.(string)
	return ok && text != "" && len(text) <= 1024 && !forbiddenPathPattern.MatchString(text) &&
		!slices.ContainsFunc(strings.Split(text, "/"), func(segment string) bool {
			return segment == "" || segment == "." || segment == ".." || strings.EqualFold(segment, ".git")
		})
}

// gitTreeLeaf is one non-directory entry of a native tree.
type gitTreeLeaf struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	SHA  any    `json:"sha"`
}

// gitTreeLeaves validates a complete recursive tree and returns its leaves.
func gitTreeLeaves(data object, sha string) (map[string]gitTreeLeaf, []string, error) {
	entries, ok := data["tree"].([]any)
	if data == nil || data["sha"] != sha || data["truncated"] != false || !ok || len(entries) > 4096 {
		return nil, nil, protocol.PlainError("Code delivery requires a complete immutable native tree")
	}
	leaves, order := map[string]gitTreeLeaf{}, []string{}
	directories := []string{}
	for _, value := range entries {
		entry, _ := value.(object)
		path, _ := entry["path"].(string)
		entrySHA, _ := entry["sha"].(string)
		if entry == nil || !validGitPath(entry["path"]) || !GitRevisionPattern.MatchString(entrySHA) {
			return nil, nil, protocol.PlainError("Code delivery has a malformed native tree entry")
		}
		kind, _ := entry["type"].(string)
		mode, _ := entry["mode"].(string)
		switch {
		case kind == "tree" && mode == "040000":
			if slices.Contains(directories, path) {
				return nil, nil, protocol.PlainError("Code delivery has duplicate native directories")
			}
			directories = append(directories, path)
		case kind == "blob" && (mode == "100644" || mode == "100755" || mode == "120000") || kind == "commit" && mode == "160000":
			if _, ok := leaves[path]; ok {
				return nil, nil, protocol.PlainError("Code delivery has duplicate native file paths")
			}
			leaves[path] = gitTreeLeaf{Path: path, Mode: mode, Type: kind, SHA: entrySHA}
			order = append(order, path)
		default:
			return nil, nil, protocol.PlainError("Code delivery has unsupported native tree entries")
		}
	}
	parents := []string{}
	for _, name := range order {
		segments := strings.Split(name, "/")
		for length := 1; length < len(segments); length++ {
			parent := strings.Join(segments[:length], "/")
			if !slices.Contains(parents, parent) {
				parents = append(parents, parent)
			}
		}
	}
	slices.Sort(parents)
	slices.Sort(directories)
	if !slices.Equal(parents, directories) {
		return nil, nil, protocol.PlainError("Code delivery tree contains incomplete or undeclared directories")
	}
	return leaves, order, nil
}

// preparedGitFile is one normalized file of a code delivery (content nil: deletion).
type preparedGitFile struct {
	path, mode, kind string
	content          []byte
	deleted          bool
}

// normalizeGitFiles validates a prepared file declaration against the base tree.
func normalizeGitFiles(value any, base map[string]gitTreeLeaf) ([]preparedGitFile, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 || len(items) > 128 {
		return nil, protocol.PlainError("Trusted code adapter requires a bounded nonempty file declaration")
	}
	total := 0
	seen := []string{}
	files := []preparedGitFile{}
	for _, item := range items {
		entry, err := protocol.Closed(item, []string{"path"}, []string{"content", "encoding", "mode", "delete"}, "prepared code file", "ledger_invalid")
		if err != nil {
			return nil, err
		}
		path, _ := entry["path"].(string)
		if !validGitPath(entry["path"]) || slices.Contains(seen, path) {
			return nil, protocol.PlainError("Prepared code has an invalid or duplicate file path")
		}
		seen = append(seen, path)
		if entry["delete"] == true {
			leaf, exists := base[path]
			if protocol.Has(entry, "content") || protocol.Has(entry, "encoding") || protocol.Has(entry, "mode") || !exists {
				return nil, protocol.PlainError("Prepared code deletion requires one existing exact base file")
			}
			files = append(files, preparedGitFile{path: path, mode: leaf.Mode, kind: leaf.Type, deleted: true})
			continue
		}
		content, isText := entry["content"].(string)
		mode := "100644"
		if value := entry["mode"]; value != nil {
			mode, _ = value.(string)
		}
		encoding, hasEncoding := entry["encoding"]
		if protocol.Has(entry, "delete") || !isText || (mode != "100644" && mode != "100755") || (hasEncoding && encoding != "utf-8" && encoding != "base64") {
			return nil, protocol.PlainError("Prepared code requires declared regular file content, encoding and mode")
		}
		bytes := []byte(content)
		if encoding == "base64" {
			decoded, err := base64.StdEncoding.DecodeString(content)
			if err != nil || base64.StdEncoding.EncodeToString(decoded) != content {
				return nil, protocol.PlainError("Prepared binary code requires exact canonical base64")
			}
			bytes = decoded
		}
		total += len(bytes)
		if total > 1024*1024 {
			return nil, protocol.PlainError("Prepared code content exceeds the Claim byte ceiling")
		}
		files = append(files, preparedGitFile{path: path, mode: mode, kind: "blob", content: bytes})
	}
	expected := map[string]bool{}
	for path := range base {
		expected[path] = true
	}
	for _, file := range files {
		if file.deleted {
			delete(expected, file.path)
		} else {
			expected[file.path] = true
		}
	}
	directories := map[string]bool{}
	for name := range expected {
		segments := strings.Split(name, "/")
		for length := 1; length < len(segments); length++ {
			parent := strings.Join(segments[:length], "/")
			if expected[parent] {
				return nil, protocol.PlainError("Prepared code conflicts with an existing file or directory")
			}
			directories[parent] = true
		}
	}
	if len(expected)+len(directories) > 4096 {
		return nil, protocol.PlainError("Prepared code cannot exceed the complete native tree readback bound")
	}
	return files, nil
}

// gitBlobIdentity is the Git object ID of a blob in a repository of revision's hash.
func gitBlobIdentity(content []byte, revision string) string {
	header := fmt.Sprintf("blob %d\x00", len(content))
	if len(revision) == 64 {
		sum := sha256.Sum256(append([]byte(header), content...))
		return hex.EncodeToString(sum[:])
	}
	sum := sha1.Sum(append([]byte(header), content...))
	return hex.EncodeToString(sum[:])
}

// gitShaOf is the immutable revision of a Git Data response, or "".
func gitShaOf(data object) string {
	sha, _ := data["sha"].(string)
	if GitRevisionPattern.MatchString(sha) {
		return sha
	}
	return ""
}

// readGitBase reads the trusted base commit's complete tree.
func (x *claimExecution) readGitBase(ctx context.Context, owner, repo string, revision string) (map[string]gitTreeLeaf, []any, object, error) {
	if revision == "" {
		return map[string]gitTreeLeaf{}, []any{}, object{}, nil
	}
	base, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/commits/"+revision)
	if err != nil {
		return nil, nil, nil, err
	}
	tree, _ := base["tree"].(object)
	treeSHA, _ := tree["sha"].(string)
	if base["sha"] != revision || !GitRevisionPattern.MatchString(treeSHA) {
		return nil, nil, nil, protocol.PlainError("Code adapter base commit does not match its trusted immutable revision")
	}
	original, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/trees/"+treeSHA+"?recursive=1")
	if err != nil {
		return nil, nil, nil, err
	}
	leaves, _, err := gitTreeLeaves(original, treeSHA)
	if err != nil {
		return nil, nil, nil, err
	}
	return leaves, []any{revision}, object{"base_tree": treeSHA}, nil
}

// publishMemoryRoot publishes a verified parentless memory commit and reads its ref back.
func (x *claimExecution) publishMemoryRoot(ctx context.Context, owner, repo, ref, sha, treeSHA string, entry gitTreeLeaf) (object, error) {
	if err := x.verifyMemoryRoot(ctx, owner, repo, sha, treeSHA, entry); err != nil {
		return nil, err
	}
	var created object
	err := x.withBatch(func() error {
		var err error
		if created, err = x.restCall(ctx, []string{"rest", "git", "createRef"}, http.MethodPost, "/repos/{owner}/{repo}/git/refs", object{"owner": owner, "repo": repo, "ref": ref, "sha": sha}); err != nil {
			return err
		}
		actual, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/ref/"+encodeURIComponent(ref[len("refs/"):]))
		if err != nil {
			return err
		}
		createdObject, _ := created["object"].(object)
		actualObject, _ := actual["object"].(object)
		if createdObject["sha"] != sha || actual["ref"] != ref || actualObject["type"] != "commit" || actualObject["sha"] != sha {
			return protocol.PlainError("Memory snapshot ref differs from the verified root commit")
		}
		return nil
	})
	return created, err
}

// verifyMemoryRoot confirms that sha is a parentless commit whose complete tree
// contains only the exact prepared memory file.
func (x *claimExecution) verifyMemoryRoot(ctx context.Context, owner, repo, sha, expectedTreeSHA string, entry gitTreeLeaf) error {
	commit, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/commits/"+sha)
	if err != nil {
		return err
	}
	tree, _ := commit["tree"].(object)
	treeSHA, _ := tree["sha"].(string)
	parents, ok := commit["parents"].([]any)
	if commit["sha"] != sha || !GitRevisionPattern.MatchString(treeSHA) || (expectedTreeSHA != "" && treeSHA != expectedTreeSHA) || !ok || len(parents) != 0 {
		return protocol.PlainError("Memory snapshot is not the expected root commit")
	}
	data, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/trees/"+treeSHA+"?recursive=1")
	if err != nil {
		return err
	}
	leaves, _, err := gitTreeLeaves(data, treeSHA)
	if err != nil {
		return err
	}
	if leaf, ok := leaves[entry.Path]; len(leaves) != 1 || !ok || leaf != entry {
		return protocol.PlainError("Memory snapshot tree differs from the prepared file")
	}
	return nil
}

// recoverMemoryRoot accepts only an existing Claim ref that points to the exact
// prepared snapshot. The caller has already rechecked Claim and resource scope.
func (x *claimExecution) recoverMemoryRoot(ctx context.Context, owner, repo, ref, path string, content []byte) (string, error) {
	actual, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/ref/"+encodeURIComponent(ref[len("refs/"):]))
	if err != nil {
		return "", err
	}
	actualObject, _ := actual["object"].(object)
	sha := gitShaOf(actualObject)
	if actual["ref"] != ref || actualObject["type"] != "commit" || sha == "" {
		return "", protocol.PlainError("Memory snapshot ref differs from the verified root commit")
	}
	entry := gitTreeLeaf{Path: path, Mode: "100644", Type: "blob", SHA: gitBlobIdentity(content, sha)}
	if err := x.verifyMemoryRoot(ctx, owner, repo, sha, "", entry); err != nil {
		return "", err
	}
	verified, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/ref/"+encodeURIComponent(ref[len("refs/"):]))
	if err != nil {
		return "", err
	}
	verifiedObject, _ := verified["object"].(object)
	if verified["ref"] != ref || verifiedObject["type"] != "commit" || verifiedObject["sha"] != sha {
		return "", protocol.PlainError("Memory snapshot ref differs from the verified root commit")
	}
	return sha, nil
}

// executeGitTreeAdapter delivers prepared files as one immutable Claim branch
// (and, when configured, its pull request).
func (x *claimExecution) executeGitTreeAdapter(ctx context.Context, effect claimEffectRequest, staged bool) (object, error) {
	adapterValue, message := effect.Adapter, effect.Message
	adapter, ok := jsonClone(adapterValue).(object)
	if !ok {
		return nil, protocol.QueueError("request_invalid", "Claim adapter must be an object")
	}
	if err := validateGitTreeAdapter(adapter); err != nil {
		return nil, err
	}
	config, _ := adapter["git-tree"].(object)
	repository, _ := adapter["target-repo"].(string)
	owner, repo := splitRepository(repository)
	prefix, _ := config["branch-prefix"].(string)
	branch := prefix + "/claims/" + claimNamespace(x.identity)
	if _, err := x.assertAuthorized(ctx, message, !staged); err != nil {
		return nil, err
	}
	if staged {
		return adapterStagedResult(x.identity.ClaimHandle), nil
	}
	revision, _ := config["base-revision"].(string)
	leaves, parents, baseTree, err := x.readGitBase(ctx, owner, repo, revision)
	if err != nil {
		return nil, err
	}
	files, err := normalizeGitFiles(message["files"], leaves)
	if err != nil {
		return nil, err
	}
	memoryPath, _ := config["orphan-memory-path"].(string)
	if memoryPath != "" && (len(files) != 1 || files[0].path != memoryPath || files[0].mode != "100644") {
		return nil, protocol.PlainError("Memory snapshot requires only the configured file")
	}
	pull := protocol.MemberBool(config, "pull-request")
	if pull {
		title, ok := message["title"].(string)
		body, isBody := message["body"].(string)
		if !ok || title == "" || utf16Length(title) > 256 || (protocol.Has(message, "body") && (!isBody || len(body) > 65536)) {
			return nil, protocol.PlainError("Prepared code pull request requires bounded declared title and body")
		}
	}
	ref := "refs/heads/" + branch
	authority := []object{}
	for _, file := range files {
		target, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, object{"repository": repository, "path": file.path, "ref": ref})
		if err != nil {
			return nil, err
		}
		authority = append(authority, target)
	}
	operations := slices.Clone(gitTreeWriteOps)
	if protocol.MemberBool(config, "pull-request") {
		operations = append(operations, "rest.pulls.create")
	}
	var result object
	err = x.withResourceEffects(ctx, authority, operations, func() error {
		if _, refErr := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/ref/"+encodeURIComponent("heads/"+branch)); refErr == nil {
			if memoryPath == "" {
				return protocol.PlainError("Code adapter cannot overwrite an existing Claim branch")
			}
			commitSHA, err := x.recoverMemoryRoot(ctx, owner, repo, ref, memoryPath, files[0].content)
			if err != nil {
				return err
			}
			x.record(object{"repository": repository, "number": nil, "kind": "git_ref", "expected": object{"ref": ref, "sha": commitSHA}, "outcome": "succeeded", "id": commitSHA})
			x.mark("git_ref", object{"claim_ref": ref, "claim_ref_prefix": config["branch-prefix"]}, func(effect object) bool {
				expected, _ := effect["expected"].(object)
				return effect["repository"] == repository && expected["ref"] == ref && effect["id"] == commitSHA
			})
			result = object{"success": true, "repo": repository, "branch": branch, "commit": commitSHA}
			return nil
		} else if httpStatus(refErr) != http.StatusNotFound {
			return refErr
		}
		tree := []any{}
		for _, file := range files {
			if file.deleted {
				tree = append(tree, object{"path": file.path, "mode": file.mode, "type": file.kind, "sha": nil})
				continue
			}
			blob, err := x.restCall(ctx, []string{"rest", "git", "createBlob"}, http.MethodPost, "/repos/{owner}/{repo}/git/blobs", object{"owner": owner, "repo": repo, "encoding": "base64", "content": base64.StdEncoding.EncodeToString(file.content)})
			if err != nil {
				return err
			}
			if gitShaOf(blob) == "" {
				return protocol.PlainError("Native code blob has no immutable identity")
			}
			identityRevision := revision
			if identityRevision == "" {
				identityRevision = gitShaOf(blob)
			}
			sha := gitBlobIdentity(file.content, identityRevision)
			if blob["sha"] != sha {
				return protocol.PlainError("Native code blob differs from its exact prepared content")
			}
			tree = append(tree, object{"path": file.path, "mode": file.mode, "type": "blob", "sha": sha})
		}
		parameters := object{"owner": owner, "repo": repo, "tree": tree}
		maps.Copy(parameters, baseTree)
		createdTree, err := x.restCall(ctx, []string{"rest", "git", "createTree"}, http.MethodPost, "/repos/{owner}/{repo}/git/trees", parameters)
		if err != nil {
			return err
		}
		treeSHA := gitShaOf(createdTree)
		if treeSHA == "" {
			return protocol.PlainError("Native code tree has no immutable identity")
		}
		commit, err := x.restCall(ctx, []string{"rest", "git", "createCommit"}, http.MethodPost, "/repos/{owner}/{repo}/git/commits", object{"owner": owner, "repo": repo, "tree": treeSHA, "parents": parents, "message": "Apply work " + x.identity.WorkID + " for Claim " + x.identity.ClaimID})
		if err != nil {
			return err
		}
		commitSHA := gitShaOf(commit)
		if commitSHA == "" {
			return protocol.PlainError("Native code commit has no immutable identity")
		}
		var created object
		if memoryPath != "" {
			entry, _ := tree[0].(object)
			entryPath, _ := entry["path"].(string)
			entryMode, _ := entry["mode"].(string)
			entryType, _ := entry["type"].(string)
			if created, err = x.publishMemoryRoot(ctx, owner, repo, ref, commitSHA, treeSHA, gitTreeLeaf{Path: entryPath, Mode: entryMode, Type: entryType, SHA: entry["sha"]}); err != nil {
				return err
			}
		} else if created, err = x.restCall(ctx, []string{"rest", "git", "createRef"}, http.MethodPost, "/repos/{owner}/{repo}/git/refs", object{"owner": owner, "repo": repo, "ref": ref, "sha": commitSHA}); err != nil {
			return err
		}
		createdObject, _ := created["object"].(object)
		if !pull && (memoryPath != "" || (created["ref"] == ref && createdObject["type"] == "commit" && createdObject["sha"] == commitSHA)) {
			x.mark("git_ref", object{"claim_ref": ref, "claim_ref_prefix": config["branch-prefix"]}, func(effect object) bool {
				expected, _ := effect["expected"].(object)
				return effect["repository"] == repository && expected["ref"] == ref && effect["id"] == commitSHA
			})
		}
		result = object{"success": true, "repo": repository, "branch": branch, "commit": commitSHA}
		if protocol.MemberBool(config, "pull-request") {
			body, _ := message["body"].(string)
			data, err := x.restCall(ctx, []string{"rest", "pulls", "create"}, http.MethodPost, "/repos/{owner}/{repo}/pulls", object{"owner": owner, "repo": repo, "head": branch, "base": config["base-branch"], "title": message["title"], "body": body})
			if err != nil {
				return err
			}
			number, ok := protocol.SafeInteger(data["number"])
			if _, isNumber := data["number"].(json.Number); !ok || !isNumber || number < 1 {
				return protocol.PlainError("Native code pull request has no exact resource number")
			}
			id, err := nativeDecimalIdentity(data["id"])
			if err != nil {
				return protocol.PlainError("Code delivery has an invalid native resource identity")
			}
			result["number"], result["id"] = data["number"], id
		}
		return nil
	})
	return result, err
}
