//go:build !integration

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/workflow/aw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSharedPRDiffDataFetchValidatesHeadSHAForCacheHit(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	workflowPath := filepath.Join(repoRoot, ".github", "workflows", "shared", "pr-diff-data-fetch.md")
	content, err := os.ReadFile(workflowPath)
	require.NoError(t, err, "Should read shared pr-diff-data-fetch workflow")

	text := string(content)
	assert.Contains(t, text, "pr-data-head-sha.txt", "Shared PR prefetch should persist head SHA marker")
	assert.Contains(t, text, "--json number,title,body,headRefName,headRefOid,baseRefOid,additions,deletions,changedFiles,files", "Shared PR prefetch should capture base and head SHAs in metadata")
	assert.Contains(t, text, "Cache hit: using pre-fetched PR data for head", "Shared PR prefetch should verify cache by current head SHA")
	assert.Contains(t, text, "fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_number", "Shared PR prefetch should resolve centralized slash-command PR numbers")
	assert.Contains(t, text, "item_type == 'pull_request'", "Shared PR prefetch should only use aw_context item_number for pull requests")
	assert.Contains(t, text, "::error::Unable to determine the pull request number from the event context.", "Shared PR prefetch should reject missing PR context")
	assertSubstringsInOrder(t, text, []string{
		`CACHE_HEAD_SHA=""`,
		"fetch_review_comments",
		"# Skip diff fetch",
	}, "Shared PR prefetch should refresh review comments before checking cached diff data")
	assert.NotContains(t, text, `-f /tmp/gh-aw/agent/pr-review-comments.json ]; then`, "Review comments should not control diff cache hits")
	assert.Contains(t, text, "if ! gh api --paginate", "Shared PR prefetch should reject GitHub API failures")
	assert.Contains(t, text, "Failed to fetch files for PR #${PR_NUMBER}", "Shared PR prefetch should report GitHub API failures")
	assert.Contains(t, text, ".headRefOid == $sha and .baseRefOid == $base and .number == $number and (.files | type == \"array\")", "Shared PR prefetch should validate cached PR identity and file metadata against both SHAs")
	assert.Contains(t, text, "Pull request base no longer matches the recorded review snapshot.", "Shared PR prefetch should reject a retargeted PR before using cached data")
	assert.Contains(t, text, "Failed to refresh metadata for PR #${PR_NUMBER}", "Shared PR prefetch should reject mismatched fresh metadata")
}

func TestPRDataPrefetchRejectsAPIFailuresBeforeSavingCacheData(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	for _, workflow := range []string{
		filepath.Join(".github", "workflows", "shared", "pr-diff-data-fetch.md"),
		filepath.Join(".github", "workflows", "pr-data-prefetch.yml"),
	} {
		workflowPath := filepath.Join(repoRoot, workflow)
		content, readErr := os.ReadFile(workflowPath)
		require.NoError(t, readErr, "Should read %s", workflow)

		text := string(content)
		assert.Contains(t, text, "if ! gh api --paginate", "%s should reject GitHub API failures", workflow)
		assert.Contains(t, text, "Failed to fetch files for PR #${PR_NUMBER}", "%s should report GitHub API failures", workflow)
		assertSubstringsInOrder(t, text, []string{
			"if ! gh api --paginate",
			`echo "::error::Failed to fetch files for PR #${PR_NUMBER}: $(cat /tmp/gh-aw/agent/pr-diff.err)" >&2`,
			"exit 1",
			`head -n "${PR_DIFF_MAX_LINES}" /tmp/gh-aw/agent/pr-diff.full > /tmp/gh-aw/agent/pr-diff.patch`,
			"pr-data-head-sha.txt",
		}, "%s should reject API failures before saving a valid cache head marker", workflow)
	}
}

