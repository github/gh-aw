//go:build !js && !wasm

package workqueue

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workqueue/protocol"
	"github.com/stretchr/testify/require"
)

// gitTreeAdapterMemoryJSON is a valid parentless memory adapter.
const gitTreeAdapterMemoryJSON = `{"mode":"script","effect-type":"git_tree","target-repo":"owner/repo","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"memory.json","branch-prefix":"memory/claims-test"}}`

// gitTreeAdapterCodeJSON is a valid trusted code adapter opening a pull request
// on gitTreeAdapterRevision.
const gitTreeAdapterCodeJSON = `{"mode":"prepared","effect-type":"git_tree","target-repo":"owner/repo","field-map":{"files":"files","title":"title","body":"body"},"git-tree":{"base-revision":"dddddddddddddddddddddddddddddddddddddddd","branch-prefix":"code/agent","pull-request":true,"base-branch":"main"}}`

var (
	gitTreeAdapterRevision = strings.Repeat("d", 40)
	gitTreeAdapterBaseTree = strings.Repeat("e", 40)
	gitTreeAdapterSHA      = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// gitTreeAdapterWith is adapter text with edit applied to adapter and its git-tree config.
func gitTreeAdapterWith(t *testing.T, text string, edit func(adapter, config object)) object {
	t.Helper()
	adapter := apiAdapterObject(t, text)
	if edit != nil {
		edit(adapter, adapter["git-tree"].(object))
	}
	return adapter
}

// newGitTreeAdapterHarness is a harness whose fake holds the code adapter's
// base revision: a tree with README.md and docs/guide.md.
func newGitTreeAdapterHarness(t *testing.T, env map[string]string) *apiAdapterHarness {
	t.Helper()
	h := newAPIAdapterHarness(t, env)
	h.fake.commits[gitTreeAdapterRevision] = fakeGitCommit{tree: gitTreeAdapterBaseTree}
	h.fake.trees[gitTreeAdapterBaseTree] = fakeTree{entries: []fakeTreeEntry{
		{Path: "README.md", Mode: "100644", Type: "blob", SHA: strings.Repeat("1", 40)},
		{Path: "docs", Mode: "040000", Type: "tree", SHA: strings.Repeat("2", 40)},
		{Path: "docs/guide.md", Mode: "100644", Type: "blob", SHA: strings.Repeat("3", 40)},
	}}
	return h
}

// gitTreeAdapterBranch is the Claim branch of h's execution under prefix.
func gitTreeAdapterBranch(h *apiAdapterHarness, prefix string) string {
	return prefix + "/claims/" + claimNamespace(h.x.identity)
}

// gitTreeAdapterOn answers method requests whose path starts with prefix.
func gitTreeAdapterOn(method, prefix string, status int, body any) func(request apiRequest) (int, any, bool) {
	return func(request apiRequest) (int, any, bool) {
		return status, body, request.Method == method && strings.HasPrefix(request.Path, prefix)
	}
}

// gitTreeAdapterPull answers the pull request creation with body.
func gitTreeAdapterPull(status int, body any) func(request apiRequest) (int, any, bool) {
	return gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/pulls", status, body)
}

// gitTreeAdapterFiles is a message declaring files.
func gitTreeAdapterFiles(t *testing.T, files string) object {
	t.Helper()
	return apiAdapterObject(t, `{"type":"git_tree","title":"Change","body":"Body","files":`+files+`}`)
}

type countedClaimStore struct {
	ledgerStore
	opens, reads int
}

func (s *countedClaimStore) read(ctx context.Context, head string) ([]byte, string, error) {
	s.reads++
	return s.ledgerStore.read(ctx, head)
}

func TestMemoryEffectLedgerReuse(t *testing.T) {
	t.Parallel()
	for _, change := range []bool{false, true} {
		h := newAPIAdapterHarness(t, nil)
		store := &countedClaimStore{ledgerStore: h.fake.store()}
		h.x.rt.openStore = func(context.Context, string, string, string) (ledgerStore, error) {
			store.opens++
			return store, nil
		}
		if change {
			h.intercept = func(request apiRequest) (int, any, bool) {
				if request.Path == "/repos/owner/repo/git/blobs" {
					head, err := store.head(t.Context())
					require.NoError(t, err)
					_, err = store.write(t.Context(), head, "", nil, "empty queue")
					require.NoError(t, err)
				}
				return 0, nil, false
			}
		}
		_, err := h.x.executeClaimEffect(t.Context(), claimEffectRequest{
			Kind: "git_tree", Adapter: gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil),
			Message: gitTreeAdapterFiles(t, `[{"path":"memory.json","content":"{}"}]`),
		})
		require.Nil(t, h.x.ledger)
		require.Equal(t, 1, store.opens)
		if change {
			require.ErrorContains(t, err, "work_queue_claim_ownership_invalid")
			require.Equal(t, 2, store.reads)
			require.Len(t, h.writes(t), 1)
		} else {
			require.NoError(t, err)
			require.Equal(t, 1, store.reads)
			require.Len(t, h.writes(t), 4)
		}
	}
}

