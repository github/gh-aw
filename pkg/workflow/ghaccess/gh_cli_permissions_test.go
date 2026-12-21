//go:build !integration

package ghaccess

import (
	"testing"

	"github.com/github/gh-aw/pkg/workflow/model/permission"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKnownReadsRejectsPartialSuggestions(t *testing.T) {
	scripts := []string{"gh pr view 123", "gh pr custom"}
	reads, err := SuggestReads(scripts)
	require.NoError(t, err)
	assert.Equal(t, permission.PermissionRead, reads[permission.PermissionPullRequests])
	_, known := KnownReads(scripts)
	assert.False(t, known)
}

func TestCreatesIssueWithRepositoryExpression(t *testing.T) {
	assert.True(t, CreatesIssue(`gh api -X POST "repos/${{ github['repository'] }}/issues"`))
}

func TestCreatesIssueWithInput(t *testing.T) {
	const command = "gh api --input payload.json repos/octo/repo/issues"
	assert.True(t, CreatesIssue(command))
	assert.False(t, CreatesIssue(command+" -X GET"))
	_, known := KnownReads([]string{command})
	assert.False(t, known)
}

func suggestReadsForTest(t *testing.T, scripts []string) map[permission.PermissionScope]permission.PermissionLevel {
	t.Helper()
	perms, err := SuggestReads(scripts)
	if err != nil {
		t.Fatalf("SuggestReads() error = %v", err)
	}
	return perms
}

func writeCommandsForTest(t *testing.T, scripts []string) []string {
	t.Helper()
	cmds, err := WriteCommands(scripts)
	if err != nil {
		t.Fatalf("WriteCommands() error = %v", err)
	}
	return cmds
}

// TestInferPermissionsFromShellScripts_GhPrDiff verifies that `gh pr diff` in a
// shell script is recognized as requiring pull-requests: read.
func TestInferPermissionsFromShellScripts_GhPrDiff(t *testing.T) {
	scripts := []string{
		`gh pr diff "$PR_NUMBER" --name-only | awk '/\.md$/' > /tmp/changed.txt`,
	}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests], "gh pr diff should require pull-requests: read")
}

// TestInferPermissionsFromShellScripts_GhPrView verifies pull-requests: read for gh pr view.
func TestInferPermissionsFromShellScripts_GhPrView(t *testing.T) {
	scripts := []string{`gh pr view 123 --json title`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests])
}

// TestInferPermissionsFromShellScripts_GhIssueList verifies issues: read for gh issue list.
func TestInferPermissionsFromShellScripts_GhIssueList(t *testing.T) {
	scripts := []string{`gh issue list --label bug --json number`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues])
}

// TestInferPermissionsFromShellScripts_GhWorkflowList verifies actions: read for gh workflow list.
func TestInferPermissionsFromShellScripts_GhWorkflowList(t *testing.T) {
	scripts := []string{`gh workflow list`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionActions])
}

// TestInferPermissionsFromShellScripts_GhRunView verifies actions: read for gh run view.
func TestInferPermissionsFromShellScripts_GhRunView(t *testing.T) {
	scripts := []string{`gh run view $RUN_ID --json conclusion`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionActions])
}

// TestInferPermissionsFromShellScripts_GhAPI verifies pull-requests: read for gh api pulls endpoint.
func TestInferPermissionsFromShellScripts_GhAPI(t *testing.T) {
	scripts := []string{`gh api /repos/owner/repo/pulls/1 --jq .title`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests], "gh api /repos/.../pulls should require pull-requests: read")
}

// TestInferPermissionsFromShellScripts_GhAPIWithHeaderFlag verifies that flags before the
// endpoint are skipped, e.g. gh api -H 'Accept: ...' /repos/owner/repo/pulls.
func TestInferPermissionsFromShellScripts_GhAPIWithHeaderFlag(t *testing.T) {
	scripts := []string{`gh api -H 'Accept: application/vnd.github+json' /repos/owner/repo/pulls`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests],
		"gh api with -H flag before endpoint should still infer pull-requests: read")
}

// TestInferPermissionsFromShellScripts_GhAPIWithMethodFlag verifies that --method GET
// before the endpoint is skipped properly.
func TestInferPermissionsFromShellScripts_GhAPIWithMethodFlag(t *testing.T) {
	scripts := []string{`gh api --method GET /repos/owner/repo/issues`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues],
		"gh api with --method GET before endpoint should still infer issues: read")
}