func TestTopReviewWorkflowsHaveHeadAwarePRDataCacheKeys(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	for _, workflow := range []string{
		"mattpocock-skills-reviewer.md",
		"ponytail-reviewer.md",
		"pr-code-quality-reviewer.md",
	} {
		workflowPath := filepath.Join(repoRoot, ".github", "workflows", workflow)
		content, readErr := os.ReadFile(workflowPath)
		require.NoError(t, readErr, "Should read %s", workflow)
		text := string(content)
		assert.Contains(t, text, "key: pr-prefetch-v3-${{ github.event.pull_request.number || github.event.issue.number", "%s should isolate cache data by PR number", workflow)
		assert.Contains(t, text, "${{ github.event.pull_request.head.sha || 'unknown' }}-${{ github.run_id }}-${{ github.run_attempt }}", "%s should use revisioned head-aware keys so refreshed data can be saved", workflow)
		assert.Contains(t, text, "item_type == 'pull_request'", "%s should only use aw_context item_number for pull requests", workflow)
		assert.Contains(t, text, "pr-prefetch-v3-${{ github.event.pull_request.number || github.event.issue.number || (fromJSON(github.event.inputs.aw_context || github.event.client_payload.aw_context || '{}').item_type == 'pull_request'", "%s should restore cache data with a centralized slash-command fallback", workflow)
		assert.Contains(t, text, "${{ github.event.pull_request.head.sha && format('{0}-', github.event.pull_request.head.sha) || '' }}", "%s should restore the current head prefix, or a PR-scoped prefix for slash commands", workflow)
	}

	mattWorkflowPath := filepath.Join(repoRoot, ".github", "workflows", "mattpocock-skills-reviewer.md")
	mattContent, err := os.ReadFile(mattWorkflowPath)
	require.NoError(t, err, "Should read mattpocock-skills-reviewer workflow")
	assert.Contains(t, string(mattContent), `${GITHUB_WORKSPACE}/.github/skills`, "Matt reviewer should discover skills from the restored workspace directory")

	sentinelWorkflowPath := filepath.Join(repoRoot, ".github", "workflows", "test-quality-sentinel.md")
	sentinelContent, err := os.ReadFile(sentinelWorkflowPath)
	require.NoError(t, err, "Should read test-quality-sentinel workflow")
	text := string(sentinelContent)
	assert.Contains(t, text, "key: pr-test-prefetch-v4-${{ github.event.pull_request.number || github.event.issue.number ||", "Test Quality Sentinel should isolate cache data by PR")
	assert.Contains(t, text, "- pr-test-prefetch-v4-${{ github.event.pull_request.number || github.event.issue.number ||", "Test Quality Sentinel should not restore old raw-diff caches")
	assert.Contains(t, text, "${{ github.event.pull_request.head.sha || 'unknown' }}-${{ github.run_id }}-${{ github.run_attempt }}", "Test Quality Sentinel should save refreshed cache revisions")
	assert.Contains(t, text, "item_type == 'pull_request'", "Test Quality Sentinel should resolve centralized slash-command PR context")
	assert.Contains(t, text, "pre-agent-steps:", "Test Quality Sentinel should validate evidence after cache restoration")
	assert.Contains(t, text, "test-data-head-sha.txt", "Test Quality Sentinel should persist cache head SHA marker")
	assert.Contains(t, text, "set -uo pipefail", "Test Quality Sentinel prefetch should not hard-fail under errexit before the agent can report_incomplete")
	assert.Contains(t, text, "test-prefetch-unavailable.txt", "Test Quality Sentinel should write a fallback marker when prefetch data is unavailable")
	assert.Contains(t, text, "read its reason and immediately call `report_incomplete` (never `noop`)", "Test Quality Sentinel prompt should instruct the agent to report_incomplete instead of noop with the fallback reason")
	assert.Contains(t, text, "Never analyze fallback files or post a report.", "Test Quality Sentinel prompt should forbid analyzing fallback data when prefetch data is unavailable")
}

