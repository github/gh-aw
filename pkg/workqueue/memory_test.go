package workqueue

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// memoryTestGitHub serves canned GET responses by path; unknown paths are 404
// and paths in statuses answer with that status.
type memoryTestGitHub struct {
	responses map[string]any
	statuses  map[string]int
	requested []string
}

func (g *memoryTestGitHub) Do(_ context.Context, request apiRequest) (apiResponse, error) {
	g.requested = append(g.requested, request.Path)
	if status, ok := g.statuses[request.Path]; ok {
		return apiResponse{}, newHTTPError(request, status, http.Header{}, []byte(`{"message":"failure"}`))
	}
	value, ok := g.responses[request.Path]
	if !ok {
		return apiResponse{}, newHTTPError(request, http.StatusNotFound, http.Header{}, []byte(`{"message":"Not Found"}`))
	}
	data, err := json.Marshal(value)
	if err != nil {
		return apiResponse{}, err
	}
	return apiResponse{Status: http.StatusOK, Headers: http.Header{}, Body: data}, nil
}

const memoryTestBase = "/repos/owner/repo"

func newMemoryTestGitHub() *memoryTestGitHub {
	return &memoryTestGitHub{
		responses: map[string]any{memoryTestBase: map[string]any{"full_name": "owner/repo", "id": 7}},
		statuses:  map[string]int{},
	}
}

// commit stores a commit whose tree holds files and returns its sha.
func (g *memoryTestGitHub) commit(name string, files map[string]string) string {
	entries := []any{}
	for path, content := range files {
		blob := memoryTestSHA("blob", content)
		g.responses[memoryTestBase+"/git/blobs/"+blob] = map[string]any{"sha": blob, "encoding": "base64", "size": len(content), "content": base64.StdEncoding.EncodeToString([]byte(content))}
		entries = append(entries, map[string]any{"path": path, "mode": "100644", "type": "blob", "sha": blob, "size": len(content)})
	}
	tree := memoryTestID("tree-" + name)
	commit := memoryTestID("commit-" + name)
	g.responses[memoryTestBase+"/git/trees/"+tree+"?recursive=1"] = map[string]any{"sha": tree, "truncated": false, "tree": entries}
	g.responses[memoryTestBase+"/git/commits/"+commit] = map[string]any{"sha": commit, "tree": map[string]any{"sha": tree}}
	return commit
}

func memoryTestSHA(kind, content string) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("%s %d\x00%s", kind, len(content), content)))
	return hex.EncodeToString(sum[:])
}