// TestInferPermissionsFromShellScripts_GhAPIQuotedEndpoint verifies that a quoted endpoint
// is correctly extracted, e.g. gh api "/repos/owner/repo/pulls".
func TestInferPermissionsFromShellScripts_GhAPIQuotedEndpoint(t *testing.T) {
	scripts := []string{`gh api "/repos/owner/repo/pulls"`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests],
		`gh api with quoted endpoint should infer pull-requests: read`)
}

// TestInferPermissionsFromShellScripts_GhAPIIssues verifies issues: read for gh api issues endpoint.
func TestInferPermissionsFromShellScripts_GhAPIIssues(t *testing.T) {
	scripts := []string{`gh api /repos/owner/repo/issues --jq '.[].number'`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues], "gh api /repos/.../issues should require issues: read")
}

// TestInferPermissionsFromShellScripts_NoGhCommand verifies no permissions are inferred when
// there are no gh CLI calls in the script.
func TestInferPermissionsFromShellScripts_NoGhCommand(t *testing.T) {
	scripts := []string{`echo "hello" && ls /tmp`}
	perms := suggestReadsForTest(t, scripts)
	assert.Empty(t, perms, "no gh commands should produce no permission requirements")
}

// TestInferPermissionsFromShellScripts_MultiLine verifies multi-line shell scripts work correctly.
func TestInferPermissionsFromShellScripts_MultiLine(t *testing.T) {
	scripts := []string{
		`gh pr diff "$PR_NUMBER" --name-only \
  | awk '/\.md$/' \
  > /tmp/gh-aw/docs-review-data/changed-md.txt`,
	}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests], "multi-line gh pr diff should require pull-requests: read")
}

// TestInferPermissionsFromShellScripts_MultipleCommands verifies multiple gh commands are aggregated.
func TestInferPermissionsFromShellScripts_MultipleCommands(t *testing.T) {
	scripts := []string{
		`gh pr diff "$PR_NUMBER" --name-only > /tmp/changed.txt
gh issue view $ISSUE_NUMBER --json body > /tmp/issue.json`,
	}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests], "should infer pull-requests: read")
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues], "should infer issues: read")
}

// TestDetectWriteCommandsInShellScripts_GhPrCreate verifies that `gh pr create` is detected as a write command.
func TestDetectWriteCommandsInShellScripts_GhPrCreate(t *testing.T) {
	scripts := []string{`gh pr create --title "Fix bug" --body "details"`}
	cmds := writeCommandsForTest(t, scripts)
	require.Len(t, cmds, 1)
	assert.Equal(t, "gh pr create", cmds[0])
}

// TestDetectWriteCommandsInShellScripts_GhIssueClose verifies that `gh issue close` is detected.
func TestDetectWriteCommandsInShellScripts_GhIssueClose(t *testing.T) {
	scripts := []string{`gh issue close $ISSUE_NUMBER`}
	cmds := writeCommandsForTest(t, scripts)
	require.Len(t, cmds, 1)
	assert.Equal(t, "gh issue close", cmds[0])
}

// TestDetectWriteCommandsInShellScripts_ReadCommandNotDetected verifies that a read command
// (e.g. `gh pr diff`) is NOT flagged as a write command.
func TestDetectWriteCommandsInShellScripts_ReadCommandNotDetected(t *testing.T) {
	scripts := []string{`gh pr diff "$PR_NUMBER" --name-only`}
	cmds := writeCommandsForTest(t, scripts)
	assert.Empty(t, cmds, "gh pr diff is a read command and should not be detected as write")
}

// TestDetectWriteCommandsInShellScripts_Deduplicated verifies that duplicate write commands
// are reported only once.
func TestDetectWriteCommandsInShellScripts_Deduplicated(t *testing.T) {
	scripts := []string{
		`gh pr create --title "Fix 1"
gh pr create --title "Fix 2"`,
	}
	cmds := writeCommandsForTest(t, scripts)
	assert.Len(t, cmds, 1, "duplicate write commands should be deduplicated")
	assert.Equal(t, "gh pr create", cmds[0])
}

// TestDetectWriteCommandsInShellScripts_MultipleWriteCommands verifies detection of
// multiple distinct write commands.
func TestDetectWriteCommandsInShellScripts_MultipleWriteCommands(t *testing.T) {
	scripts := []string{
		`gh pr merge $PR_NUMBER --squash
gh issue comment $ISSUE_NUMBER --body "done"`,
	}
	cmds := writeCommandsForTest(t, scripts)
	assert.Len(t, cmds, 2)
	assert.Contains(t, cmds, "gh pr merge")
	assert.Contains(t, cmds, "gh issue comment")
}