func TestSentinelPrefetchDiffEvidence(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "test-quality-sentinel.md"))
	require.NoError(t, err)
	document, err := aw.Parse(string(content))
	require.NoError(t, err)
	step := document.Frontmatter["pre-agent-steps"].([]any)[0].(map[string]any)
	script := step["run"].(string)
	diff := "diff --git a/src/main.go b/src/main.go\n--- a/src/main.go\n+++ b/src/main.go\n@@ -1 +1 @@\n-old\n+non-test\n" +
		"diff --git a/pkg/example_test.go b/pkg/example_test.go\n--- a/pkg/example_test.go\n+++ b/pkg/example_test.go\n@@ -1 +1 @@\n-old\n+go behavior\n" +
		"diff --git a/scripts/a test.test.cjs b/scripts/a test.test.cjs\n--- a/scripts/a test.test.cjs\n+++ b/scripts/a test.test.cjs\n@@ -1 +1 @@\n-old\n" +
		"+  it(\"added behavioral test\", () => {\n+    expect(value).toThrow();\n+    vi.fn();\n+  });\n" +
		"+  expect(outside);\n+\ttest('tabbed test', () => {\n+\t  expect(value);\n+\t});\n" +
		"+test(\"unindented test\", () => {\n+  expect(value).rejects;\n+});\n" +
		"+  it.each([\n+    [1],\n+  ])(\"parameterized test %s\", value => {\n+    expect(value).toBe(1);\n+  });\n" +
		"+  test.each([1])(\"inline case %s\", value => {\n+    expect(value).toBe(1);\n+  });\n+js behavior\n" +
		"diff --git a/docs/readme.md b/docs/readme.md\n--- a/docs/readme.md\n+++ b/docs/readme.md\n@@ -1 +1 @@\n-old\n+documentation\n"
	const section = "diff --git a/pkg/example_test.go b/pkg/example_test.go\n"
	for _, tc := range []struct {
		name, mode, diff, unavailable string
		cache                         bool
	}{
		{name: "Go and JS sections with spaces", diff: diff},
		{name: "quoted diff paths", diff: strings.Replace(diff, "a/scripts/a test.test.cjs b/scripts/a test.test.cjs", `"a/scripts/a test.test.cjs" "b/scripts/a test.test.cjs"`, 1)},
		{name: "more than 300 changed files", mode: "large-pr", diff: diff},
		{name: "exact byte limit", diff: section + strings.Repeat("x", 40000-len(section)-1) + "\n"},
		{name: "diff error", mode: "fail-diff", diff: diff, unavailable: "unable to compute test file diff"},
		{name: "metrics error", mode: "fail-metrics", diff: diff, unavailable: "unable to compute test file change metrics"},
		{name: "inconsistent metrics", mode: "inconsistent-metrics", diff: diff, unavailable: "test file change metrics are missing or inconsistent"},
		{name: "empty test diff", diff: "diff --git a/main.go b/main.go\n+code\n", unavailable: "test file diff is missing"},
		{name: "over byte limit", diff: section + strings.Repeat("x", 40001-len(section)), unavailable: "exceeds the 40 KB"},
		{name: "stale metadata", mode: "stale-metadata", diff: diff, unavailable: "PR metadata does not match"},
		{name: "head changes during fetch", mode: "changed-head", diff: diff, unavailable: "PR head changed"},
		{name: "wrong checkout", mode: "wrong-checkout", diff: diff, unavailable: "PR checkout or base history is unavailable"},
		{name: "local diff unavailable", mode: "fail-git", diff: diff, unavailable: "unable to compute PR file list"},
		{name: "slash-command head and base resolution", mode: "slash-command", diff: diff},
		{name: "no tests clears restored evidence", mode: "no-tests", cache: true},
		{name: "wrong PR cache is refreshed", diff: diff, cache: true},
		{name: "fallback cache is refreshed", mode: "fallback-cache", diff: diff, cache: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			agent := filepath.Join(dir, "agent")
			bin := filepath.Join(dir, "bin")
			require.NoError(t, os.MkdirAll(agent, 0o755))
			require.NoError(t, os.MkdirAll(bin, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "diff"), []byte(tc.diff), 0o600))
			gh := `#!/bin/bash
set -euo pipefail
printf '%s\n' "$*" >> "$FIXTURE/calls"
if [ "$1 $2" = "pr view" ]; then
  if [ "$*" = "pr view 42 --json headRefOid --jq .headRefOid" ]; then
    if [ "$MODE" = changed-head ]; then echo new-head; else echo head-42; fi
  elif [ "$*" = "pr view 42 --json number,files,additions,deletions,baseRefName,baseRefOid,headRefName,headRefOid" ]; then
    head=head-42
    if [ "$MODE" = stale-metadata ]; then head=old-head; fi
    printf '{"number":42,"headRefOid":"%s","baseRefOid":"base-42","files":[]}\n' "$head"
  else
    echo "Unexpected metadata arguments: $*" >&2; exit 1
  fi
else
  echo "Unexpected gh arguments: $*" >&2; exit 1
fi
`
			require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(`#!/bin/bash
case "$*" in
  "rev-parse HEAD")
    if [ "$MODE" = wrong-checkout ]; then echo wrong-head; else echo head-42; fi ;;
  "diff base-42...HEAD --name-only")
    if [ "$MODE" = fail-git ]; then echo 'fatal: fixture missing base history' >&2; exit 1; fi
    if [ "$MODE" = large-pr ]; then for i in {1..301}; do echo "generated/$i.lock.yml"; done; fi
    if [ "$MODE" != no-tests ]; then
      printf '%s\n' pkg/example_test.go
      if [ "$TEST_COUNT" = 2 ]; then printf '%s\n' 'scripts/a test.test.cjs'; fi
    fi ;;
  "diff base-42...HEAD --no-ext-diff --no-color")
    if [ "$MODE" = fail-diff ]; then
      printf 'diff --git a/pkg/example_test.go b/pkg/example_test.go\n+partial\n'
      echo 'fatal: fixture diff failure' >&2; exit 1
    fi
    cat "$FIXTURE/diff" ;;
  "diff base-42...HEAD --numstat -- :"*)
    if [ "$MODE" = fail-metrics ]; then exit 1; fi
    printf '1\t1\tpkg/example_test.go\n'
    if [ "$TEST_COUNT" = 2 ] && [ "$MODE" != inconsistent-metrics ]; then printf '1\t1\tscripts/a test.test.cjs\n'; fi ;;
  "diff base-42...HEAD --numstat"|"diff base-42...HEAD --diff-filter=A --name-only") exit 0 ;;
  *) echo "Unexpected git arguments: $*" >&2; exit 1 ;;
esac
`), 0o700))
			if tc.cache {
				for _, file := range []string{"test-diff.txt", "test-files.txt", "diff-numstat.txt", "go-new-test-funcs.txt"} {
					require.NoError(t, os.WriteFile(filepath.Join(agent, file), []byte("stale evidence\n"), 0o600))
				}
				require.NoError(t, os.WriteFile(filepath.Join(agent, "test-data-head-sha.txt"), []byte("head-42\n"), 0o600))
				number := 99
				if tc.mode == "fallback-cache" {
					number = 42
					require.NoError(t, os.WriteFile(filepath.Join(agent, "test-prefetch-unavailable.txt"), []byte("previous failure"), 0o600))
				}
				require.NoError(t, os.WriteFile(filepath.Join(agent, "pr-meta.json"),
					[]byte(fmt.Sprintf(`{"number":%d,"headRefOid":"head-42","files":[]}`, number)), 0o600))
			}
			command := exec.Command("bash", "-c", strings.ReplaceAll(script, "/tmp/gh-aw/agent", agent))
			command.Env = []string{
				"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
				"FIXTURE=" + dir, "MODE=" + tc.mode, "PR_NUMBER=42", "PR_HEAD_SHA=head-42",
				"EXPR_GITHUB_EVENT_PULL_REQUEST_BASE_SHA=base-42", "TMPDIR=" + dir,
			}
			if strings.Contains(tc.diff, "+js behavior") {
				command.Env = append(command.Env, "TEST_COUNT=2")
			} else {
				command.Env = append(command.Env, "TEST_COUNT=1")
			}
			if tc.mode == "slash-command" {
				command.Env = append(command.Env, "PR_HEAD_SHA=", "EXPR_GITHUB_EVENT_PULL_REQUEST_BASE_SHA=")
			}
			output, err := command.CombinedOutput()
			require.NoError(t, err, "%s", output)
			assert.NoFileExists(t, filepath.Join(agent, "test-diff-analysis.txt"))
			read := func(file string) string {
				t.Helper()
				data, readErr := os.ReadFile(filepath.Join(agent, file))
				require.NoError(t, readErr)
				return string(data)
			}
			if tc.unavailable != "" {
				assert.Contains(t, read("test-prefetch-unavailable.txt"), tc.unavailable)
				assert.Empty(t, read("test-diff.txt"))
				assert.NoFileExists(t, filepath.Join(agent, "test-data-head-sha.txt"))
				if tc.mode == "fail-diff" {
					assert.Contains(t, string(output), "fatal: fixture diff failure", "Diff stderr must remain visible")
				}
				return
			}
			assert.NoFileExists(t, filepath.Join(agent, "test-prefetch-unavailable.txt"))
			assert.Equal(t, "head-42\n", read("test-data-head-sha.txt"))
			actual := read("test-diff.txt")
			if tc.mode == "no-tests" {
				assert.Empty(t, actual)
				assert.Empty(t, read("go-new-test-funcs.txt"))
			} else {
				assert.Contains(t, actual, "1\t1\tpkg/example_test.go\n")
				if strings.Contains(tc.diff, "+js behavior") {
					assert.Contains(t, actual, "1\t1\tscripts/a test.test.cjs\n")
					assert.Contains(t, string(output), "Pre-fetched 2 test files")
					assert.Contains(t, read("js-new-test-funcs.txt"), `+  it("added behavioral test", () => {`)
					assert.Contains(t, read("js-new-test-funcs.txt"), `+  it.each([`)
					assert.Equal(t, "added behavioral test assertions=1 errors=1 mocks=1\n"+
						"tabbed test assertions=1 errors=0 mocks=0\n"+
						"unindented test assertions=1 errors=1 mocks=0\n"+
						"parameterized test %s assertions=1 errors=0 mocks=0\n"+
						"inline case %s assertions=1 errors=0 mocks=0\n", read("js-test-stats.txt"))
				}
				assert.NotContains(t, actual, "+go behavior")
				assert.NotContains(t, actual, "+js behavior")
				assert.NotContains(t, actual, "non-test")
				assert.NotContains(t, actual, "documentation")
				assert.NotContains(t, actual, "stale evidence")
			}
		})
	}
}

