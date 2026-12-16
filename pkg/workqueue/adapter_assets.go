//go:build !js && !wasm

package workqueue

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	branchInvalidRun = regexp.MustCompile(`[^a-zA-Z0-9\-_/.]+`)
	branchDashRun    = regexp.MustCompile(`-+`)
)

// normalizeBranchName is normalize_branch_name.cjs#normalizeBranchName without a salt.
func normalizeBranchName(name string) string {
	if strings.TrimFunc(name, jsWhitespace) == "" {
		return name
	}
	normalized := branchDashRun.ReplaceAllString(branchInvalidRun.ReplaceAllString(name, "-"), "-")
	normalized = strings.Trim(normalized, "-")
	if units := []rune(normalized); utf16Length(normalized) > 128 && len(units) > 128 {
		normalized = string(units[:128])
	}
	return strings.TrimRight(normalized, "-")
}

// assetValidationError is an ERR_VALIDATION asset error.
func assetValidationError(message string) error {
	return codedError("ERR_VALIDATION", "ERR_VALIDATION: "+message)
}

// readGuardedAsset reads a staged asset: a regular single-link file, not a link.
func readGuardedAsset(filename string, maximum int64) ([]byte, error) {
	info, err := os.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, assetValidationError("Asset symlinks are not allowed")
	}
	if !info.Mode().IsRegular() || fileLinkCount(info) != 1 {
		return nil, assetValidationError("Asset must be an isolated regular file")
	}
	file, err := openNoFollow(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, info) || fileLinkCount(opened) != 1 {
		return nil, assetValidationError("Asset file changed while opening")
	}
	if opened.Size() > maximum {
		return nil, assetValidationError(fmt.Sprintf("Asset exceeds maximum allowed size %s KB", jsDivide(maximum, 1024)))
	}
	data := make([]byte, opened.Size())
	if _, err := file.ReadAt(data, 0); err != nil && opened.Size() > 0 {
		return nil, assetValidationError("Asset file changed while reading")
	}
	return data, nil
}