// TestInferPermissionsFromShellScripts_GhCacheList verifies actions: read for gh cache list.
func TestInferPermissionsFromShellScripts_GhCacheList(t *testing.T) {
	scripts := []string{`gh cache list --json key`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionActions], "gh cache list should require actions: read")
}

// TestInferPermissionsFromShellScripts_GhRepoView verifies contents: read for gh repo view.
func TestInferPermissionsFromShellScripts_GhRepoView(t *testing.T) {
	scripts := []string{`gh repo view owner/repo --json description`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionContents], "gh repo view should require contents: read")
}

// TestInferPermissionsFromShellScripts_GhLabelList verifies issues: read for gh label list.
func TestInferPermissionsFromShellScripts_GhLabelList(t *testing.T) {
	scripts := []string{`gh label list --json name`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues], "gh label list should require issues: read")
}

// TestInferPermissionsFromShellScripts_GhIssueComment verifies that `gh issue comment`
// (a write command) still causes issues: read to be inferred so the permission is present
// in the activation job — the write-command check is separate.
func TestInferPermissionsFromShellScripts_GhIssueComment(t *testing.T) {
	scripts := []string{`gh issue comment $ISSUE_NUMBER --body "hello"`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues], "write commands still require at minimum read-level permission for the scope")
}

// TestInferPermissionsFromShellScripts_GhAPIReleases verifies contents: read for gh api releases.
func TestInferPermissionsFromShellScripts_GhAPIReleases(t *testing.T) {
	scripts := []string{`gh api /repos/owner/repo/releases --jq '.[0].tag_name'`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionContents], "gh api /repos/.../releases should require contents: read")
}

// TestInferPermissionsFromShellScripts_GhAPILabels verifies issues: read for gh api labels endpoint.
func TestInferPermissionsFromShellScripts_GhAPILabels(t *testing.T) {
	scripts := []string{`gh api /repos/owner/repo/labels`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionIssues], "gh api /repos/.../labels should require issues: read")
}

// TestInferPermissionsFromShellScripts_GhCodespaceList verifies that `gh codespace list`
// returns the GitHub App-only codespaces: read permission (no GITHUB_TOKEN equivalent).
func TestInferPermissionsFromShellScripts_GhCodespaceList(t *testing.T) {
	scripts := []string{`gh codespace list --json name`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionCodespaces],
		"gh codespace list should require codespaces: read (GitHub App-only)")
}

// TestInferPermissionsFromShellScripts_GhAPIOrgsMembers verifies that `gh api /orgs/.../members`
// returns the GitHub App-only members: read permission.
func TestInferPermissionsFromShellScripts_GhAPIOrgsMembers(t *testing.T) {
	scripts := []string{`gh api /orgs/myorg/members --jq '.[].login'`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionMembers],
		"gh api /orgs/.../members should require members: read (GitHub App-only)")
}

// TestInferPermissionsFromShellScripts_AppAndActionsPermissions verifies that a script
// combining standard and App-only gh commands returns both sets of permissions.
func TestInferPermissionsFromShellScripts_AppAndActionsPermissions(t *testing.T) {
	scripts := []string{
		`gh pr diff "$PR_NUMBER" --name-only
gh codespace list --json name`,
	}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionPullRequests],
		"gh pr diff should require pull-requests: read")
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionCodespaces],
		"gh codespace list should require codespaces: read (GitHub App-only)")
}

// TestInferPermissionsFromShellScripts_GhRepoWriteHasAppAdminPerm verifies that `gh repo archive`
// (a write command) is still inferred to need administration: read (GitHub App-only) at minimum.
func TestInferPermissionsFromShellScripts_GhRepoWriteHasAppAdminPerm(t *testing.T) {
	scripts := []string{`gh repo archive owner/repo`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionAdministration],
		"gh repo archive (write) should infer administration: read for GitHub App")
}

// TestInferPermissionsFromShellScripts_GhAPIRepoEnvironments verifies environments: read
// (GitHub App-only) for the environments REST API path.
func TestInferPermissionsFromShellScripts_GhAPIRepoEnvironments(t *testing.T) {
	scripts := []string{`gh api /repos/owner/repo/environments --jq '.[].name'`}
	perms := suggestReadsForTest(t, scripts)
	assert.Equal(t, permission.PermissionRead, perms[permission.PermissionEnvironments],
		"gh api /repos/.../environments should require environments: read (GitHub App-only)")
}