func TestPonytailPrefetchDiffEvidence(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "ponytail-reviewer.md"))
	require.NoError(t, err)
	document, err := aw.Parse(string(content))
	require.NoError(t, err)
	step := document.Frontmatter["pre-agent-steps"].([]any)[0].(map[string]any)
	script := step["run"].(string)
	dir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		output, runErr := cmd.CombinedOutput()
		require.NoError(t, runErr, "%s", output)
		return strings.TrimSpace(string(output))
	}
	runGit("init", "-q")
	runGit("config", "user.email", "test@example.invalid")
	runGit("config", "user.name", "Test")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source.go"), []byte("before\n"), 0o600))
	runGit("add", ".")
	runGit("commit", "-qm", "base")
	base := runGit("rev-parse", "HEAD")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source.go"), []byte("after\n"), 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "generated"), 0o755))
	for i := range 301 {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "generated", fmt.Sprintf("%d.lock.yml", i)), []byte("generated\n"), 0o600))
	}
	runGit("add", ".")
	runGit("commit", "-qm", "head")
	head := runGit("rev-parse", "HEAD")
	bin := filepath.Join(dir, "bin")
	agent := filepath.Join(dir, "agent")
	require.NoError(t, os.Mkdir(bin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "gh"), []byte(`#!/bin/bash
if [ "$*" = "pr view 42 --json baseRefOid,headRefOid" ]; then
  printf '{"baseRefOid":"%s","headRefOid":"%s"}\n' "$BASE" "$HEAD"
elif [ "$*" = "pr view 42 --json headRefOid --jq .headRefOid" ]; then
  echo "$FINAL_HEAD"
else
  exit 1
fi
`), 0o700))
	for _, tc := range []struct {
		name, base, expectedHead, finalHead, unavailable string
	}{
		{name: "large PR", base: base, expectedHead: head, finalHead: head},
		{name: "missing history", base: strings.Repeat("0", 40), expectedHead: head, finalHead: head, unavailable: "local base history"},
		{name: "stale checkout", base: base, expectedHead: base, finalHead: head, unavailable: "checkout"},
		{name: "head changed", base: base, expectedHead: head, finalHead: base, unavailable: "head changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("bash", "-c", strings.ReplaceAll(script, "/tmp/gh-aw/agent", agent))
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"PR_NUMBER=42", "PR_HEAD_SHA="+tc.expectedHead, "BASE="+tc.base, "HEAD="+head, "FINAL_HEAD="+tc.finalHead)
			output, runErr := cmd.CombinedOutput()
			require.NoError(t, runErr, "%s", output)
			if tc.unavailable != "" {
				marker, readErr := os.ReadFile(filepath.Join(agent, "ponytail-diff-unavailable.txt"))
				require.NoError(t, readErr)
				assert.Contains(t, string(marker), tc.unavailable)
				assert.NoFileExists(t, filepath.Join(agent, "ponytail-diff.patch"))
				return
			}
			assert.NoFileExists(t, filepath.Join(agent, "ponytail-diff-unavailable.txt"))
			diff, readErr := os.ReadFile(filepath.Join(agent, "ponytail-diff.patch"))
			require.NoError(t, readErr)
			assert.Contains(t, string(diff), "+after")
			assert.NotContains(t, string(diff), ".lock.yml")
		})
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source.go"), []byte(strings.Repeat("changed\n", 2100)), 0o600))
	runGit("add", ".")
	runGit("commit", "-qm", "oversized")
	largeHead := runGit("rev-parse", "HEAD")
	cmd := exec.Command("bash", "-c", strings.ReplaceAll(script, "/tmp/gh-aw/agent", agent))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"PR_NUMBER=42", "PR_HEAD_SHA="+largeHead, "BASE="+base, "HEAD="+largeHead, "FINAL_HEAD="+largeHead)
	output, runErr := cmd.CombinedOutput()
	require.NoError(t, runErr, "%s", output)
	marker, err := os.ReadFile(filepath.Join(agent, "ponytail-diff-unavailable.txt"))
	require.NoError(t, err)
	assert.Contains(t, string(marker), "2000-line")
	assert.NoFileExists(t, filepath.Join(agent, "ponytail-diff.patch"))
}