func TestMemoryEffectRechecksFinishIntentOnCacheHit(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	store := &countedClaimStore{ledgerStore: h.fake.store()}
	h.x.rt.openStore = func(context.Context, string, string, string) (ledgerStore, error) {
		store.opens++
		return store, nil
	}
	h.intercept = func(request apiRequest) (int, any, bool) {
		if request.Method == http.MethodPost && request.Path == "/repos/owner/repo/git/blobs" {
			require.NoError(t, os.Remove(h.x.rt.Env["GH_AW_WORK_QUEUE_FINISH_INTENT"]))
		}
		return 0, nil, false
	}

	_, err := h.x.executeClaimEffect(t.Context(), claimEffectRequest{
		Kind: "git_tree", Adapter: gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil),
		Message: gitTreeAdapterFiles(t, `[{"path":"memory.json","content":"{}"}]`),
	})
	require.Equal(t, "claim_failed", protocol.ErrorCode(err))
	require.Equal(t, 1, store.opens)
	require.Equal(t, 1, store.reads)
	require.Len(t, h.writes(t), 1)
	require.Nil(t, h.x.ledger)
}

func TestMemoryEffectRealGitLedgerReuse(t *testing.T) {
	t.Parallel()
	for _, advance := range []bool{false, true} {
		name := "unchanged"
		if advance {
			name = "claim released"
		}
		t.Run(name, func(t *testing.T) {
			h := newAPIAdapterHarness(t, nil)
			remote, _ := gitTestRemote(t)
			branch := gitTestBranch(remote)
			writer, err := newGitLedgerStore(t.Context(), branch)
			require.NoError(t, err)
			_, err = writer.write(t.Context(), "", "", []byte(h.fake.ledger()), "initial queue")
			writer.close()
			require.NoError(t, err)

			var output bytes.Buffer
			h.x.rt.Out = &output
			trace := filepath.Join(t.TempDir(), "git-trace")
			h.x.rt.openStore = nil
			h.x.rt.remoteURL = remote
			var gitStore *gitLedgerStore
			h.intercept = func(request apiRequest) (int, any, bool) {
				if request.Method == http.MethodPost && request.Path == "/repos/owner/repo/git/blobs" {
					gitStore = h.x.ledger.branch.store.(*gitLedgerStore)
					require.FileExists(t, filepath.Join(gitStore.dir, "FETCH_HEAD"))
					gitStore.networkEnv = append(gitStore.networkEnv, "GIT_TRACE="+trace)
					if advance {
						dispatchID := h.x.identity.DispatchID
						publication, err := branch.Publish(t.Context(), testReconciler, "release",
							protocol.ReleaseParameters{DispatchID: dispatchID, Reason: "operator"},
							func(state protocol.Projection, _ protocol.Request) ([]protocol.Operation, error) {
								return protocol.ReleaseOperations(state, dispatchID, "operator", attemptsOf(nil)), nil
							})
						require.NoError(t, err)
						require.True(t, publication.Committed)
					}
				}
				return 0, nil, false
			}
			_, err = h.x.executeClaimEffect(t.Context(), claimEffectRequest{
				Kind: "git_tree", Adapter: gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil),
				Message: gitTreeAdapterFiles(t, `[{"path":"memory.json","content":"{}"}]`),
			})
			require.NotNil(t, gitStore)
			require.NoDirExists(t, gitStore.dir)
			require.Nil(t, h.x.ledger)
			expectedReplays, expectedLaterFetches := 1, 0
			if advance {
				require.Equal(t, "claim_cancelled", protocol.ErrorCode(err))
				require.Len(t, h.writes(t), 1)
				expectedReplays, expectedLaterFetches = 2, 1
			} else {
				require.NoError(t, err)
				require.Len(t, h.writes(t), 4)
			}
			require.Equal(t, expectedReplays, strings.Count(output.String(), "Work queue: replayed "))
			traceBytes, err := os.ReadFile(trace)
			require.NoError(t, err)
			require.Equal(t, expectedLaterFetches, strings.Count(string(traceBytes), "built-in: git fetch "))
		})
	}
}

