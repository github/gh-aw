package workqueue

import (
	"crypto/sha256"
	"encoding/hex"
	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	coverageTestConfig  = `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage"}`
	coverageTestMessage = `{"type":"upload_code_coverage","file":"lcov.info","language":"go","label":"unit"}`
	coverageTestReport  = "TN:\nSF:a.go\nend_of_record\n"
)

// coverageTestRequest is the effect with %DIR% bound to the rig directory.
func coverageTestRequest(t *testing.T, rig *nativeEffectRig, config, message string) claimEffectRequest {
	t.Helper()
	return claimEffectRequest{Config: nativeEffectJSON(t, strings.ReplaceAll(config, "%DIR%", filepath.ToSlash(rig.dir))), Message: nativeEffectJSON(t, message)}
}

// coverageTestReportPath is the Claim-namespaced report path under the rig's coverage dir.
func coverageTestReportPath(rig *nativeEffectRig, file string) string {
	return "coverage/claims/" + rig.namespace + "/" + file
}

func TestAdapterCoverageUploadsReport(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	rig.writeFile(t, coverageTestReportPath(rig, "lcov.info"), coverageTestReport)
	rig.overrides["GET /repos/owner/repo/code-coverage/reports/report-1"] = func(apiRequest) (int, any) {
		return http.StatusOK, map[string]any{"processing_status": "succeeded"}
	}
	result, err := rig.x.executeCoverage(t.Context(), coverageTestRequest(t, rig, coverageTestConfig, coverageTestMessage), false)
	require.NoError(t, err)
	sum := sha256.Sum256([]byte(coverageTestReport))
	revision := strings.Repeat("c", 40)
	assert.Equal(t, object{"success": true, "report_id": "report-1", "repo": scenarioRepository, "ref": "refs/heads/main", "commit_sha": revision, "sha256": hex.EncodeToString(sum[:])}, result)

	writes := rig.writes()
	require.Len(t, writes, 1)
	assert.Equal(t, http.MethodPut, writes[0].Method)
	assert.Equal(t, "/repos/owner/repo/code-coverage/report", writes[0].Route)
	params, ok := writes[0].Params.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, revision, params["commit_oid"])
	assert.Equal(t, "refs/heads/main", params["ref"])
	assert.Equal(t, "go", params["language_name"])
	assert.Equal(t, "unit/claim/"+rig.namespace, params["label"], "the label is namespaced by the Claim")
	assert.Equal(t, map[string]any{"gunzipped": coverageTestReport}, params["coverage_report"], "the report is uploaded gzip+base64")

	records := rig.x.effectRecords()
	require.Len(t, records, 1)
	assert.Equal(t, "code_coverage", records[0]["kind"])
	assert.Equal(t, "succeeded", records[0]["outcome"])
	assert.NotContains(t, records[0], "status", "a succeeded report is verified")
}

func TestAdapterCoverageDefaultDirectoryAndProcessing(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	// Without coverage-dir the report is read under RUNNER_TEMP; the fake
	// answers "processing", which marks the effect unverified.
	rig.writeFile(t, "runner/gh-aw/safeoutputs/upload-code-coverage/claims/"+rig.namespace+"/cover.out", "mode: set\n")
	result, err := rig.x.executeCoverage(t.Context(), coverageTestRequest(t, rig, `{"target-ref":"refs/heads/main"}`, `{"type":"upload_code_coverage","file":"cover.out","language":"go","label":"unit"}`), false)
	require.NoError(t, err)
	assert.Equal(t, "report-1", result["report_id"])
	records := rig.x.effectRecords()
	require.Len(t, records, 1)
	assert.Equal(t, "unverified", records[0]["status"])
}

func TestAdapterCoverageStaged(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	// A staged preview returns before the limit, metadata and file checks.
	result, err := rig.x.executeCoverage(t.Context(), coverageTestRequest(t, rig, `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage","max":"x"}`, `{"type":"upload_code_coverage","file":"missing.info"}`), true)
	require.NoError(t, err)
	assert.Equal(t, object{"success": true, "staged": true, "claim_handle": rig.handle}, result)
	assert.Empty(t, rig.writes())
}

