//go:build !js && !wasm

package workqueue

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"regexp"
)

var coverageReceiptPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// maxCoverageReportBytes bounds a staged coverage report.
const maxCoverageReportBytes = 10 * 1024 * 1024

// readIsolatedFile reads a regular single-link file without following a final link.
func readIsolatedFile(filename string, limit int64, invalid string) ([]byte, error) {
	file, err := openNoFollow(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || fileLinkCount(info) != 1 || info.Size() > limit {
		return nil, plainError(invalid)
	}
	data := make([]byte, info.Size())
	if _, err := file.ReadAt(data, 0); err != nil && info.Size() > 0 {
		return nil, err
	}
	return data, nil
}

// executeCoverage uploads one staged coverage report under the Claim's label.
func (x *claimExecution) executeCoverage(ctx context.Context, effect claimEffectRequest, staged bool) (object, error) {
	config, message := effect.Config, effect.Message
	handle := x.identity.ClaimHandle
	repository := x.rt.Getenv("GITHUB_REPOSITORY")
	if !adapterRepository.MatchString(repository) {
		return nil, plainError("Queue coverage requires its trusted native repository")
	}
	owner, repo := splitRepository(repository)
	ref, hasRef := config["target-ref"].(string)
	revision := x.rt.Getenv("GITHUB_SHA")
	base := configString(config, "coverage-dir")
	if base == "" {
		temp := x.rt.Getenv("RUNNER_TEMP")
		if temp == "" {
			temp = "/tmp"
		}
		base = filepath.Join(temp, "gh-aw", "safeoutputs", "upload-code-coverage")
	}
	root, err := claimArtifactPath(base, handle, x.assignment)
	if err != nil {
		return nil, err
	}
	limit, limitOK := configNumber(config, "max", 1)
	if !hasRef || !nativeRevisionPattern.MatchString(revision) || !trustedRefPattern.MatchString(ref) {
		return nil, plainError("Queue coverage requires a trusted ref and immutable native revision")
	}
	if value, ok := message["repo"]; ok && value != repository {
		return nil, plainError("Queue coverage explicit repository conflicts with its trusted adapter")
	}
	message, err = x.assertAuthorized(ctx, withField(message, "repo", repository), !staged)
	if err != nil {
		return nil, err
	}
	if staged {
		return adapterStagedResult(handle), nil
	}
	if !limitOK || limit < 1 || x.effectOrdinal() > limit {
		return nil, plainError("Queue coverage exceeds its trusted per-Claim maximum")
	}
	file, _ := message["file"].(string)
	language, _ := message["language"].(string)
	label, _ := message["label"].(string)
	if file == "" || filepath.Base(file) != file || file == "." || file == ".." || len(file) > 256 || sarifForbiddenPath.MatchString(file) ||
		language == "" || utf16Length(language) > 128 || label == "" || utf16Length(label) > 128 {
		return nil, plainError("Queue coverage requires declared isolated report metadata")
	}
	target, err := canonicalResourceTarget(x.rt.Env, object{"repository": repository, "ref": ref, "path": file})
	if err != nil {
		return nil, err
	}
	filename := filepath.Join(root, file)
	if err := assertClaimArtifactFile(filename, root, handle, x.assignment); err != nil {
		return nil, err
	}
	content, err := readIsolatedFile(filename, maxCoverageReportBytes, "Queue coverage report is not a bounded isolated regular file")
	if err != nil {
		return nil, err
	}
	resolved, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/commits/"+encodeURIComponent(ref))
	if err != nil {
		return nil, err
	}
	if resolved["sha"] != revision {
		return nil, plainError("Trusted coverage target differs from the immutable worker revision")
	}
	sum := sha256.Sum256(content)
	digest := hex.EncodeToString(sum[:])
	claimLabel := label + "/claim/" + claimNamespace(x.identity)
	authority, err := resolveRepositoryTarget(ctx, x.rt.Env, x.client, target)
	if err != nil {
		return nil, err
	}
	encoded, err := gzipBase64(content)
	if err != nil {
		return nil, err
	}
	var data object
	err = x.withResourceEffects(ctx, []object{authority}, []string{"request:PUT /repos/{owner}/{repo}/code-coverage/report"}, func() error {
		var err error
		data, err = x.restCall(ctx, []string{"request"}, http.MethodPut, "/repos/{owner}/{repo}/code-coverage/report", object{"owner": owner, "repo": repo, "commit_oid": revision, "ref": ref, "language_name": language, "label": claimLabel, "coverage_report": encoded})
		return err
	})
	if err != nil {
		return nil, err
	}
	id, _ := data["id"].(string)
	if !coverageReceiptPattern.MatchString(id) {
		return nil, plainError("Queue coverage has no exact service upload receipt")
	}
	status, err := restGet(ctx, x.client, "/repos/"+owner+"/"+repo+"/code-coverage/reports/"+encodeURIComponent(id))
	if err != nil {
		return nil, err
	}
	errorsList, _ := status["errors"].([]any)
	if status["processing_status"] == "pending" || status["processing_status"] == "processing" {
		x.mark("code_coverage", object{"status": "unverified"}, nil)
	} else if status["processing_status"] != "succeeded" || len(errorsList) > 0 {
		return nil, plainError("Queue coverage report " + id + " failed processing")
	}
	return object{"success": true, "report_id": id, "repo": repository, "ref": ref, "commit_sha": revision, "sha256": digest}, nil
}