func TestAdapterGitTreeMemorySuccess(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	h.x.outputType = "persist_memory"
	content := "{\"notes\":[]}\n"
	result, err := h.x.executeGitTreeAdapter(t.Context(), claimEffectRequest{Kind: "git_tree", Adapter: gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil), Message: object{"type": "git_tree", "files": []any{object{"path": "memory.json", "content": content}}}}, false)
	require.NoError(t, err)
	branch := gitTreeAdapterBranch(h, "memory/claims-test")
	commit, _ := result["commit"].(string)
	require.Regexp(t, gitTreeAdapterSHA, commit)
	require.Equal(t, object{"success": true, "repo": scenarioRepository, "branch": branch, "commit": commit}, result)
	require.Equal(t, commit, h.fake.refs["heads/"+branch])
	root := h.fake.commits[commit]
	require.Empty(t, root.parents, "memory snapshots are root commits")
	require.Len(t, h.fake.trees[root.tree].entries, 1)
	entry := h.fake.trees[root.tree].entries[0]
	require.Equal(t, "memory.json", entry.Path)
	require.Equal(t, content, h.fake.blobs[entry.SHA])
	writes := h.writes(t)
	paths := []string{}
	for _, write := range writes {
		paths = append(paths, write.Method+" "+write.Path)
	}
	require.Equal(t, []string{"POST /repos/owner/repo/git/blobs", "POST /repos/owner/repo/git/trees", "POST /repos/owner/repo/git/commits", "POST /repos/owner/repo/git/refs"}, paths)
	require.Equal(t, object{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))}, writes[0].Body)
	require.Equal(t, object{"ref": "refs/heads/" + branch, "sha": commit}, writes[3].Body)
	marked := 0
	for _, record := range h.x.effectRecords() {
		if record["claim_ref"] == "refs/heads/"+branch {
			require.Equal(t, "memory/claims-test", record["claim_ref_prefix"])
			marked++
		}
	}
	require.Equal(t, 1, marked, "the created Claim ref is recorded for pruning")
}

func TestAdapterGitTreeMemoryPublicationRecovery(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	h.x.outputType = "persist_memory"
	adapter := gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil)
	message := object{"type": "git_tree", "files": []any{object{"path": "memory.json", "content": "{\"notes\":[]}\n"}}}
	request := claimEffectRequest{Kind: "git_tree", Adapter: adapter, Message: message}
	first, err := h.x.executeGitTreeAdapter(t.Context(), request, false)
	require.NoError(t, err)
	commit := first["commit"].(string)
	branch := gitTreeAdapterBranch(h, "memory/claims-test")

	// A replay runs in a fresh RPC and therefore has no record of the first
	// attempt's effect inventory, even though its ref publication succeeded.
	h.x.effects = nil
	requestStart := len(h.writes(t))
	recovered, err := h.x.executeGitTreeAdapter(t.Context(), request, false)
	require.NoError(t, err)
	require.Equal(t, first, recovered)
	require.Empty(t, h.writes(t)[requestStart:], "recovery must not mutate the existing publication")
	records := h.x.effectRecords()
	require.Len(t, records, 1)
	require.Equal(t, "git_ref", records[0]["kind"])
	require.Equal(t, "succeeded", records[0]["outcome"])
	require.Equal(t, commit, records[0]["id"])
	require.Equal(t, "persist_memory", records[0]["output_type"])
	require.Equal(t, "refs/heads/"+branch, records[0]["claim_ref"])
	require.Equal(t, "memory/claims-test", records[0]["claim_ref_prefix"])
}

