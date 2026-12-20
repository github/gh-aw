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

// assetsTestConfig stores staged assets under the rig directory.
const assetsTestConfig = `{"assets-dir":"%DIR%/assets"}`

// assetsTestRequest is the upload of source with %DIR% bound to the rig directory.
func assetsTestRequest(t *testing.T, rig *nativeEffectRig, config, message string) claimEffectRequest {
	t.Helper()
	return claimEffectRequest{Config: nativeEffectJSON(t, strings.ReplaceAll(config, "%DIR%", filepath.ToSlash(rig.dir))), Message: nativeEffectJSON(t, message)}
}

// assetsTestStage writes the staged file of source (named by its digest and
// lower-cased extension) and returns its path.
func assetsTestStage(t *testing.T, rig *nativeEffectRig, source, extension, content string) string {
	t.Helper()
	return rig.writeFile(t, "assets/claims/"+rig.namespace+"/"+protocol.Sha256Text(source)+extension, content)
}

// assetsTestTree is the fake's tree of commit as path → blob content.
func assetsTestTree(rig *nativeEffectRig, commit string) map[string]string {
	files := map[string]string{}
	for _, entry := range rig.fake.trees[rig.fake.commits[commit].tree].entries {
		files[entry.Path] = rig.fake.blobs[entry.SHA]
	}
	return files
}

func assetsTestDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func TestAdapterAssetsPublishesOnNewAndExistingBranch(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, map[string]string{"GH_AW_WORKFLOW_ID": "scenario"})
	branch := "assets/scenario-claims/" + rig.namespace
	first, second := "PNGDATA", "JPEGDATA"
	assetsTestStage(t, rig, "/tmp/chart.png", ".png", first)
	assetsTestStage(t, rig, "/tmp/Photo.JPG", ".jpg", second)

	result, err := rig.x.executeUploadAsset(t.Context(), assetsTestRequest(t, rig, assetsTestConfig, `{"type":"upload_asset","path":"/tmp/chart.png"}`), false)
	require.NoError(t, err)
	firstPath := "claims/" + rig.namespace + "/" + assetsTestDigest(first) + ".png"
	firstCommit := rig.fake.refs["heads/"+branch]
	require.NotEmpty(t, firstCommit, "the asset branch is created")
	assert.Equal(t, object{
		"success": true, "repo": scenarioRepository, "branch": branch, "path": firstPath, "sha": assetsTestDigest(first), "commit": firstCommit,
		"url": "https://github.com/" + scenarioRepository + "/blob/" + branch + "/" + firstPath + "?raw=true",
	}, result)
	assert.Equal(t, map[string]string{firstPath: first}, assetsTestTree(rig, firstCommit))
	assert.Empty(t, rig.fake.commits[firstCommit].parents, "a new branch starts with a root commit")
	assert.Equal(t, "Publish Claim "+rig.handle+" asset "+assetsTestDigest(first), rig.fake.commits[firstCommit].message)

	// The second asset (upper-case extension) extends the existing branch with
	// a non-forced ref update on top of its head.
	refPath := "/repos/owner/repo/git/refs/" + encodeURIComponent("heads/"+branch)
	rig.overrides["PATCH "+refPath] = func(request apiRequest) (int, any) {
		body := request.Body.(object)
		rig.fake.refs["heads/"+branch] = body["sha"].(string)
		return http.StatusOK, map[string]any{"ref": "refs/heads/" + branch, "object": map[string]any{"sha": body["sha"]}}
	}
	rig.x.ordinal = 2
	result, err = rig.x.executeUploadAsset(t.Context(), assetsTestRequest(t, rig, assetsTestConfig, `{"type":"upload_asset","path":"/tmp/Photo.JPG","sha":"`+assetsTestDigest(second)+`"}`), false)
	require.NoError(t, err)
	secondPath := "claims/" + rig.namespace + "/" + assetsTestDigest(second) + ".jpg"
	secondCommit, _ := result["commit"].(string)
	assert.Equal(t, secondPath, result["path"])
	assert.Equal(t, secondCommit, rig.fake.refs["heads/"+branch])
	assert.Equal(t, []string{firstCommit}, rig.fake.commits[secondCommit].parents)
	assert.Equal(t, map[string]string{firstPath: first, secondPath: second}, assetsTestTree(rig, secondCommit), "the new tree is based on the head's tree")
	writes := rig.writes()
	require.Len(t, writes, 1)
	assert.Equal(t, fakeWrite{Method: http.MethodPatch, Route: refPath, Params: object{"sha": secondCommit, "force": false}}, writes[0])
}