// jsDivide renders a / b as JavaScript prints the quotient.
func jsDivide(a, b int64) string {
	if a%b == 0 {
		return jsNumberString(a / b)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.15f", float64(a)/float64(b)), "0"), ".")
}

// configStrings is a string-array config value.
func configStrings(config object, key string, fallback []string) []string {
	values, ok := config[key].([]any)
	if !jsTruthy(config[key], true) || !ok {
		return fallback
	}
	result := []string{}
	for _, value := range values {
		if text, ok := value.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

// executeUploadAsset publishes one staged asset on the Claim's asset branch.
func (x *claimExecution) executeUploadAsset(ctx context.Context, config object, message object, staged bool) (object, error) {
	handle := x.identity.ClaimHandle
	repository := configString(config, "target-repo")
	if repository == "" {
		repository = x.rt.Getenv("GITHUB_REPOSITORY")
	}
	if !adapterRepository.MatchString(repository) {
		return nil, plainError("Queue asset requires its trusted repository destination")
	}
	owner, repo := splitRepository(repository)
	namespace := ClaimNamespace(x.identity)
	branchBase := configString(config, "branch")
	if branchBase == "" {
		workflow := x.rt.Getenv("GH_AW_WORKFLOW_ID")
		if workflow == "" {
			workflow = "work-queue"
		}
		branchBase = "assets/" + workflow
	}
	branch := normalizeBranchName(branchBase) + "-claims/" + namespace
	allowed := configStrings(config, "allowed-exts", []string{".png", ".jpg", ".jpeg"})
	maximumKB, maximumOK := configNumber(config, "max-size", 10240)
	limit, limitOK := configNumber(config, "max", 10)
	assetsDir := configString(config, "assets-dir")
	if assetsDir == "" {
		assetsDir = "/tmp/gh-aw/safeoutputs/assets"
	}
	root, err := ClaimArtifactPath(assetsDir, handle, x.assignment)
	if err != nil {
		return nil, err
	}
	if value, ok := message["repo"]; ok && value != repository {
		return nil, plainError("Queue asset explicit repository conflicts with its trusted adapter")
	}
	message, err = x.assertAuthorized(ctx, withField(message, "repo", repository), !staged)
	if err != nil {
		return nil, err
	}
	if staged {
		return adapterStagedResult(handle), nil
	}
	if !limitOK || limit < 1 || x.effectOrdinal() > limit {
		return nil, plainError("Queue asset output exceeds its trusted per-Claim maximum")
	}
	source, _ := message["path"].(string)
	if source == "" {
		return nil, plainError("Queue asset requires its original staged source path")
	}
	extension := strings.ToLower(jsExtname(source))
	if !slices.Contains(allowed, extension) {
		return nil, plainError("Queue asset extension is outside the trusted adapter policy")
	}
	filename := filepath.Join(root, sha256Text(source)+extension)
	if err := AssertClaimArtifactFile(filename, root, handle, x.assignment); err != nil {
		return nil, err
	}
	if !maximumOK || maximumKB < 0 {
		return nil, assetValidationError("Invalid asset maximum size")
	}
	content, err := readGuardedAsset(filename, maximumKB*1024)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	if value, ok := message["sha"]; ok && value != digest {
		return nil, plainError("Queue asset staged content differs from its declared digest")
	}
	assetPath := "claims/" + namespace + "/" + digest + extension
	authority, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, object{"repository": repository, "ref": "refs/heads/" + branch, "path": assetPath})
	if err != nil {
		return nil, err
	}
	head := ""
	data, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/ref/"+encodeURIComponent("heads/"+branch))
	if err == nil {
		target, _ := data["object"].(object)
		head, _ = target["sha"].(string)
	} else if HTTPStatus(err) != http.StatusNotFound {
		return nil, err
	} else if !strings.HasPrefix(branch, "assets/") {
		return nil, plainError("Only the approved assets/ namespace can create a new asset branch")
	}
	baseTree := ""
	if head != "" {
		commit, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/git/commits/"+head)
		if err != nil {
			return nil, err
		}
		tree, _ := commit["tree"].(object)
		baseTree, _ = tree["sha"].(string)
	}
	var commitSHA string
	operations := []string{"rest.git.createBlob", "rest.git.createTree", "rest.git.createCommit", "rest.git.updateRef", "rest.git.createRef"}
	err = x.withResourceEffects(ctx, []object{authority}, operations, func() error {
		blob, err := x.restCall(ctx, []string{"rest", "git", "createBlob"}, http.MethodPost, "/repos/{owner}/{repo}/git/blobs", object{"owner": owner, "repo": repo, "content": base64.StdEncoding.EncodeToString(content), "encoding": "base64"})
		if err != nil {
			return err
		}
		treeParameters := object{"owner": owner, "repo": repo, "tree": []any{object{"path": assetPath, "mode": "100644", "type": "blob", "sha": blob["sha"]}}}
		if baseTree != "" {
			treeParameters["base_tree"] = baseTree
		}
		tree, err := x.restCall(ctx, []string{"rest", "git", "createTree"}, http.MethodPost, "/repos/{owner}/{repo}/git/trees", treeParameters)
		if err != nil {
			return err
		}
		parents := []any{}
		if head != "" {
			parents = append(parents, head)
		}
		commit, err := x.restCall(ctx, []string{"rest", "git", "createCommit"}, http.MethodPost, "/repos/{owner}/{repo}/git/commits", object{"owner": owner, "repo": repo, "message": "Publish Claim " + handle + " asset " + digest, "tree": tree["sha"], "parents": parents})
		if err != nil {
			return err
		}
		commitSHA, _ = commit["sha"].(string)
		if head != "" {
			_, err = x.restCall(ctx, []string{"rest", "git", "updateRef"}, http.MethodPatch, "/repos/{owner}/{repo}/git/refs/{ref}", object{"owner": owner, "repo": repo, "ref": "heads/" + branch, "sha": commit["sha"], "force": false})
		} else {
			_, err = x.restCall(ctx, []string{"rest", "git", "createRef"}, http.MethodPost, "/repos/{owner}/{repo}/git/refs", object{"owner": owner, "repo": repo, "ref": "refs/heads/" + branch, "sha": commit["sha"]})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	server := x.rt.Getenv("GITHUB_SERVER_URL")
	if server == "" {
		server = "https://github.com"
	}
	return object{"success": true, "repo": repository, "branch": branch, "path": assetPath, "sha": digest, "commit": commitSHA, "url": server + "/" + repository + "/blob/" + branch + "/" + assetPath + "?raw=true"}, nil
}

// jsExtname is path.extname: the last ".ext" of the base name (not a leading dot).
func jsExtname(path string) string {
	base := path[strings.LastIndex(path, "/")+1:]
	index := strings.LastIndex(base, ".")
	if index <= 0 || strings.Trim(base, ".") == "" && index == len(base)-1 && len(base) <= 2 {
		return ""
	}
	return base[index:]
}