func TestAdapterGitTreeMemoryPublicationRecoveryRejectsDifferentSnapshot(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	adapter := gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil)
	request := claimEffectRequest{Kind: "git_tree", Adapter: adapter, Message: object{"type": "git_tree", "files": []any{object{"path": "memory.json", "content": "{\"notes\":[]}\n"}}}}
	_, err := h.x.executeGitTreeAdapter(t.Context(), request, false)
	require.NoError(t, err)
	h.x.effects = nil
	request.Message = object{"type": "git_tree", "files": []any{object{"path": "memory.json", "content": "{\"notes\":[\"different\"]}\n"}}}

	requestStart := len(h.writes(t))
	_, err = h.x.executeGitTreeAdapter(t.Context(), request, false)
	apiAdapterRequireError(t, err, "", "Memory snapshot tree differs from the prepared file")
	require.Empty(t, h.writes(t)[requestStart:])
	require.Empty(t, h.x.effectRecords(), "a mismatched publication must not be recorded as this effect")
}

func TestAdapterGitTreeMemoryPublicationRecoveryRejectsChangedRef(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	adapter := gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil)
	request := claimEffectRequest{Kind: "git_tree", Adapter: adapter, Message: object{"type": "git_tree", "files": []any{object{"path": "memory.json", "content": "{\"notes\":[]}\n"}}}}
	published, err := h.x.executeGitTreeAdapter(t.Context(), request, false)
	require.NoError(t, err)
	h.x.effects = nil
	ref := "refs/heads/" + gitTreeAdapterBranch(h, "memory/claims-test")
	refPath := "/repos/owner/repo/git/ref/" + encodeURIComponent(ref[len("refs/"):])
	reads := 0
	h.intercept = func(request apiRequest) (int, any, bool) {
		if request.Method != http.MethodGet || request.Path != refPath {
			return 0, nil, false
		}
		reads++
		sha := published["commit"]
		if reads > 2 {
			sha = strings.Repeat("f", 40)
		}
		return http.StatusOK, object{"ref": ref, "object": object{"type": "commit", "sha": sha}}, true
	}

	requestStart := len(h.writes(t))
	_, err = h.x.executeGitTreeAdapter(t.Context(), request, false)
	apiAdapterRequireError(t, err, "", "Memory snapshot ref differs from the verified root commit")
	require.Equal(t, 3, reads, "the replacement is observed only at the post-verification ref check")
	require.Empty(t, h.writes(t)[requestStart:])
	require.Empty(t, h.x.effectRecords())
}

func TestAdapterGitTreeMemoryPublicationRecoveryRechecksAuthorization(t *testing.T) {
	t.Parallel()
	h := newAPIAdapterHarness(t, nil)
	adapter := gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, nil)
	request := claimEffectRequest{Kind: "git_tree", Adapter: adapter, Message: object{"type": "git_tree", "files": []any{object{"path": "memory.json", "content": "{\"notes\":[]}\n"}}}}
	_, err := h.x.executeGitTreeAdapter(t.Context(), request, false)
	require.NoError(t, err)
	h.x.effects = nil
	h.x.rt.Env["GITHUB_RUN_ATTEMPT"] = "2"

	requestStart := len(h.writes(t))
	_, err = h.x.executeGitTreeAdapter(t.Context(), request, false)
	require.Error(t, err)
	require.Equal(t, "claim_not_authorized", protocol.ErrorCode(err))
	require.Empty(t, h.writes(t)[requestStart:])
	require.Empty(t, h.x.effectRecords())
}