func TestAdapterAssetsConfiguredBranchAndExtensions(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	assetsTestStage(t, rig, "/tmp/anim.gif", ".gif", "GIF89a")
	config := `{"assets-dir":"%DIR%/assets","branch":"assets/My Branch!!","allowed-exts":[".gif",1],"max-size":"1","max":"3","target-repo":"owner/repo"}`
	result, err := rig.x.executeUploadAsset(t.Context(), assetsTestRequest(t, rig, config, `{"type":"upload_asset","path":"/tmp/anim.gif"}`), false)
	require.NoError(t, err)
	assert.Equal(t, "assets/My-Branch-claims/"+rig.namespace, result["branch"], "the branch name is normalized")
	assert.Equal(t, "claims/"+rig.namespace+"/"+assetsTestDigest("GIF89a")+".gif", result["path"])
}

func TestAdapterAssetsStaged(t *testing.T) {
	t.Parallel()
	rig := newNativeEffectRig(t, nil)
	// A staged preview returns before the limit, extension and file checks.
	result, err := rig.x.executeUploadAsset(t.Context(), assetsTestRequest(t, rig, `{"assets-dir":"%DIR%/assets","max":"x"}`, `{"type":"upload_asset","path":"/tmp/missing.exe"}`), true)
	require.NoError(t, err)
	assert.Equal(t, object{"success": true, "staged": true, "claim_handle": rig.handle}, result)
	assert.Empty(t, rig.writes())
	assert.Empty(t, rig.fake.refs["heads/assets/work-queue-claims/"+rig.namespace])
}