func TestAdapterCoverageErrors(t *testing.T) {
	t.Parallel()
	const (
		trusted  = "Queue coverage requires a trusted ref and immutable native revision"
		maximum  = "Queue coverage exceeds its trusted per-Claim maximum"
		metadata = "Queue coverage requires declared isolated report metadata"
		bounded  = "Queue coverage report is not a bounded isolated regular file"
	)
	metadataMessage := func(file, language, label string) string {
		return `{"type":"upload_code_coverage","file":"` + file + `","language":"` + language + `","label":"` + label + `"}`
	}
	tests := []struct {
		name    string
		env     map[string]string
		config  string
		message string
		ordinal int64
		// prepare stages the report; nil writes the regular lcov.info.
		prepare func(t *testing.T, rig *nativeEffectRig)
		serve   func(rig *nativeEffectRig)
		want    string
		code    string
		writes  int
	}{
		{name: "invalid repository", env: map[string]string{"GITHUB_REPOSITORY": "owner"}, want: "Queue coverage requires its trusted native repository"},
		{name: "missing target ref", config: `{"coverage-dir":"%DIR%/coverage"}`, want: trusted},
		{name: "untrusted ref", config: `{"target-ref":"main","coverage-dir":"%DIR%/coverage"}`, want: trusted},
		{name: "mutable revision", env: map[string]string{"GITHUB_SHA": "HEAD"}, want: trusted},
		{name: "explicit repository conflict", message: `{"type":"upload_code_coverage","file":"lcov.info","language":"go","label":"unit","repo":"other/repo"}`, want: "Queue coverage explicit repository conflicts with its trusted adapter"},
		{name: "non-decimal max", config: `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage","max":"one"}`, want: maximum},
		{name: "negative max", config: `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage","max":"-1"}`, want: maximum},
		{name: "ordinal beyond default max", ordinal: 2, want: maximum},
		{name: "nested file", message: metadataMessage("dir/lcov.info", "go", "unit"), want: metadata},
		{name: "parent file", message: metadataMessage("..", "go", "unit"), want: metadata},
		{name: "control character file", message: metadataMessage(`a\u0001.info`, "go", "unit"), want: metadata},
		{name: "file name too long", message: metadataMessage(strings.Repeat("f", 257), "go", "unit"), want: metadata},
		{name: "missing language", message: metadataMessage("lcov.info", "", "unit"), want: metadata},
		{name: "language too long", message: metadataMessage("lcov.info", strings.Repeat("g", 129), "unit"), want: metadata},
		{name: "missing label", message: metadataMessage("lcov.info", "go", ""), want: metadata},
		{name: "label too long", message: metadataMessage("lcov.info", "go", strings.Repeat("l", 129)), want: metadata},
		{name: "missing report", prepare: func(t *testing.T, rig *nativeEffectRig) {
			require.NoError(t, os.MkdirAll(filepath.Join(rig.dir, filepath.FromSlash(coverageTestReportPath(rig, ""))), 0o755))
		}, code: "ENOENT"},
		{name: "symlinked report", prepare: func(t *testing.T, rig *nativeEffectRig) {
			target := rig.writeFile(t, coverageTestReportPath(rig, "real.info"), coverageTestReport)
			require.NoError(t, os.Symlink(target, filepath.Join(filepath.Dir(target), "lcov.info")))
		}, code: "claim_scope_invalid", want: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: artifact file redirects or escapes its original Claim namespace"},
		{name: "directory report", prepare: func(t *testing.T, rig *nativeEffectRig) {
			require.NoError(t, os.MkdirAll(filepath.Join(rig.dir, filepath.FromSlash(coverageTestReportPath(rig, "lcov.info"))), 0o755))
		}, want: bounded},
		{name: "hard-linked report", prepare: func(t *testing.T, rig *nativeEffectRig) {
			path := rig.writeFile(t, coverageTestReportPath(rig, "lcov.info"), coverageTestReport)
			require.NoError(t, os.Link(path, filepath.Join(rig.dir, "elsewhere.info")))
		}, want: bounded},
		{name: "oversized report", prepare: func(t *testing.T, rig *nativeEffectRig) {
			path := rig.writeFile(t, coverageTestReportPath(rig, "lcov.info"), "")
			require.NoError(t, os.Truncate(path, maxCoverageReportBytes+1))
		}, want: bounded},
		{name: "ref moved", env: map[string]string{"GITHUB_SHA": strings.Repeat("d", 40)}, want: "Trusted coverage target differs from the immutable worker revision"},
		{name: "upload without receipt", serve: func(rig *nativeEffectRig) {
			rig.overrides["PUT /repos/owner/repo/code-coverage/report"] = func(apiRequest) (int, any) { return http.StatusCreated, map[string]any{"id": "not a receipt"} }
		}, want: "Queue coverage has no exact service upload receipt", writes: 1},
		{name: "processing failed", serve: func(rig *nativeEffectRig) {
			rig.overrides["GET /repos/owner/repo/code-coverage/reports/report-1"] = func(apiRequest) (int, any) {
				return http.StatusOK, map[string]any{"processing_status": "failed"}
			}
		}, want: "Queue coverage report report-1 failed processing", writes: 1},
		{name: "processing errors", serve: func(rig *nativeEffectRig) {
			rig.overrides["GET /repos/owner/repo/code-coverage/reports/report-1"] = func(apiRequest) (int, any) {
				return http.StatusOK, map[string]any{"processing_status": "succeeded", "errors": []any{"parse"}}
			}
		}, want: "Queue coverage report report-1 failed processing", writes: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rig := newNativeEffectRig(t, tt.env)
			if tt.prepare != nil {
				tt.prepare(t, rig)
			} else {
				rig.writeFile(t, coverageTestReportPath(rig, "lcov.info"), coverageTestReport)
			}
			if tt.serve != nil {
				tt.serve(rig)
			}
			rig.x.ordinal = tt.ordinal
			config, message := tt.config, tt.message
			if config == "" {
				config = coverageTestConfig
			}
			if message == "" {
				message = coverageTestMessage
			}
			_, err := rig.x.executeCoverage(t.Context(), coverageTestRequest(t, rig, config, message), false)
			switch {
			case tt.code == "":
				nativeEffectMessageError(t, err, tt.want)
			case tt.want == "":
				require.Error(t, err)
				assert.Equal(t, tt.code, protocol.ErrorCode(err), "error: %v", err)
			default:
				require.EqualError(t, err, tt.want)
				assert.Equal(t, tt.code, protocol.ErrorCode(err))
			}
			assert.Len(t, rig.writes(), tt.writes)
		})
	}
}