func TestAdapterGitTreeCodePullRequestSuccess(t *testing.T) {
	t.Parallel()
	h := newGitTreeAdapterHarness(t, nil)
	h.intercept = gitTreeAdapterPull(http.StatusCreated, object{"number": 5, "id": 500})
	message := gitTreeAdapterFiles(t, `[{"path":"src/a.go","content":"package a\n","mode":"100755"},{"path":".gİt/notes","content":"eA==","encoding":"base64"},{"path":"README.md","delete":true}]`)
	result, err := h.x.executeGitTreeAdapter(t.Context(), claimEffectRequest{Kind: "git_tree", Adapter: gitTreeAdapterWith(t, gitTreeAdapterCodeJSON, nil), Message: message}, false)
	require.NoError(t, err)
	branch := gitTreeAdapterBranch(h, "code/agent")
	commit, _ := result["commit"].(string)
	require.Regexp(t, gitTreeAdapterSHA, commit)
	require.Equal(t, object{"success": true, "repo": scenarioRepository, "branch": branch, "commit": commit, "number": apiAdapterJSON(t, "5"), "id": "500"}, result)
	writes := h.writes(t)
	require.Len(t, writes, 6)
	for index, content := range []string{"package a\n", "x"} {
		require.Equal(t, "/repos/owner/repo/git/blobs", writes[index].Path)
		require.Equal(t, object{"encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))}, writes[index].Body)
	}
	tree := writes[2]
	require.Equal(t, "/repos/owner/repo/git/trees", tree.Path)
	entries := tree.Body.(object)["tree"].([]any)
	require.Equal(t, gitTreeAdapterBaseTree, tree.Body.(object)["base_tree"])
	require.Len(t, entries, 3)
	require.Equal(t, "package a\n", h.fake.blobs[entries[0].(object)["sha"].(string)])
	require.Equal(t, object{"path": "src/a.go", "mode": "100755", "type": "blob", "sha": entries[0].(object)["sha"]}, entries[0])
	require.Equal(t, "x", h.fake.blobs[entries[1].(object)["sha"].(string)])
	require.Equal(t, object{"path": ".gİt/notes", "mode": "100644", "type": "blob", "sha": entries[1].(object)["sha"]}, entries[1])
	require.Equal(t, object{"path": "README.md", "mode": "100644", "type": "blob", "sha": nil}, entries[2])
	require.Equal(t, "/repos/owner/repo/git/commits", writes[3].Path)
	require.Equal(t, []any{gitTreeAdapterRevision}, writes[3].Body.(object)["parents"])
	require.Equal(t, object{"ref": "refs/heads/" + branch, "sha": commit}, writes[4].Body)
	require.Equal(t, apiAdapterWrite{Method: http.MethodPost, Path: "/repos/owner/repo/pulls", Body: object{"head": branch, "base": "main", "title": "Change", "body": "Body"}}, writes[5])
}

func TestAdapterGitTreeStagedSendsNothing(t *testing.T) {
	t.Parallel()
	h := newGitTreeAdapterHarness(t, nil)
	result, err := h.x.executeGitTreeAdapter(t.Context(), claimEffectRequest{Adapter: gitTreeAdapterWith(t, gitTreeAdapterCodeJSON, nil), Message: gitTreeAdapterFiles(t, `[{"path":"a","content":"x"}]`)}, true)
	require.NoError(t, err)
	require.Equal(t, object{"success": true, "staged": true, "claim_handle": h.x.identity.ClaimHandle}, result)
	require.Empty(t, h.requests)
}

func TestAdapterGitTreePathSegments(t *testing.T) {
	t.Parallel()
	cases := []struct {
		path  string
		valid bool
	}{
		{path: "a.txt", valid: true},
		{path: "dir/.gİt/a.txt", valid: true},
		{path: ".github/workflows/ci.yml", valid: true},
		{path: "a/.gitignore", valid: true},
		{path: ".git", valid: false},
		{path: ".GIT/config", valid: false},
		{path: "dir/.Git/config", valid: false},
		{path: "dir/.git", valid: false},
		{path: "", valid: false},
		{path: "/a.txt", valid: false},
		{path: "a//b.txt", valid: false},
		{path: "a/", valid: false},
		{path: "./a.txt", valid: false},
		{path: "a/../b.txt", valid: false},
		{path: "..", valid: false},
		{path: `a\b.txt`, valid: false},
		{path: "a\x00b", valid: false},
		{path: "a\x7fb", valid: false},
		{path: strings.Repeat("a", 1025), valid: false},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			files, err := normalizeGitFiles([]any{object{"path": tc.path, "content": "x"}}, map[string]gitTreeLeaf{})
			if tc.valid {
				require.NoError(t, err)
				require.Equal(t, tc.path, files[0].path)
				return
			}
			apiAdapterRequireError(t, err, "", "Prepared code has an invalid or duplicate file path")
		})
	}
	t.Run("rejected by the adapter", func(t *testing.T) {
		t.Parallel()
		h := newGitTreeAdapterHarness(t, nil)
		_, err := h.x.executeGitTreeAdapter(t.Context(), claimEffectRequest{Adapter: gitTreeAdapterWith(t, gitTreeAdapterCodeJSON, nil), Message: gitTreeAdapterFiles(t, `[{"path":".GIT/hooks/pre-commit","content":"x"}]`)}, false)
		apiAdapterRequireError(t, err, "", "Prepared code has an invalid or duplicate file path")
		require.Empty(t, h.writes(t))
	})
}