func TestAdapterAssetsErrors(t *testing.T) {
	t.Parallel()
	const (
		maximum = "Queue asset output exceeds its trusted per-Claim maximum"
		source  = "/tmp/chart.png"
		message = `{"type":"upload_asset","path":"/tmp/chart.png"}`
	)
	tests := []struct {
		name    string
		config  string
		message string
		ordinal int64
		// prepare stages the asset; nil stages a 7-byte PNG for source.
		prepare func(t *testing.T, rig *nativeEffectRig)
		serve   func(rig *nativeEffectRig)
		want    string
		code    string
		status  int
	}{
		{name: "invalid target repository", config: `{"assets-dir":"%DIR%/assets","target-repo":"a/b/c"}`, want: "Queue asset requires its trusted repository destination"},
		{name: "explicit repository conflict", message: `{"type":"upload_asset","path":"/tmp/chart.png","repo":"other/repo"}`, want: "Queue asset explicit repository conflicts with its trusted adapter"},
		{name: "non-decimal max", config: `{"assets-dir":"%DIR%/assets","max":"ten"}`, want: maximum},
		{name: "zero max string", config: `{"assets-dir":"%DIR%/assets","max":"0"}`, want: maximum},
		{name: "ordinal beyond default max", ordinal: 11, want: maximum},
		{name: "missing source path", message: `{"type":"upload_asset"}`, want: "Queue asset requires its original staged source path"},
		{name: "extension outside default policy", message: `{"type":"upload_asset","path":"/tmp/chart.gif"}`, want: "Queue asset extension is outside the trusted adapter policy"},
		{name: "extensionless source", message: `{"type":"upload_asset","path":"/tmp/.png"}`, want: "Queue asset extension is outside the trusted adapter policy"},
		{name: "extension outside configured policy", config: `{"assets-dir":"%DIR%/assets","allowed-exts":[".svg"]}`, want: "Queue asset extension is outside the trusted adapter policy"},
		{name: "missing staged file", prepare: func(t *testing.T, rig *nativeEffectRig) {
			require.NoError(t, os.MkdirAll(filepath.Join(rig.dir, "assets", "claims", rig.namespace), 0o755))
		}, code: "ENOENT"},
		{name: "symlinked staged file", prepare: func(t *testing.T, rig *nativeEffectRig) {
			target := rig.writeFile(t, "assets/claims/"+rig.namespace+"/other.png", "PNGDATA")
			require.NoError(t, os.Symlink(target, filepath.Join(filepath.Dir(target), protocol.Sha256Text(source)+".png")))
		}, code: "claim_scope_invalid", want: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: artifact file redirects or escapes its original Claim namespace"},
		{name: "non-decimal max size", config: `{"assets-dir":"%DIR%/assets","max-size":"big"}`, code: "ERR_VALIDATION", want: "ERR_VALIDATION: Invalid asset maximum size"},
		{name: "negative max size", config: `{"assets-dir":"%DIR%/assets","max-size":-1}`, code: "ERR_VALIDATION", want: "ERR_VALIDATION: Invalid asset maximum size"},
		{name: "asset above max size", config: `{"assets-dir":"%DIR%/assets","max-size":1}`, prepare: func(t *testing.T, rig *nativeEffectRig) {
			assetsTestStage(t, rig, source, ".png", strings.Repeat("p", 1025))
		}, code: "ERR_VALIDATION", want: "ERR_VALIDATION: Asset exceeds maximum allowed size 1 KB"},
		{name: "hard-linked staged file", prepare: func(t *testing.T, rig *nativeEffectRig) {
			path := assetsTestStage(t, rig, source, ".png", "PNGDATA")
			require.NoError(t, os.Link(path, filepath.Join(rig.dir, "elsewhere.png")))
		}, code: "ERR_VALIDATION", want: "ERR_VALIDATION: Asset must be an isolated regular file"},
		{name: "directory staged file", prepare: func(t *testing.T, rig *nativeEffectRig) {
			require.NoError(t, os.MkdirAll(filepath.Join(rig.dir, "assets", "claims", rig.namespace, protocol.Sha256Text(source)+".png"), 0o755))
		}, code: "ERR_VALIDATION", want: "ERR_VALIDATION: Asset must be an isolated regular file"},
		{name: "declared digest differs", message: `{"type":"upload_asset","path":"/tmp/chart.png","sha":"` + strings.Repeat("0", 64) + `"}`, want: "Queue asset staged content differs from its declared digest"},
		{name: "new branch outside assets namespace", config: `{"assets-dir":"%DIR%/assets","branch":"uploads"}`, want: "Only the approved assets/ namespace can create a new asset branch"},
		{name: "branch lookup failure", serve: func(rig *nativeEffectRig) {
			rig.overrides["GET /repos/owner/repo/git/ref/"+encodeURIComponent("heads/assets/work-queue-claims/"+rig.namespace)] = func(apiRequest) (int, any) {
				return http.StatusInternalServerError, map[string]any{"message": "boom"}
			}
		}, status: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rig := newNativeEffectRig(t, nil)
			if tt.prepare != nil {
				tt.prepare(t, rig)
			} else {
				assetsTestStage(t, rig, source, ".png", "PNGDATA")
			}
			if tt.serve != nil {
				tt.serve(rig)
			}
			rig.x.ordinal = tt.ordinal
			config, text := tt.config, tt.message
			if config == "" {
				config = assetsTestConfig
			}
			if text == "" {
				text = message
			}
			_, err := rig.x.executeUploadAsset(t.Context(), assetsTestRequest(t, rig, config, text), false)
			switch {
			case tt.status != 0:
				require.Error(t, err)
				assert.Equal(t, tt.status, httpStatus(err))
			case tt.code == "":
				nativeEffectMessageError(t, err, tt.want)
			case tt.want == "":
				require.Error(t, err)
				assert.Equal(t, tt.code, protocol.ErrorCode(err), "error: %v", err)
			default:
				require.EqualError(t, err, tt.want)
				assert.Equal(t, tt.code, protocol.ErrorCode(err))
			}
			assert.Empty(t, rig.writes())
			assert.Empty(t, rig.x.effectRecords(), "a refused asset performs no effect")
		})
	}
}

func TestAdapterAssetsPathExtension(t *testing.T) {
	t.Parallel()
	tests := []struct{ path, want string }{
		{"chart.png", ".png"},
		{"/tmp/dir/chart.PNG", ".PNG"},
		{"archive.tar.gz", ".gz"},
		{"dir.d/file", ""},
		{"noext", ""},
		{".png", ""},
		{"/tmp/.hidden", ""},
		{"..", ""},
		{".", ""},
		{"name.", "."},
		{"...", "."},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, pathExtension(tt.path))
		})
	}
}