func TestImpeccableSkillsReviewerHasDeterministicSkillSelectionGuidance(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	workflowPath := filepath.Join(repoRoot, ".github", "workflows", "impeccable-skills-reviewer.md")
	content, err := os.ReadFile(workflowPath)
	require.NoError(t, err, "Should read impeccable-skills-reviewer workflow")

	text := string(content)
	assert.Regexp(t, `(?m)^\s+- pbakaus/impeccable/\.agents/skills/impeccable@[0-9a-f]{40}$`, text, "Impeccable reviewer should install the pinned skill")
	assert.Contains(t, text, "using the first matching row", "Impeccable reviewer should select modes deterministically")
	assert.Contains(t, text, "`tests_only`")
	assert.Contains(t, text, "`bug_fix`")
	assert.Contains(t, text, "`new_feature`")
	assert.Contains(t, text, "`refactor_cleanup`")
	assert.Contains(t, text, "`documentation`")
	assert.Contains(t, text, "`mixed_unclear`")
	assert.Contains(t, text, "Select 1–2 Impeccable modes", "Impeccable reviewer should limit selected modes")
	assert.Contains(t, text, "If the Impeccable skill cannot be found or read, do not abort", "Impeccable reviewer should continue when skill discovery fails")
}

func TestMattPocockSkillsReviewerCompletionContract(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	if err != nil {
		t.Skipf("Skipping test: not in a git repository: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "mattpocock-skills-reviewer.md"))
	require.NoError(t, err)

	prefix, _, found := strings.Cut(string(content), "<!-- instruction-prefix-end -->")
	require.True(t, found, "Completion rules must be in the self-contained instruction prefix")
	require.LessOrEqual(t, len(prefix)+len("<!-- instruction-prefix-end -->"), 7500)
	guardrail := "Use pre-fetched PR data exclusively; do not call GitHub PR-data tools, including any GitHub MCP tools for PR data, `gh pr diff`, `gh pr view`, or `get_review_comments`."
	assert.Contains(t, prefix, guardrail)
	assert.Equal(t, 1, strings.Count(string(content), guardrail))
	for _, path := range []string{"/tmp/gh-aw/agent/pr-meta.json", "/tmp/gh-aw/agent/pr-diff.patch", "/tmp/gh-aw/agent/pr-review-comments.json"} {
		assert.Contains(t, string(content), path)
	}
	assert.Contains(t, prefix, "A completed review is successful with `APPROVE`, `COMMENT`, or `REQUEST_CHANGES`.")
	assert.Contains(t, prefix, "Author changes requested by the review are follow-up work, not an incomplete review.")
	assert.Contains(t, prefix, "After queuing the required inline comments and exactly one overall review, finish normally; no extra terminal signal is needed.")
	assert.Contains(t, prefix, "a successful CLI call is not proof of GitHub publication. Publication failures must remain failures.")
	assert.Contains(t, prefix, "Use `report_incomplete` only when even a partial review cannot be queued: missing essential evidence, stale-head rejection, tool/authentication/timeout failures, or external blockers.")
	assert.Contains(t, prefix, "Never call `report_incomplete` merely because findings require author fixes, tests fail in the reviewed PR, or the review requests changes.")
}

func TestMattPocockSkillsReviewerOutputBudget(t *testing.T) {
	t.Parallel()
	repoRoot, err := gitutil.FindGitRoot()
	require.NoError(t, err)
	content, err := os.ReadFile(filepath.Join(repoRoot, ".github", "workflows", "mattpocock-skills-reviewer.md"))
	require.NoError(t, err)

	text := string(content)
	prefix, _, found := strings.Cut(text, "<!-- instruction-prefix-end -->")
	require.True(t, found)
	assert.Contains(t, prefix, "create-pull-request-review-comment:\n    max: 5")
	assert.Contains(t, prefix, "at most 5 inline comments of at most 600 characters each")
	assert.Contains(t, prefix, "overall review of at most 1,500 characters")
	assert.Contains(t, prefix, "Before queuing comments and again before `submit_pull_request_review`")
	assert.Contains(t, prefix, "verify each inline comment maps to a changed line in the pre-fetched patch")
	assert.Contains(t, prefix, "submit a shorter `COMMENT` review with only verified findings, explicitly identifying unreviewed scope and uncertainty")
	assert.Contains(t, prefix, "Never approve a partial review.")
	_, publication, found := strings.Cut(text, "## skill: `review-publication`")
	require.True(t, found)
	assert.Contains(t, publication, "at most 5 high-impact comments, at most 600 characters each")
	assert.Contains(t, publication, "overall body is at most 1,500 characters")
}

func assertSubstringsInOrder(t *testing.T, text string, substrings []string, msgAndArgs ...any) {
	t.Helper()

	searchFrom := 0
	for _, substring := range substrings {
		relativeIndex := -1
		if searchFrom <= len(text) {
			relativeIndex = strings.Index(text[searchFrom:], substring)
		}
		require.NotEqual(t, -1, relativeIndex, msgAndArgs...)
		index := searchFrom + relativeIndex
		searchFrom = index + len(substring)
	}
}