func memoryTestID(seed string) string {
	sum := sha1.Sum([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func memoryTestOptions() memoryRestoreOptions {
	return memoryRestoreOptions{Repository: "owner/repo", RepositoryID: "7", LegacyRef: "heads/memory/legacy", SnapshotPrefix: "heads/memory/claims/", File: "memory/state.json"}
}

func TestMemoryRestoreLegacyRef(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		refPresent bool
		refStatus  int
		wantLegacy string
		message    string
	}{
		{name: "ref present", refPresent: true, wantLegacy: "ref"},
		{name: "ref missing falls back to base", wantLegacy: "base"},
		{name: "ref read failure", refStatus: http.StatusInternalServerError, message: "failure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newMemoryTestGitHub()
			commits := map[string]string{
				"ref":  g.commit("ref", map[string]string{"notes.json": `{"from":"ref"}`, "README.md": "ignored"}),
				"base": g.commit("base", map[string]string{"log.jsonl": "{\"from\":\"base\"}\n\n"}),
			}
			options := memoryTestOptions()
			options.LegacyBase = commits["base"]
			refPath := memoryTestBase + "/git/ref/" + options.LegacyRef
			if tc.refPresent {
				g.responses[refPath] = map[string]any{"ref": "refs/" + options.LegacyRef, "object": map[string]any{"type": "commit", "sha": commits["ref"]}}
			}
			if tc.refStatus != 0 {
				g.statuses[refPath] = tc.refStatus
			}
			g.responses[memoryTestBase+"/git/matching-refs/"+options.SnapshotPrefix+"?per_page=100"] = []any{}
			history, err := restoreMemory(t.Context(), g, options)
			if tc.message != "" {
				require.ErrorContains(t, err, tc.message)
				return
			}
			require.NoError(t, err)
			legacy := history["legacy"].(map[string]any)
			require.Equal(t, "refs/"+options.LegacyRef, legacy["ref"])
			require.Equal(t, commits[tc.wantLegacy], legacy["commit"])
			files := legacy["files"].([]any)
			require.Len(t, files, 1, "only .json/.jsonl blobs are restored")
			if tc.wantLegacy == "ref" {
				require.Equal(t, "notes.json", files[0].(map[string]any)["path"])
			} else {
				require.Equal(t, "log.jsonl", files[0].(map[string]any)["path"])
			}
			require.Empty(t, history["snapshots"])
		})
	}
}

func TestMemoryRestoreForeignLegacyRef(t *testing.T) {
	t.Parallel()
	g := newMemoryTestGitHub()
	options := memoryTestOptions()
	g.responses[memoryTestBase+"/git/ref/"+options.LegacyRef] = map[string]any{"ref": "refs/heads/other", "object": map[string]any{"type": "commit", "sha": g.commit("x", nil)}}
	_, err := restoreMemory(t.Context(), g, options)
	require.ErrorContains(t, err, "Legacy memory history has a foreign native ref")
}

func TestMemoryRestoreRepositoryIdentity(t *testing.T) {
	t.Parallel()
	g := newMemoryTestGitHub()
	options := memoryTestOptions()
	options.RepositoryID = "8"
	_, err := restoreMemory(t.Context(), g, options)
	require.ErrorContains(t, err, "Memory history repository identity differs")
}

func TestMemoryRestoreSnapshotPrefix(t *testing.T) {
	t.Parallel()
	suffixA, suffixB := strings.Repeat("a", 64), strings.Repeat("b", 64)
	cases := []struct {
		name    string
		refs    func(prefix string) []string
		want    []string
		message string
	}{
		{name: "refs under prefix sorted", refs: func(prefix string) []string { return []string{prefix + suffixB, prefix + suffixA} }, want: []string{suffixA, suffixB}},
		{name: "foreign prefix", refs: func(string) []string { return []string{"refs/heads/elsewhere/" + suffixA} }, message: "foreign, duplicated or malformed Claim snapshot ref"},
		{name: "malformed suffix", refs: func(prefix string) []string { return []string{prefix + "short"} }, message: "foreign, duplicated or malformed Claim snapshot ref"},
		{name: "duplicate ref", refs: func(prefix string) []string { return []string{prefix + suffixA, prefix + suffixA} }, message: "foreign, duplicated or malformed Claim snapshot ref"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newMemoryTestGitHub()
			options := memoryTestOptions()
			options.LegacyBase = g.commit("base", nil)
			snapshot := g.commit("snapshot", map[string]string{options.File: `{"count":1}`})
			refs := []any{}
			for _, name := range tc.refs("refs/" + options.SnapshotPrefix) {
				refs = append(refs, map[string]any{"ref": name, "object": map[string]any{"type": "commit", "sha": snapshot}})
			}
			g.responses[memoryTestBase+"/git/matching-refs/"+options.SnapshotPrefix+"?per_page=100"] = refs
			history, err := restoreMemory(t.Context(), g, options)
			if tc.message != "" {
				require.ErrorContains(t, err, tc.message)
				return
			}
			require.NoError(t, err)
			snapshots := history["snapshots"].([]any)
			require.Len(t, snapshots, len(tc.want))
			for index, suffix := range tc.want {
				record := snapshots[index].(map[string]any)
				require.Equal(t, "refs/"+options.SnapshotPrefix+suffix, record["ref"])
				require.Equal(t, snapshot, record["commit"])
				require.Equal(t, object{"count": json.Number("1")}, record["memory"])
			}
		})
	}
}

func TestMemoryRestoreSnapshotWithoutFile(t *testing.T) {
	t.Parallel()
	g := newMemoryTestGitHub()
	options := memoryTestOptions()
	options.LegacyBase = g.commit("base", nil)
	snapshot := g.commit("snapshot", map[string]string{"other.json": `{}`})
	g.responses[memoryTestBase+"/git/matching-refs/"+options.SnapshotPrefix+"?per_page=100"] = []any{map[string]any{"ref": "refs/" + options.SnapshotPrefix + strings.Repeat("c", 64), "object": map[string]any{"type": "commit", "sha": snapshot}}}
	_, err := restoreMemory(t.Context(), g, options)
	require.ErrorContains(t, err, "Claim memory snapshot has no independently readable memory file")
}

func TestMemoryPrepareSnapshotGitSegment(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path     string
		rejected bool
	}{
		{path: ".git/state.json", rejected: true},
		{path: "dir/.GIT/state.json", rejected: true},
		{path: ".Git/state.json", rejected: true},
		{path: ".gİt/state.json"},
		{path: "memory/state.json"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			config := object{"max_bytes": json.Number("1024"), "path": tc.path, "schema": object{"type": "object"}}
			// The empty env carries no assignment, so a path that passes
			// validation fails at the next check instead.
			_, err := prepareMemorySnapshot(map[string]string{}, json.RawMessage(`{}`), config, nil, false)
			require.Error(t, err)
			if tc.rejected {
				require.EqualError(t, err, "Memory requires a fixed relative JSON path")
			} else {
				require.EqualError(t, err, "Memory preparation requires the compiler-produced original Claim assignment")
			}
		})
	}
}