func TestAdapterGitTreeErrors(t *testing.T) {
	t.Parallel()
	file := `[{"path":"src/a.go","content":"x"}]`
	memory := `[{"path":"memory.json","content":"{}"}]`
	code := func(edit func(adapter, config object)) object {
		return gitTreeAdapterWith(t, gitTreeAdapterCodeJSON, edit)
	}
	mem := func(edit func(adapter, config object)) object {
		return gitTreeAdapterWith(t, gitTreeAdapterMemoryJSON, edit)
	}
	// refAnswers answers the Claim branch reads in order: first missing, then body.
	refAnswers := func(body any) func(request apiRequest) (int, any, bool) {
		reads := 0
		return func(request apiRequest) (int, any, bool) {
			if request.Method != http.MethodGet || !strings.HasPrefix(request.Path, "/repos/owner/repo/git/ref/") {
				return 0, nil, false
			}
			reads++
			if reads == 1 {
				return http.StatusNotFound, object{"message": "Not Found"}, true
			}
			return http.StatusOK, body, true
		}
	}
	// treeAnswer answers created tree reads with entries under the requested SHA.
	treeAnswer := func(entries []any) func(request apiRequest) (int, any, bool) {
		return func(request apiRequest) (int, any, bool) {
			sha, ok := strings.CutPrefix(request.Path, "/repos/owner/repo/git/trees/")
			if request.Method != http.MethodGet || !ok {
				return 0, nil, false
			}
			sha, _, _ = strings.Cut(sha, "?")
			return http.StatusOK, object{"sha": sha, "truncated": false, "tree": entries}, true
		}
	}
	cases := []struct {
		name      string
		adapter   any
		files     string
		message   object
		env       map[string]string
		existing  bool
		prefix    string
		intercept func(request apiRequest) (int, any, bool)
		code      string
		error     string
		status    int
	}{
		{name: "adapter not an object", adapter: 7, files: file, code: "request_invalid", error: "request_invalid: Claim adapter must be an object"},
		{name: "memory path under .git", adapter: mem(func(_, c object) { c["orphan-memory-path"] = ".Git/memory.json" }), files: memory, error: "Parentless memory requires a fixed JSON path and memory script"},
		{name: "memory path not JSON", adapter: mem(func(_, c object) { c["orphan-memory-path"] = "memory.txt" }), files: memory, error: "Parentless memory requires a fixed JSON path and memory script"},
		{name: "memory with prepared mode", adapter: mem(func(a, _ object) { a["mode"] = "prepared" }), files: memory, error: "Parentless memory requires a fixed JSON path and memory script"},
		{name: "memory with extra config", adapter: mem(func(_, c object) { c["base-revision"] = gitTreeAdapterRevision }), files: memory, code: "ledger_invalid"},
		{name: "code without base revision", adapter: code(func(_, c object) { delete(c, "base-revision") }), files: file, code: "ledger_invalid"},
		{name: "mutable base revision", adapter: code(func(_, c object) { c["base-revision"] = "main" }), files: file, error: "E001: Trusted code adapter requires an immutable base revision"},
		{name: "invalid branch prefix", adapter: code(func(_, c object) { c["branch-prefix"] = "code/../x" }), files: file, error: "E001: Trusted code adapter requires an immutable base revision and fixed branch namespace"},
		{name: "non-boolean pull request", adapter: code(func(_, c object) { c["pull-request"] = "true" }), files: file, error: "Trusted code adapter pull-request must be boolean"},
		{name: "pull request without base branch", adapter: code(func(_, c object) { delete(c, "base-branch") }), files: file, error: "Trusted code adapter pull request requires a fixed base branch"},
		{name: "pull request without title field", adapter: code(func(a, _ object) { delete(a["field-map"].(object), "title") }), files: file, error: "Trusted code adapter requires complete declared file and pull request fields"},
		{name: "title field without pull request", adapter: code(func(_, c object) { c["pull-request"] = false }), files: file, error: "Trusted code adapter requires complete declared file and pull request fields"},
		{name: "unbound run attempt", adapter: code(nil), files: file, env: map[string]string{"GITHUB_RUN_ATTEMPT": "2"}, code: "claim_not_authorized"},
		{name: "base revision missing", adapter: code(func(_, c object) { c["base-revision"] = strings.Repeat("f", 40) }), files: file, status: http.StatusNotFound},
		{name: "base commit mismatch", adapter: code(nil), files: file, intercept: gitTreeAdapterOn(http.MethodGet, "/repos/owner/repo/git/commits/", http.StatusOK, object{"sha": strings.Repeat("f", 40), "tree": object{"sha": gitTreeAdapterBaseTree}}), error: "Code adapter base commit does not match its trusted immutable revision"},
		{name: "base tree truncated", adapter: code(nil), files: file, intercept: gitTreeAdapterOn(http.MethodGet, "/repos/owner/repo/git/trees/", http.StatusOK, object{"sha": gitTreeAdapterBaseTree, "truncated": true, "tree": []any{}}), error: "Code delivery requires a complete immutable native tree"},
		{name: "files not an array", adapter: code(nil), files: `{}`, error: "Trusted code adapter requires a bounded nonempty file declaration"},
		{name: "no files", adapter: code(nil), files: `[]`, error: "Trusted code adapter requires a bounded nonempty file declaration"},
		{name: "unknown file member", adapter: code(nil), files: `[{"path":"a","content":"x","owner":"o"}]`, code: "ledger_invalid"},
		{name: "duplicate path", adapter: code(nil), files: `[{"path":"a","content":"x"},{"path":"a","content":"y"}]`, error: "Prepared code has an invalid or duplicate file path"},
		{name: "deleting a missing file", adapter: code(nil), files: `[{"path":"missing.md","delete":true}]`, error: "Prepared code deletion requires one existing exact base file"},
		{name: "deletion with content", adapter: code(nil), files: `[{"path":"README.md","delete":true,"content":"x"}]`, error: "Prepared code deletion requires one existing exact base file"},
		{name: "symlink mode", adapter: code(nil), files: `[{"path":"a","content":"x","mode":"120000"}]`, error: "Prepared code requires declared regular file content, encoding and mode"},
		{name: "unknown encoding", adapter: code(nil), files: `[{"path":"a","content":"x","encoding":"hex"}]`, error: "Prepared code requires declared regular file content, encoding and mode"},
		{name: "missing content", adapter: code(nil), files: `[{"path":"a"}]`, error: "Prepared code requires declared regular file content, encoding and mode"},
		{name: "non-canonical base64", adapter: code(nil), files: `[{"path":"a","content":"eA","encoding":"base64"}]`, error: "Prepared binary code requires exact canonical base64"},
		{name: "content over byte ceiling", adapter: code(nil), files: `[{"path":"a","content":"` + strings.Repeat("x", 1024*1024+1) + `"}]`, error: "Prepared code content exceeds the Claim byte ceiling"},
		{name: "file under an existing file", adapter: code(nil), files: `[{"path":"README.md/a","content":"x"}]`, error: "Prepared code conflicts with an existing file or directory"},
		{name: "file over an existing directory", adapter: code(nil), files: `[{"path":"docs","content":"x"}]`, error: "Prepared code conflicts with an existing file or directory"},
		{name: "memory with another file", adapter: mem(nil), files: `[{"path":"other.json","content":"{}"}]`, error: "Memory snapshot requires only the configured file"},
		{name: "memory with an executable file", adapter: mem(nil), files: `[{"path":"memory.json","content":"{}","mode":"100755"}]`, error: "Memory snapshot requires only the configured file"},
		{name: "pull request without title", adapter: code(nil), message: object{"type": "git_tree", "files": apiAdapterJSON(t, file)}, error: "Prepared code pull request requires bounded declared title and body"},
		{name: "pull request with a non-string body", adapter: code(nil), message: object{"type": "git_tree", "title": "T", "body": 1, "files": apiAdapterJSON(t, file)}, error: "Prepared code pull request requires bounded declared title and body"},
		{name: "repository identity mismatch", adapter: mem(nil), files: memory, intercept: gitTreeAdapterOn(http.MethodGet, "/repos/owner/repo", http.StatusOK, object{"id": 1, "full_name": "other/repo"}), error: "Claim effect repository identity mismatch"},
		{name: "existing code Claim branch", adapter: code(nil), files: file, existing: true, prefix: "code/agent", error: "Code adapter cannot overwrite an existing Claim branch"},
		{name: "Claim branch read fails", adapter: mem(nil), files: memory, intercept: gitTreeAdapterOn(http.MethodGet, "/repos/owner/repo/git/ref/", http.StatusBadGateway, object{"message": "down"}), status: http.StatusBadGateway},
		{name: "blob creation fails", adapter: mem(nil), files: memory, intercept: gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/git/blobs", http.StatusForbidden, object{"message": "denied"}), status: http.StatusForbidden},
		{name: "blob without identity", adapter: mem(nil), files: memory, intercept: gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/git/blobs", http.StatusCreated, object{"sha": "x"}), error: "Native code blob has no immutable identity"},
		{name: "blob of other content", adapter: code(nil), files: file, intercept: gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/git/blobs", http.StatusCreated, object{"sha": strings.Repeat("f", 40)}), error: "Native code blob differs from its exact prepared content"},
		{name: "tree without identity", adapter: code(nil), files: file, intercept: gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/git/trees", http.StatusCreated, object{}), error: "Native code tree has no immutable identity"},
		{name: "commit without identity", adapter: code(nil), files: file, intercept: gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/git/commits", http.StatusCreated, object{"sha": ""}), error: "Native code commit has no immutable identity"},
		{name: "memory commit mismatch", adapter: mem(nil), files: memory, intercept: gitTreeAdapterOn(http.MethodGet, "/repos/owner/repo/git/commits/", http.StatusOK, object{"sha": strings.Repeat("f", 40), "tree": object{}, "parents": []any{}}), error: "Memory snapshot is not the expected root commit"},
		{name: "memory tree of other files", adapter: mem(nil), files: memory, intercept: treeAnswer([]any{object{"path": "other.json", "mode": "100644", "type": "blob", "sha": strings.Repeat("f", 40)}}), error: "Memory snapshot tree differs from the prepared file"},
		{name: "memory ref of another commit", adapter: mem(nil), files: memory, intercept: refAnswers(object{"ref": "refs/heads/x", "object": object{"type": "commit", "sha": strings.Repeat("f", 40)}}), error: "Memory snapshot ref differs from the verified root commit"},
		{name: "ref creation fails", adapter: code(nil), files: file, intercept: gitTreeAdapterOn(http.MethodPost, "/repos/owner/repo/git/refs", http.StatusUnprocessableEntity, object{"message": "exists"}), status: http.StatusUnprocessableEntity},
		{name: "pull request creation fails", adapter: code(nil), files: file, intercept: gitTreeAdapterPull(http.StatusUnprocessableEntity, object{"message": "no"}), status: http.StatusUnprocessableEntity},
		{name: "pull request without number", adapter: code(nil), files: file, intercept: gitTreeAdapterPull(http.StatusCreated, object{"number": "5", "id": 500}), error: "Native code pull request has no exact resource number"},
		{name: "pull request with zero number", adapter: code(nil), files: file, intercept: gitTreeAdapterPull(http.StatusCreated, object{"number": 0, "id": 500}), error: "Native code pull request has no exact resource number"},
		{name: "pull request without identity", adapter: code(nil), files: file, intercept: gitTreeAdapterPull(http.StatusCreated, object{"number": 5, "id": "x"}), error: "Code delivery has an invalid native resource identity"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newGitTreeAdapterHarness(t, tc.env)
			h.intercept = tc.intercept
			if tc.existing {
				h.fake.refs["heads/"+gitTreeAdapterBranch(h, tc.prefix)] = strings.Repeat("f", 40)
			}
			message := tc.message
			if message == nil {
				message = gitTreeAdapterFiles(t, tc.files)
			}
			_, err := h.x.executeGitTreeAdapter(t.Context(), claimEffectRequest{Adapter: tc.adapter, Message: message}, false)
			require.Error(t, err)
			if tc.status != 0 {
				require.Equal(t, tc.status, httpStatus(err), err.Error())
				return
			}
			if tc.error == "" {
				require.Equal(t, tc.code, protocol.ErrorCode(err), err.Error())
				return
			}
			apiAdapterRequireError(t, err, tc.code, tc.error)
		})
	}
}
