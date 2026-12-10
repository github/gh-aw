//go:build !integration

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoutingHistoryBranchName(t *testing.T) {
	t.Parallel()

	maxID := strings.Repeat("a", 100)
	for _, tc := range []struct {
		name string
		id   string
		want string
	}{
		{name: "100 bytes", id: maxID, want: "memory/adaptive-routing/" + maxID},
		{name: "101 bytes", id: maxID + "a"},
		{name: "lock suffix", id: "triage.lock"},
		{name: "valid dotted ID", id: "Triage-v2.daily_1", want: "memory/adaptive-routing/Triage-v2.daily_1"},
		{name: "consecutive dots", id: "triage..daily"},
		{name: "trailing dot", id: "triage."},
		{name: "leading dash", id: "-triage"},
		{name: "leading dot", id: ".triage"},
		{name: "path", id: "ops/triage"},
		{name: "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := RoutingHistoryBranchName(tc.id)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.want != "", ok)
		})
	}
}

// routingLearningSource is a routed Copilot workflow (the implicit cost/auto default),
// triggered as on gives and with extra frontmatter.
func routingLearningSource(on, extra string) string {
	return "---\non:" + on + "\npermissions:\n  contents: read\nengine: copilot\n" + extra + "---\nTriage the newest issue.\n"
}

type routingLearningCompilation struct {
	lock string
	data *WorkflowData
	err  error
}

// compileRoutingLearning compiles source as .github/workflows/triage.md with an
// optional aw.json and any other files.
func compileRoutingLearning(t *testing.T, source, repoConfig string, files map[string]string) routingLearningCompilation {
	t.Helper()
	root := t.TempDir()
	workflowPath := filepath.Join(root, ".github", "workflows", "triage.md")
	all := map[string]string{".github/workflows/triage.md": source}
	if repoConfig != "" {
		all[RepoConfigFileName] = repoConfig
	}
	maps.Copy(all, files)
	for name, content := range all {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	compiler := NewCompiler(WithNoEmit(true))
	compiler.gitRoot = root
	var result routingLearningCompilation
	testutil.CaptureStderr(t, func() {
		result.data, result.err = compiler.ParseWorkflowFile(workflowPath)
		if result.err == nil {
			result.lock, result.err = compiler.CompileToYAML(result.data, workflowPath)
		}
	})
	return result
}

func lockJobs(t *testing.T, lock string) map[string]map[string]any {
	t.Helper()
	var workflow struct {
		Jobs map[string]map[string]any `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(lock), &workflow))
	return workflow.Jobs
}

func stepEnv(t *testing.T, job map[string]any, id string) map[string]any {
	t.Helper()
	for _, step := range job["steps"].([]any) {
		if step := step.(map[string]any); step["id"] == id {
			return step["env"].(map[string]any)
		}
	}
	t.Fatalf("step %s not found", id)
	return nil
}

func TestRoutingLearningObserveAddsWriterAndJudge(t *testing.T) {
	off := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", ""), "", nil)
	require.NoError(t, off.err)
	on := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", ""), `{"model_routing": {"learning": "observe"}}`, nil)
	require.NoError(t, on.err)
	require.Equal(t, "observe", on.data.RoutingLearningMode)
	require.Nil(t, on.data.RepoMemoryConfig)
	require.NotContains(t, off.lock, "push_routing_history")
	assert.NotContains(t, on.lock, "push_repo_memory")
	assert.NotContains(t, on.lock, "repo_memory_prompt")
	assert.NotContains(t, on.lock, "/tmp/gh-aw/repo-memory")

	offJobs, onJobs := lockJobs(t, off.lock), lockJobs(t, on.lock)
	writer, added := onJobs[pushRoutingHistoryJobName]
	require.True(t, added)
	delete(onJobs, pushRoutingHistoryJobName)
	assert.NotContains(t, offJobs, "evals")
	assert.NotContains(t, onJobs, "push_evals_state")
	assert.Contains(t, onJobs["conclusion"]["needs"], "evals")
	conclusion := extractJobSection(on.lock, "conclusion")
	assert.Contains(t, conclusion, "Download evals artifact")
	assert.Contains(t, conclusion, "GH_AW_EVALS_AIC: ${{ needs.evals.outputs.aic }}")
	delete(onJobs, "evals")
	// Opting in emits the prepare step (with its explore outputs and AWF adaptiveSummaryFile)
	// and the fallback artifact upload on the agent job; nothing else in the workflow changes.
	onAgentSteps := onJobs["agent"]["steps"].([]any)
	filteredSteps := make([]any, 0, len(onAgentSteps))
	foundPrepare := false
	foundFallback := false
	for _, raw := range onAgentSteps {
		step, ok := raw.(map[string]any)
		if !ok {
			filteredSteps = append(filteredSteps, raw)
			continue
		}
		if step["id"] == prepareRoutingHistoryStepID {
			foundPrepare = true
			continue
		}
		if step["name"] == "Upload agent output fallback artifact" {
			foundFallback = true
			continue
		}
		filteredSteps = append(filteredSteps, raw)
	}
	require.True(t, foundPrepare, "observe on AWF v0.29.24+ must emit the prepare_routing_history step")
	require.True(t, foundFallback, "observe must emit the fallback artifact upload when no explicit safe-outputs are declared")
	onJobs["agent"]["steps"] = filteredSteps
	onAgentOutputs := onJobs["agent"]["outputs"].(map[string]any)
	assert.Equal(t, "${{ steps.prepare_routing_history.outcome == 'skipped' && 'false' || steps.prepare_routing_history.outputs.routing_learning_explore_allowed }}", onAgentOutputs["routing_learning_explore_allowed"])
	assert.Equal(t, "${{ steps.prepare_routing_history.outputs.routing_learning_explore_reason }}", onAgentOutputs["routing_learning_explore_reason"])
	delete(onAgentOutputs, "routing_learning_explore_allowed")
	delete(onAgentOutputs, "routing_learning_explore_reason")
	// The agent execution step adds adaptiveSummaryFile inside awf-config.json (and preserves ${RUNNER_TEMP} expansion).
	assert.Contains(t, on.lock, "adaptiveSummaryFile")
	assert.Contains(t, on.lock, "awf-routing-learning-summary.json")
	assert.Contains(t, on.lock, `node "${RUNNER_TEMP}/gh-aw/actions/patch_awf_routing_summary.cjs" "${RUNNER_TEMP}/gh-aw/awf-config.json"`+"\n          unset GH_AW_ROUTING_SUMMARY_FILE")
	assert.NotContains(t, on.lock, "node -e 'const fs=require", "routing summary patching must use the checked-in helper, not inline node code")
	assert.NotContains(t, off.lock, "patch_awf_routing_summary.cjs")
	assert.NotContains(t, off.lock, "adaptiveSummaryFile")
	assert.NotContains(t, off.lock, prepareRoutingHistoryStepID)
	// No other jobs change apart from the conclusion job's evals consumption.
	for _, jobs := range []map[string]map[string]any{offJobs, onJobs} {
		delete(jobs, "conclusion")
	}
	delete(offJobs, "agent")
	delete(onJobs, "agent")
	assert.Equal(t, offJobs, onJobs, "observe must not change any other job")

	assert.Equal(t, []any{"activation", "agent", "conclusion"}, writer["needs"])
	assert.Equal(t, "always() && needs.agent.result != 'skipped'", writer["if"])
	assert.Equal(t, map[string]any{"actions": "read", "contents": "write"}, writer["permissions"])
	assert.NotContains(t, writer, "concurrency")
	env := stepEnv(t, writer, "push_routing_history")
	assert.Equal(t, "triage", env["GH_AW_ROUTING_WORKFLOW"])
	assert.Equal(t, "observe", env["GH_AW_ROUTING_MODE"])
	assert.Equal(t, "copilot", env["GH_AW_ROUTING_ENGINE"])
	assert.Equal(t, "cost", env["GH_AW_ROUTING_GOAL"])
	assert.Equal(t, "${{ needs.agent.outputs.routing_learning_explore_allowed }}", env["GH_AW_ROUTING_EXPLORE_ALLOWED"])
	assert.Equal(t, "${{ needs.agent.outputs.routing_learning_explore_reason }}", env["GH_AW_ROUTING_EXPLORE_REASON"])
	assert.NotContains(t, env, "GH_AW_ROUTING_LEVEL", "a compile-time level shares records across levels")
	assert.Equal(t, "/tmp/gh-aw/usage/aw_session.jsonl", env["GH_AW_ROUTING_SESSION_FILE"])
	assert.Regexp(t, `^[0-9a-f]{64}:[0-9a-f]{64}$`, env["GH_AW_ROUTING_GENERATION"])
	assert.Equal(t, on.data.RoutingFrontmatterHash+":"+on.data.BodyHash, env["GH_AW_ROUTING_GENERATION"])
}

func TestRoutingLearningRunTimeLevelHasItsOwnScope(t *testing.T) {
	compiled := compileRoutingLearning(t, routingLearningSource("\n  workflow_dispatch:\n    inputs:\n      level:\n        type: string", "model: ${{ inputs.level }}\nmodel-routing:\n  learning: observe\n"), "", nil)
	require.NoError(t, compiled.err)
	require.True(t, isModelRoutingDynamic(compiled.data))
	env := stepEnv(t, lockJobs(t, compiled.lock)[pushRoutingHistoryJobName], "push_routing_history")
	assert.Equal(t, "${{ needs.activation.outputs.model-routing-mode }}", env["GH_AW_ROUTING_LEVEL"])
}

func TestRoutingLearningSettingPrecedence(t *testing.T) {
	observeDefault := &RepoConfig{RoutingLearning: "observe"}
	tests := []struct {
		name        string
		frontmatter map[string]any
		imported    string
		repo        *RepoConfig
		want        routingLearningSetting
	}{
		{name: "off by default", want: routingLearningSetting{}},
		{name: "repository default", repo: observeDefault, want: routingLearningSetting{mode: "observe"}},
		{name: "import beats the repository default", imported: "false", repo: observeDefault, want: routingLearningSetting{explicit: true}},
		{name: "import opts in", imported: `"observe"`, want: routingLearningSetting{mode: "observe", explicit: true}},
		{name: "workflow false beats an import", frontmatter: map[string]any{"model-routing": map[string]any{"learning": false}}, imported: `"observe"`, repo: observeDefault, want: routingLearningSetting{explicit: true}},
		{name: "workflow opts in", frontmatter: map[string]any{"model-routing": map[string]any{"learning": "observe"}}, want: routingLearningSetting{mode: "observe", explicit: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveRoutingLearningSetting(tt.frontmatter, tt.imported, tt.repo)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRoutingLearningFromAnImport(t *testing.T) {
	compiled := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", "imports: [shared/off.md, shared/observe.md]\n"), `{"model_routing":{"learning":"observe"}}`, map[string]string{
		".github/workflows/shared/off.md":     "---\nmodel-routing:\n  learning: false\n---\nDo not record.\n",
		".github/workflows/shared/observe.md": "---\nmodel-routing:\n  learning: observe\n---\nRecord the ordinary pick.\n",
	})
	require.NoError(t, compiled.err)
	assert.True(t, isModelRoutingEnabled(compiled.data))
	assert.NotContains(t, lockJobs(t, compiled.lock), pushRoutingHistoryJobName, "the first import opts out despite the later opt-ins")
}

func TestRoutingLearningComposesWithShortlist(t *testing.T) {
	for _, tc := range []struct{ name, local, imported string }{
		{"same block", "  allowed-models: [gpt-5.6-luna]\n  learning: observe\n", ""},
		{"imported learning", "  allowed-models: [gpt-5.6-luna]\n", "  learning: observe\n"},
		{"imported shortlist", "  learning: observe\n", "  allowed-models: [gpt-5.6-luna]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "model: router/balanced\nmodel-routing:\n" + tc.local
			var files map[string]string
			if tc.imported != "" {
				config += "imports: [shared/routing.md]\n"
				files = map[string]string{".github/workflows/shared/routing.md": "---\nmodel-routing:\n" + tc.imported + "---\n"}
			}
			got := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", config), "", files)
			require.NoError(t, got.err)
			require.Equal(t, []string{"gpt-5.6-luna"}, got.data.EngineConfig.ModelRouting.AllowedModels)
			require.Contains(t, lockJobs(t, got.lock), pushRoutingHistoryJobName)
		})
	}
}

func TestRoutingLearningFalsePreservesImplicitRouting(t *testing.T) {
	got := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", "model-routing:\n  learning: false\n"), `{"model_routing":{"learning":"observe"}}`, nil)
	require.NoError(t, got.err)
	require.True(t, isModelRoutingEnabled(got.data))
	require.NotContains(t, lockJobs(t, got.lock), pushRoutingHistoryJobName)
}

func TestRoutingLearningIneligibleWorkflows(t *testing.T) {
	tests := []struct {
		name        string
		on          string
		frontmatter string
		reason      string
	}{
		{name: "fixed model", frontmatter: "model: gpt-5.4\n", reason: "its primary model is not chosen by model routing"},
		{name: "routing turned off", frontmatter: "model-routing: false\n", reason: "its primary model is not chosen by model routing"},
		// Each caller numbers its own runs, so their runs cannot share one history.
		{name: "reusable workflow", on: " workflow_call", reason: "reusable workflows (on: workflow_call) are not supported"},
		// Review triggers execute from the PR branch and remain excluded from routing history.
		{name: "pull_request_review only", on: "\n  pull_request_review:\n    types: [submitted]", reason: "pull request triggers (pull_request_review) run from the pull request branch and are excluded from routing history"},
		{name: "pull_request_review_comment only", on: "\n  pull_request_review_comment:\n    types: [created]", reason: "pull request triggers (pull_request_review_comment) run from the pull request branch and are excluded from routing history"},
		// pull_request-only workflows pinning an older AWF without pre-run preparation remain excluded.
		{name: "pull_request only with older AWF", on: " pull_request", frontmatter: "sandbox:\n  agent:\n    version: v0.29.23\n", reason: "pull request triggers (pull_request) require AWF v0.29.24 or newer"},
		// Comment-memory without explicit safe-outputs leaves SafeOutputs nil, so no conclusion job is emitted.
		{name: "no conclusion job", frontmatter: "tools:\n  comment-memory: true\n", reason: "the workflow has no conclusion job to publish the run's unified session"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			on := tt.on
			if on == "" {
				on = " workflow_dispatch"
			}
			explicit := compileRoutingLearning(t, routingLearningSource(on, tt.frontmatter+"imports: [shared/observe.md]\n"), "", map[string]string{
				".github/workflows/shared/observe.md": "---\nmodel-routing:\n  learning: observe\n---\n",
			})
			require.ErrorContains(t, explicit.err, tt.reason)
			defaulted := compileRoutingLearning(t, routingLearningSource(on, tt.frontmatter), `{"model_routing": {"learning": "observe"}}`, nil)
			require.NoError(t, defaulted.err, "a repository default skips the workflow silently")
			assert.NotContains(t, defaulted.lock, pushRoutingHistoryJobName)
		})
	}
}

func TestRoutingLearningObserveWithoutRepoMemory(t *testing.T) {
	source := "---\non: workflow_dispatch\npermissions:\n  issues: read\nengine: copilot\nmodel: router/balanced\nmodel-routing:\n  learning: observe\n---\nTriage the newest issue.\n"
	compiled := compileRoutingLearning(t, source, "", nil)
	require.NoError(t, compiled.err)
	require.Equal(t, "observe", compiled.data.RoutingLearningMode)
	require.Nil(t, compiled.data.RepoMemoryConfig)

	jobs := lockJobs(t, compiled.lock)
	require.Contains(t, jobs, pushRoutingHistoryJobName)
	assert.NotContains(t, jobs, "push_repo_memory")
	assert.NotContains(t, compiled.lock, "repo_memory_prompt")
	assert.NotContains(t, compiled.lock, "/tmp/gh-aw/repo-memory")

	agentPerms := jobs["agent"]["permissions"].(map[string]any)
	assert.Equal(t, "read", agentPerms["contents"])
	assert.NotContains(t, agentPerms, "actions", "queued observe does not need actions: read")
}

func TestRoutingLearningRejectsUnsupportedSyntax(t *testing.T) {
	for _, tt := range []struct{ config, diagnostic string }{
		{"adaptive-routing: observe", "Unknown property: adaptive-routing"},
		{"model-routing: {learning: live}", "'learning': value must be one of"},
		{"model-routing: {learning: {mode: live, tests: shadow}}", "'learning': value must be one of"},
		{"model-routing: {}", "minProperties: got 0, want 1"},
	} {
		t.Run(tt.config, func(t *testing.T) {
			got := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", tt.config+"\n"), "", nil)
			require.ErrorContains(t, got.err, tt.diagnostic)
			imported := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", "imports: [shared/config.md]\n"), "", map[string]string{
				".github/workflows/shared/config.md": "---\n" + tt.config + "\n---\n",
			})
			require.ErrorContains(t, imported.err, tt.diagnostic)
		})
	}
}

func TestRoutingLearningRejectsRemovedOptOutInMarkdownImport(t *testing.T) {
	// Ordinary Markdown imports allow unrelated frontmatter. Ignoring this old opt-out
	// would let the repository default start recording the workflow instead.
	got := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", "imports: [../prompts/triage.md]\n"), `{"model_routing":{"learning":"observe"}}`, map[string]string{
		".github/prompts/triage.md": "---\nadaptive-routing: false\n---\nTriage an issue.\n",
	})
	require.ErrorContains(t, got.err, "adaptive-routing is no longer supported; set learning under model-routing instead")
}

func TestRepoMemoryCannotWriteTheRoutingHistories(t *testing.T) {
	for _, memory := range []string{
		"tools:\n  repo-memory:\n    branch-name: memory/adaptive-routing/triage\n",
		// The root itself would block every history branch.
		"tools:\n  repo-memory:\n    branch-name: memory/adaptive-routing\n",
	} {
		source := routingLearningSource(" workflow_dispatch", memory)
		require.ErrorContains(t, compileRoutingLearning(t, source, "", nil).err, "memory/adaptive-routing/ is reserved for adaptive routing histories")
	}
}

func TestLoadRepoConfig_RoutingLearning(t *testing.T) {
	root := t.TempDir()
	writeAWJSON(t, root, `{"model_routing": {"learning": "observe"}}`)
	config, err := LoadRepoConfig(root)
	require.NoError(t, err)
	assert.Equal(t, "observe", config.RoutingLearning)

	writeAWJSON(t, root, `{"model_routing": {"learning": true}}`)
	config, err = LoadRepoConfig(root)
	require.NoError(t, err)
	assert.Equal(t, "live", config.RoutingLearning)

	writeAWJSON(t, root, `{"model_routing": {"learning": false}}`)
	config, err = LoadRepoConfig(root)
	require.NoError(t, err)
	assert.Empty(t, config.RoutingLearning)

	for _, invalid := range []string{`{"adaptive_routing":"observe"}`, `{"model_routing":{"learning":"live"}}`, `{"model_routing":{"allowed-models":["small"]}}`} {
		writeAWJSON(t, root, invalid)
		_, err = LoadRepoConfig(root)
		require.Error(t, err, invalid)
	}
}

func TestRoutingLearningLiveCompileAndPrepare(t *testing.T) {
	source := strings.Replace(
		routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: true\n"),
		"permissions:\n  contents: read\n",
		"permissions:\n  issues: read\n",
		1,
	)
	compiled := compileRoutingLearning(t, source, "", nil)
	require.NoError(t, compiled.err)
	require.Equal(t, "live", compiled.data.RoutingLearningMode)
	require.Nil(t, compiled.data.RepoMemoryConfig)

	jobs := lockJobs(t, compiled.lock)
	assert.NotContains(t, jobs, "push_repo_memory")
	assert.NotContains(t, compiled.lock, "repo_memory_prompt")
	assert.NotContains(t, compiled.lock, "/tmp/gh-aw/repo-memory")
	agentJob := jobs["agent"]
	require.NotNil(t, agentJob)
	perms := agentJob["permissions"].(map[string]any)
	assert.Equal(t, "read", perms["contents"])
	assert.Equal(t, "read", perms["actions"])

	prepEnv := stepEnv(t, agentJob, prepareRoutingHistoryStepID)
	assert.Equal(t, "triage", prepEnv["GH_AW_ROUTING_WORKFLOW"])
	assert.Equal(t, "live", prepEnv["GH_AW_ROUTING_MODE"])
	assert.Equal(t, "balanced", prepEnv["GH_AW_ROUTING_LEVEL"])
	assert.Equal(t, "queued", prepEnv["GH_AW_ROUTING_CONCURRENCY_MODE"])
	assert.NotContains(t, prepEnv["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"], routingLearningMaxRunTimePlaceholder)
	assert.Equal(t, "${{ runner.temp }}/awf-routing-learning-summary.json", prepEnv["GH_AW_ROUTING_SUMMARY_FILE"])
	assert.NotContains(t, prepEnv, "GH_AW_ROUTING_DYNAMIC_LEVEL")

	writerEnv := stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")
	assert.Equal(t, "live", writerEnv["GH_AW_ROUTING_MODE"])
	assert.Equal(t, "${{ needs.agent.outputs.routing_learning_explore_allowed }}", writerEnv["GH_AW_ROUTING_EXPLORE_ALLOWED"])
	assert.Equal(t, "${{ needs.agent.outputs.routing_learning_explore_reason }}", writerEnv["GH_AW_ROUTING_EXPLORE_REASON"])

	// Overlapping trigger (issues) classifies concurrency as overlapping.
	overlapping := compileRoutingLearning(t, routingLearningSource("\n  issues:\n    types: [opened]", "model: router/balanced\nmodel-routing:\n  learning: true\n"), "", nil)
	require.NoError(t, overlapping.err)
	overlapPrep := stepEnv(t, lockJobs(t, overlapping.lock)["agent"], prepareRoutingHistoryStepID)
	assert.Equal(t, "overlapping", overlapPrep["GH_AW_ROUTING_CONCURRENCY_MODE"])
}

func TestRoutingLearningOlderAWFPinDegradesToObserveWithoutSummary(t *testing.T) {
	// v0.29.23 supports ordinary routing endpoints and fallback (v0.29.21+), but predates the
	// v0.29.24 simplified adaptive selector so live learning degrades to observe without summaries
	// while ordinary routing endpoints stay intact.
	for _, tc := range []struct {
		engine        string
		pinnedVersion string
	}{
		{engine: "copilot", pinnedVersion: "v0.29.20"},
		{engine: "copilot", pinnedVersion: "v0.29.23"},
		{engine: "pi", pinnedVersion: "v0.29.23"},
	} {
		t.Run(tc.engine+"/"+tc.pinnedVersion, func(t *testing.T) {
			source := strings.Replace(
				routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: true\nsandbox:\n  agent:\n    version: "+tc.pinnedVersion+"\n"),
				"engine: copilot\n",
				"engine: "+tc.engine+"\n",
				1,
			)
			root := t.TempDir()
			workflowPath := filepath.Join(root, ".github", "workflows", "triage.md")
			require.NoError(t, os.MkdirAll(filepath.Dir(workflowPath), 0o755))
			require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o600))

			compiler := NewCompiler(WithNoEmit(true))
			compiler.gitRoot = root
			var (
				data *WorkflowData
				lock string
				err  error
			)
			stderr := testutil.CaptureStderr(t, func() {
				data, err = compiler.ParseWorkflowFile(workflowPath)
				if err == nil {
					lock, err = compiler.CompileToYAML(data, workflowPath)
				}
			})
			require.NoError(t, err)
			assert.Equal(t, "observe", data.RoutingLearningMode, "older AWF pin must downgrade live learning to observe")
			assert.Contains(t, stderr, "model-routing.learning: true requires AWF v0.29.24 or newer")
			assert.Contains(t, stderr, "running triage in observe mode without overriding the pinned firewall version")
			assert.NotContains(t, lock, prepareRoutingHistoryStepID)
			assert.NotContains(t, lock, "adaptiveSummaryFile")
			assert.Contains(t, lock, tc.pinnedVersion, "explicit older AWF pin must never be overridden")
			assert.Equal(t, tc.engine, stepEnv(t, lockJobs(t, lock)[pushRoutingHistoryJobName], "push_routing_history")["GH_AW_ROUTING_ENGINE"])
			if tc.pinnedVersion == "v0.29.23" {
				assert.True(t, apiProxySupportsRoutingEndpoints(data), "v0.29.23 must retain ordinary routing endpoints and fallback")
				assert.False(t, apiProxySupportsRoutingLearning(data), "v0.29.23 must fail the v0.29.24 learning gate")
			}
		})
	}
}

func TestRoutingLearningPullRequestTriggerWarning(t *testing.T) {
	compileWithStderr := func(t *testing.T, onSection, frontmatter, repoCfg string) (*WorkflowData, string, int, error) {
		t.Helper()
		root := t.TempDir()
		if repoCfg != "" {
			cfgPath := filepath.Join(root, ".github", "workflows", "aw.json")
			require.NoError(t, os.MkdirAll(filepath.Dir(cfgPath), 0o755))
			require.NoError(t, os.WriteFile(cfgPath, []byte(repoCfg), 0o600))
		}
		workflowPath := filepath.Join(root, ".github", "workflows", "reviewer.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(workflowPath), 0o755))
		require.NoError(t, os.WriteFile(workflowPath, []byte(routingLearningSource(onSection, frontmatter)), 0o600))

		compiler := NewCompiler(WithNoEmit(true))
		compiler.gitRoot = root
		var (
			data *WorkflowData
			err  error
		)
		stderr := testutil.CaptureStderr(t, func() {
			data, err = compiler.ParseWorkflowFile(workflowPath)
			if err == nil {
				_, err = compiler.CompileToYAML(data, workflowPath)
			}
		})
		return data, stderr, compiler.GetWarningCount(), err
	}

	t.Run("pull_request alone and mixed compile without warning on current AWF", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			onSection   string
			frontmatter string
			repoCfg     string
			wantMode    string
		}{
			{
				name:        "pull_request only observe",
				onSection:   "\n  pull_request:\n    types: [ready_for_review]",
				frontmatter: "model: router/economy\nmodel-routing:\n  learning: observe\n",
				wantMode:    "observe",
			},
			{
				name:        "pull_request only live",
				onSection:   "\n  pull_request:\n    types: [opened]",
				frontmatter: "model: router/balanced\nmodel-routing:\n  learning: true\n",
				wantMode:    "live",
			},
			{
				name:        "pull_request only repo default",
				onSection:   "\n  pull_request:\n    types: [opened]",
				frontmatter: "model: router/economy\n",
				repoCfg:     `{"model_routing":{"learning":"observe"}}`,
				wantMode:    "observe",
			},
			{
				name:        "mixed pull_request and workflow_dispatch",
				onSection:   "\n  pull_request:\n    types: [ready_for_review]\n  workflow_dispatch:",
				frontmatter: "model: router/economy\nmodel-routing:\n  learning: observe\n",
				wantMode:    "observe",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				data, stderr, warnings, err := compileWithStderr(t, tc.onSection, tc.frontmatter, tc.repoCfg)
				require.NoError(t, err)
				assert.Equal(t, tc.wantMode, data.RoutingLearningMode)
				assert.NotContains(t, stderr, "skips")
				assert.Zero(t, warnings)
			})
		}
	})

	t.Run("mixed pull_request_review warns when explicit but stays silent under repo default", func(t *testing.T) {
		data, stderr, warnings, err := compileWithStderr(t,
			"\n  pull_request:\n    types: [ready_for_review]\n  pull_request_review:\n    types: [submitted]",
			"model: router/economy\nmodel-routing:\n  learning: observe\n",
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, "observe", data.RoutingLearningMode)
		assert.Contains(t, stderr, "model-routing.learning on reviewer skips pull_request_review runs")
		assert.NotContains(t, stderr, "skips pull_request,")
		assert.Positive(t, warnings)

		defData, defStderr, _, defErr := compileWithStderr(t,
			"\n  pull_request:\n    types: [ready_for_review]\n  pull_request_review:\n    types: [submitted]",
			"model: router/economy\n",
			`{"model_routing":{"learning":"observe"}}`,
		)
		require.NoError(t, defErr)
		assert.Equal(t, "observe", defData.RoutingLearningMode)
		assert.NotContains(t, defStderr, "skips")
	})

	t.Run("mixed pull_request on older AWF warns and gates out pull_request", func(t *testing.T) {
		data, stderr, warnings, err := compileWithStderr(t,
			"\n  pull_request:\n    types: [opened]\n  workflow_dispatch:",
			"model: router/economy\nmodel-routing:\n  learning: observe\nsandbox:\n  agent:\n    version: v0.29.23\n",
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, "observe", data.RoutingLearningMode)
		assert.Contains(t, stderr, "skips pull_request runs because pull_request learning requires AWF v0.29.24 or newer")
		assert.Positive(t, warnings)
	})

	t.Run("pull_request_target compiles without warning", func(t *testing.T) {
		data, stderr, _, err := compileWithStderr(t,
			"\n  pull_request_target:\n    types: [opened]",
			"checkout: false\nmodel: router/economy\nmodel-routing:\n  learning: observe\n",
			"",
		)
		require.NoError(t, err)
		assert.Equal(t, "observe", data.RoutingLearningMode)
		assert.NotContains(t, stderr, "skips")
	})
}

func TestRoutingLearningMaxRunTimeMinutes(t *testing.T) {
	// Standard chain with literal TimeoutMinutesExpression ("60", "10") as the compiler emits:
	// agent (60) -> detection (10) -> safe_outputs (45) -> conclusion (default 360) -> push_routing_history (10) = 485.
	standard := map[string]*Job{
		"activation":           {Name: "activation", TimeoutMinutes: 5},
		"agent":                {Name: "agent", Needs: []string{"activation"}, TimeoutMinutesExpression: "60"},
		"detection":            {Name: "detection", Needs: []string{"agent"}, TimeoutMinutesExpression: "10"},
		"safe_outputs":         {Name: "safe_outputs", Needs: []string{"agent", "detection"}, TimeoutMinutes: 45},
		"conclusion":           {Name: "conclusion", Needs: []string{"agent", "detection", "safe_outputs"}},
		"push_routing_history": {Name: "push_routing_history", Needs: []string{"activation", "agent", "conclusion"}, TimeoutMinutes: 10},
	}
	assert.Equal(t, 485, routingLearningMaxRunTimeMinutes(standard))

	// With untimeouted evals -> push_evals_state -> conclusion: 60 + 10 + 360 + 360 + 360 + 10 = 1160.
	withEvals := maps.Clone(standard)
	withEvals["evals"] = &Job{Name: "evals", Needs: []string{"agent", "detection"}}
	withEvals["push_evals_state"] = &Job{Name: "push_evals_state", Needs: []string{"evals"}}
	withEvals["conclusion"] = &Job{Name: "conclusion", Needs: []string{"agent", "detection", "safe_outputs", "push_evals_state"}}
	assert.Equal(t, 1160, routingLearningMaxRunTimeMinutes(withEvals))
}

func TestRoutingLearningPreservesExplicitPermissionDenialsAndRuntimeBypass(t *testing.T) {
	// Explicit actions: none on live learning must fail compilation rather than widening the agent token.
	deniedLive := strings.Replace(
		routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: true\n"),
		"permissions:\n  contents: read\n",
		"permissions:\n  contents: read\n  actions: none\n",
		1,
	)
	require.ErrorContains(t, compileRoutingLearning(t, deniedLive, "", nil).err, "permissions.actions: none conflicts with routing learning")

	// Inherited aw.json default skips a workflow with explicit permissions: {} silently without widening.
	deniedDefault := strings.Replace(
		routingLearningSource(" workflow_dispatch", ""),
		"permissions:\n  contents: read\n",
		"permissions: {}\n",
		1,
	)
	got := compileRoutingLearning(t, deniedDefault, `{"model_routing":{"learning":true}}`, nil)
	require.NoError(t, got.err)
	assert.Empty(t, got.data.RoutingLearningMode)
	assert.NotContains(t, got.lock, prepareRoutingHistoryStepID)

	// Inherited aw.json default skips a workflow with explicit jobs.agent.permissions.actions: none without widening.
	agentDenied := routingLearningSource(" workflow_dispatch", "jobs:\n  agent:\n    permissions:\n      actions: none\n")
	agentDeniedGot := compileRoutingLearning(t, agentDenied, `{"model_routing":{"learning":true}}`, nil)
	require.NoError(t, agentDeniedGot.err)
	assert.Empty(t, agentDeniedGot.data.RoutingLearningMode)
	assert.NotContains(t, agentDeniedGot.lock, prepareRoutingHistoryStepID)

	// Runtime-guarded implicit routing wires GH_AW_ROUTING_ENABLED to both prepare and writer steps.
	guarded := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", "model-routing:\n  learning: true\n"), "", nil)
	require.NoError(t, guarded.err)
	jobs := lockJobs(t, guarded.lock)
	assert.Equal(t, "${{ needs.activation.outputs.model-routing == 'true' && 'true' || 'false' }}", stepEnv(t, jobs["agent"], prepareRoutingHistoryStepID)["GH_AW_ROUTING_ENABLED"])
	assert.Equal(t, "${{ needs.activation.outputs.model-routing == 'true' && 'true' || 'false' }}", stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")["GH_AW_ROUTING_ENABLED"])
}

func TestRoutingLearningWindowsPrepareUsesRuntimeRunnerTempAndFinalizedTimeouts(t *testing.T) {
	// Windows prepare step must resolve setup_globals and prepare_routing_history via process.env.RUNNER_TEMP
	// and gh-aw-setup/actions rather than interpolating ${{ runner.temp }} inside a JS string literal.
	winSrc := routingLearningSource(" workflow_dispatch", "runs-on: windows-latest\nmodel: router/balanced\nmodel-routing:\n  learning: true\n")
	winCompiled := compileRoutingLearning(t, winSrc, "", nil)
	require.NoError(t, winCompiled.err)
	winJobs := lockJobs(t, winCompiled.lock)
	var prepScript string
	for _, raw := range winJobs["agent"]["steps"].([]any) {
		step := raw.(map[string]any)
		if step["id"] == prepareRoutingHistoryStepID {
			prepScript = step["with"].(map[string]any)["script"].(string)
			break
		}
	}
	require.NotEmpty(t, prepScript)
	assert.Contains(t, prepScript, "path.join(process.env.RUNNER_TEMP, 'gh-aw-setup', 'actions')")
	assert.NotContains(t, prepScript, "${{ runner.temp }}")

	// Finalized max run time must reflect runner-capped timeouts (e.g. ubuntu-slim safe_outputs = 15m)
	// and post-finalize detection edges on custom jobs.
	withSafeOutputs := routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: true\ntools:\n  repo-memory: true\nsafe-outputs:\n  add-comment: {}\n")
	soCompiled := compileRoutingLearning(t, withSafeOutputs, "", nil)
	require.NoError(t, soCompiled.err)
	soJobs := lockJobs(t, soCompiled.lock)
	assert.Contains(t, soJobs, "push_repo_memory")
	assert.Contains(t, soJobs, pushRoutingHistoryJobName)
	soPrepEnv := stepEnv(t, soJobs["agent"], prepareRoutingHistoryStepID)
	safeOutputsTimeout := soJobs["safe_outputs"]["timeout-minutes"]
	require.EqualValues(t, 15, safeOutputsTimeout, "API-only safe_outputs on ubuntu-slim should be capped at 15 minutes")
	// agent (60) -> detection (10) -> safe_outputs (15, capped from 45) -> push_repo_memory (10) -> conclusion (360) -> push_routing_history (10) = 465.
	assert.Equal(t, "465", soPrepEnv["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])

	withCustom := routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: true\nsafe-outputs:\n  add-comment: {}\njobs:\n  follow_up:\n    runs-on: ubuntu-latest\n    needs: [agent]\n    timeout-minutes: 90\n    steps:\n      - run: echo ok\n")
	customCompiled := compileRoutingLearning(t, withCustom, "", nil)
	require.NoError(t, customCompiled.err)
	customJobs := lockJobs(t, customCompiled.lock)
	assert.Contains(t, customJobs["follow_up"]["needs"], "detection")
	customPrepEnv := stepEnv(t, customJobs["agent"], prepareRoutingHistoryStepID)
	// guardCustomJobDetection wires follow_up behind detection, so critical path includes detection (10) + follow_up (90):
	// agent (60) -> detection (10) -> follow_up (90) -> conclusion (360) -> push_routing_history (10) = 530.
	assert.Equal(t, "530", customPrepEnv["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])

	// Execution step binds GH_AW_ROUTING_SUMMARY_FILE from the trusted prepare output,
	// ignoring any spoofed value (including case variants) in sandbox.agent.env.
	spoofSrc := routingLearningSource(" workflow_dispatch", "strict: false\nruns-on: windows-latest\nmodel: router/balanced\nmodel-routing:\n  learning: true\nsandbox:\n  agent:\n    env:\n      GH_AW_ROUTING_SUMMARY_FILE: /tmp/spoofed.json\n      gh_aw_routing_summary_file: /tmp/lower-spoofed.json\n")
	spoofCompiled := compileRoutingLearning(t, spoofSrc, "", nil)
	require.NoError(t, spoofCompiled.err)
	assert.Contains(t, spoofCompiled.lock, "GH_AW_ROUTING_SUMMARY_FILE: ${{ steps.prepare_routing_history.outputs.routing_learning_summary_file }}")
	assert.NotContains(t, spoofCompiled.lock, "/tmp/spoofed.json")
	assert.NotContains(t, spoofCompiled.lock, "gh_aw_routing_summary_file")

	// --use-samples replays omit both live prepare and push_routing_history so replays never increment unexplained.
	samplesRoot := t.TempDir()
	samplesPath := filepath.Join(samplesRoot, ".github", "workflows", "triage.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(samplesPath), 0o755))
	require.NoError(t, os.WriteFile(samplesPath, []byte(routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: true\n")), 0o600))
	samplesCompiler := NewCompiler(WithNoEmit(true))
	samplesCompiler.gitRoot = samplesRoot
	samplesCompiler.SetUseSamples(true)
	var (
		samplesData *WorkflowData
		samplesLock string
		samplesErr  error
	)
	testutil.CaptureStderr(t, func() {
		samplesData, samplesErr = samplesCompiler.ParseWorkflowFile(samplesPath)
		if samplesErr == nil {
			samplesLock, samplesErr = samplesCompiler.CompileToYAML(samplesData, samplesPath)
		}
	})
	require.NoError(t, samplesErr)
	assert.NotContains(t, samplesLock, prepareRoutingHistoryStepID)
	assert.NotContains(t, samplesLock, "adaptiveSummaryFile")
	assert.NotContains(t, lockJobs(t, samplesLock), pushRoutingHistoryJobName)

	// Scalar concurrency form (`concurrency: gh-aw-${{ github.workflow }}`) classifies as queued,
	// allowing queued observe even with explicit actions: none.
	scalarConc := &WorkflowData{Concurrency: "concurrency: gh-aw-${{ github.workflow }}"}
	assert.Equal(t, "queued", routingLearningConcurrencyMode(scalarConc))
	scalarObserve := strings.Replace(
		routingLearningSource(" workflow_dispatch", "concurrency: gh-aw-${{ github.workflow }}\nmodel: router/balanced\nmodel-routing:\n  learning: observe\n"),
		"permissions:\n  contents: read\n",
		"permissions:\n  contents: read\n  actions: none\n",
		1,
	)
	scalarCompiled := compileRoutingLearning(t, scalarObserve, "", nil)
	require.NoError(t, scalarCompiled.err)
	assert.Equal(t, "queued", stepEnv(t, lockJobs(t, scalarCompiled.lock)["agent"], prepareRoutingHistoryStepID)["GH_AW_ROUTING_CONCURRENCY_MODE"])
}

func TestRoutingLearningDryRunOmitsWriterJob(t *testing.T) {
	root := t.TempDir()
	workflowPath := filepath.Join(root, ".github", "workflows", "triage.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(workflowPath), 0o755))
	require.NoError(t, os.WriteFile(workflowPath, []byte(routingLearningSource(" workflow_dispatch", "model-routing:\n  learning: observe\n")), 0o600))

	compiler := NewCompiler(WithNoEmit(true))
	compiler.gitRoot = root
	for _, dryRun := range []bool{true, false} {
		compiler.SetDryRun(dryRun)
		var (
			data *WorkflowData
			lock string
			err  error
		)
		testutil.CaptureStderr(t, func() {
			data, err = compiler.ParseWorkflowFile(workflowPath)
			if err == nil {
				lock, err = compiler.CompileToYAML(data, workflowPath)
			}
		})
		require.NoError(t, err)
		assert.Equal(t, "observe", data.RoutingLearningMode, "dry-run compilation must not mutate parsed WorkflowData")
		jobs := lockJobs(t, lock)
		if dryRun {
			assert.NotContains(t, jobs, pushRoutingHistoryJobName, "dry-run compilation must omit push_routing_history rather than leaving a skipped job")
			assert.NotContains(t, lock, pushRoutingHistoryJobName)
		} else {
			assert.Contains(t, jobs, pushRoutingHistoryJobName, "normal compilation after dry-run must restore push_routing_history")
		}
	}

	// Repository-default opt-in via aw.json is also omitted under --dry-run.
	defaultRoot := t.TempDir()
	writeAWJSON(t, defaultRoot, `{"model_routing": {"learning": "observe"}}`)
	defaultPath := filepath.Join(defaultRoot, ".github", "workflows", "triage.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(defaultPath), 0o755))
	require.NoError(t, os.WriteFile(defaultPath, []byte(routingLearningSource(" workflow_dispatch", "")), 0o600))
	defaultCompiler := NewCompiler(WithNoEmit(true))
	defaultCompiler.gitRoot = defaultRoot
	defaultCompiler.SetDryRun(true)
	var (
		defaultData *WorkflowData
		defaultLock string
		err         error
	)
	testutil.CaptureStderr(t, func() {
		defaultData, err = defaultCompiler.ParseWorkflowFile(defaultPath)
		if err == nil {
			defaultLock, err = defaultCompiler.CompileToYAML(defaultData, defaultPath)
		}
	})
	require.NoError(t, err)
	assert.Equal(t, "observe", defaultData.RoutingLearningMode)
	assert.NotContains(t, lockJobs(t, defaultLock), pushRoutingHistoryJobName)

	// Validation of ineligible explicit learning settings still runs under --dry-run.
	invalidPath := filepath.Join(root, ".github", "workflows", "invalid.md")
	invalidSource := routingLearningSource(" workflow_dispatch", "model: gpt-5.4\nmodel-routing:\n  learning: observe\n")
	require.NoError(t, os.WriteFile(invalidPath, []byte(invalidSource), 0o600))
	compiler.SetDryRun(true)
	testutil.CaptureStderr(t, func() {
		_, err = compiler.ParseWorkflowFile(invalidPath)
	})
	require.ErrorContains(t, err, "its primary model is not chosen by model routing")
}

func TestPushRoutingHistoryOTLPConclusionWiring(t *testing.T) {
	compileMode := func(t *testing.T, mode ActionMode) map[string]any {
		t.Helper()
		root := t.TempDir()
		workflowPath := filepath.Join(root, ".github", "workflows", "triage.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(workflowPath), 0o755))
		require.NoError(t, os.WriteFile(workflowPath, []byte(routingLearningSource(" workflow_dispatch", "model-routing:\n  learning: observe\n")), 0o600))
		compiler := NewCompiler(WithNoEmit(true), WithVersion("1.0.0"))
		compiler.gitRoot = root
		compiler.SetActionMode(mode)
		var (
			data *WorkflowData
			lock string
			err  error
		)
		testutil.CaptureStderr(t, func() {
			data, err = compiler.ParseWorkflowFile(workflowPath)
			if err == nil {
				lock, err = compiler.CompileToYAML(data, workflowPath)
			}
		})
		require.NoError(t, err)
		writer, ok := lockJobs(t, lock)[pushRoutingHistoryJobName]
		require.True(t, ok, "push_routing_history job must be present")
		return writer
	}

	findStep := func(t *testing.T, steps []any, name string) (int, map[string]any) {
		t.Helper()
		for i, raw := range steps {
			step := raw.(map[string]any)
			if step["name"] == name {
				return i, step
			}
		}
		return -1, nil
	}

	t.Run("script mode appends Clean Scripts with job status", func(t *testing.T) {
		writer := compileMode(t, ActionModeScript)
		steps := writer["steps"].([]any)

		downloadIdx, download := findStep(t, steps, "Download usage artifact")
		require.GreaterOrEqual(t, downloadIdx, 0)
		assert.Nil(t, download["continue-on-error"], "a failed usage artifact download must fail the job")

		pushIdx, push := findStep(t, steps, "Record the run in the routing history")
		require.Greater(t, pushIdx, downloadIdx)
		assert.Nil(t, push["if"], "push step must be skipped when artifact download fails")

		cleanIdx, clean := findStep(t, steps, "Clean Scripts")
		require.Equal(t, len(steps)-1, cleanIdx, "Clean Scripts must be the final step")
		assert.Equal(t, "always()", clean["if"])
		assert.Contains(t, clean["run"], "actions/setup/clean.sh")
		cleanEnv := clean["env"].(map[string]any)
		assert.Equal(t, "${{ github.job }}", cleanEnv["INPUT_JOB_NAME"])
		assert.Equal(t, "${{ job.status }}", cleanEnv["GH_AW_JOB_RESULT"])
		assert.Equal(t, "copilot", cleanEnv["GH_AW_INFO_ENGINE_ID"])

		recordIdx, _ := findStep(t, steps, "Record job result for OTLP")
		assert.Equal(t, -1, recordIdx, "script mode must not emit action-mode job-result export")
	})

	for _, mode := range []ActionMode{ActionModeDev, ActionModeRelease, ActionModeAction} {
		t.Run("action mode "+mode.String()+" passes job status to post-hook without duplicate conclusion emitter", func(t *testing.T) {
			writer := compileMode(t, mode)
			steps := writer["steps"].([]any)

			setupIdx, setup := findStep(t, steps, "Setup Scripts")
			require.GreaterOrEqual(t, setupIdx, 0)
			assert.NotEmpty(t, setup["uses"], "action mode must use the setup action so its post-hook runs")

			downloadIdx, download := findStep(t, steps, "Download usage artifact")
			require.Greater(t, downloadIdx, setupIdx)
			assert.Nil(t, download["continue-on-error"], "a failed usage artifact download must fail the job")

			pushIdx, push := findStep(t, steps, "Record the run in the routing history")
			require.Greater(t, pushIdx, downloadIdx)
			assert.Nil(t, push["if"], "push step must be skipped when artifact download fails")

			recordIdx, record := findStep(t, steps, "Record job result for OTLP")
			require.Equal(t, len(steps)-1, recordIdx, "Record job result for OTLP must be the final step")
			assert.Equal(t, "always()", record["if"])
			assert.Equal(t, true, record["continue-on-error"])
			assert.Equal(t, "bash", record["shell"])
			recordEnv := record["env"].(map[string]any)
			assert.Equal(t, "${{ job.status }}", recordEnv["GH_AW_JOB_RESULT"])
			assert.Contains(t, record["run"], `echo "GH_AW_JOB_RESULT=${GH_AW_JOB_RESULT}" >> "$GITHUB_ENV"`)
			assert.NotContains(t, record["run"], "action_conclusion_otlp.cjs", "must rely on setup post-hook rather than emitting a duplicate conclusion span")

			if mode == ActionModeDev {
				restoreIdx, _ := findStep(t, steps, "Restore actions folder")
				require.Greater(t, restoreIdx, pushIdx)
				assert.Greater(t, recordIdx, restoreIdx, "job result export must run after Restore actions folder in dev mode")
			}

			cleanIdx, _ := findStep(t, steps, "Clean Scripts")
			assert.Equal(t, -1, cleanIdx, "action mode must not emit script-mode Clean Scripts")
		})
	}
}

func TestRoutingLearningGenerationHashExcludesTierAndLearning(t *testing.T) {
	generationFromLock := func(t *testing.T, lock string) string {
		t.Helper()
		jobs := lockJobs(t, lock)
		prepareGen := stepEnv(t, jobs["agent"], prepareRoutingHistoryStepID)["GH_AW_ROUTING_GENERATION"].(string)
		pushGen := stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")["GH_AW_ROUTING_GENERATION"].(string)
		judgeGen := stepEnv(t, jobs["evals"], "routing_judge")["GH_AW_ROUTING_GENERATION"].(string)
		require.Regexp(t, `^[0-9a-f]{64}:[0-9a-f]{64}$`, prepareGen)
		assert.Equal(t, prepareGen, pushGen, "prepare and push steps must share GH_AW_ROUTING_GENERATION")
		assert.Equal(t, prepareGen, judgeGen, "prepare and judge steps must share GH_AW_ROUTING_GENERATION")
		return prepareGen
	}

	base := compileRoutingLearning(t,
		routingLearningSource(" workflow_dispatch", "model: router/economy\nmodel-routing:\n  learning: observe\n"),
		"", nil)
	require.NoError(t, base.err)
	baseGen := generationFromLock(t, base.lock)

	for _, tc := range []struct {
		name       string
		source     string
		repoConfig string
	}{
		{
			name:   "upgrade economy to balanced",
			source: routingLearningSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  learning: observe\n"),
		},
		{
			name:   "upgrade economy to robust and enable live learning",
			source: routingLearningSource(" workflow_dispatch", "model: router/robust\nmodel-routing:\n  learning: true\n"),
		},
		{
			name:   "switch to router auto tier",
			source: routingLearningSource(" workflow_dispatch", "model: router\nmodel-routing:\n  learning: true\n"),
		},
		{
			name:       "implicit routing with repo-default observe",
			source:     routingLearningSource(" workflow_dispatch", ""),
			repoConfig: `{"model_routing":{"learning":"observe"}}`,
		},
		{
			name:   "engine.model router tier",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine:\n  id: copilot\n  model: router/balanced\nmodel-routing:\n  learning: true\n---\nTriage the newest issue.\n",
		},
	} {
		t.Run("preserves generation on "+tc.name, func(t *testing.T) {
			compiled := compileRoutingLearning(t, tc.source, tc.repoConfig, nil)
			require.NoError(t, compiled.err)
			assert.Equal(t, baseGen, generationFromLock(t, compiled.lock))
			assert.NotEqual(t, base.data.FrontmatterHash, compiled.data.FrontmatterHash, "lockfile frontmatter hash must still change")
		})
	}

	for _, tc := range []struct {
		name   string
		source string
	}{
		{
			name:   "prompt body edit",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n---\nTriage the newest issue and label bugs.\n",
		},
		{
			name:   "permissions edit",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\n  issues: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  learning: observe\n---\nTriage the newest issue.\n",
		},
		{
			name:   "tools edit",
			source: routingLearningSource(" workflow_dispatch", "tools:\n  bash: [\"echo\"]\nmodel: router/economy\nmodel-routing:\n  learning: observe\n"),
		},
		{
			name:   "safe-outputs edit",
			source: routingLearningSource(" workflow_dispatch", "safe-outputs:\n  add-comment: {}\nmodel: router/economy\nmodel-routing:\n  learning: observe\n"),
		},
		{
			name:   "engine edit",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine:\n  id: claude\n  model-provider: github\nmodel: router/economy\nmodel-routing:\n  learning: observe\n---\nTriage the newest issue.\n",
		},
		{
			name:   "model-routing.allowed-models edit",
			source: routingLearningSource(" workflow_dispatch", "model: router/economy\nmodel-routing:\n  learning: observe\n  allowed-models: [gpt-5.6-luna]\n"),
		},
		{
			name:   "models.blocked edit",
			source: routingLearningSource(" workflow_dispatch", "model: router/economy\nmodel-routing:\n  learning: observe\nmodels:\n  blocked: [claude-opus-*]\n"),
		},
	} {
		t.Run("starts new generation on "+tc.name, func(t *testing.T) {
			compiled := compileRoutingLearning(t, tc.source, "", nil)
			require.NoError(t, compiled.err)
			assert.NotEqual(t, baseGen, generationFromLock(t, compiled.lock))
		})
	}
}

func TestRoutingLearningRequiresAWFConfig(t *testing.T) {
	compiled := compileRoutingLearning(t, routingLearningSource(" workflow_dispatch", "model-routing:\n  learning: true\n"), "", nil)
	require.NoError(t, compiled.err)
	require.True(t, shouldEmitRoutingLearningSummaryFile(compiled.data))

	compiled.data.EngineConfig.FallbackModels = []string{"gpt-5.4"}
	_, err := buildAWFCommandConfigSetup(AWFCommandConfig{EngineName: "copilot", WorkflowData: compiled.data})
	require.ErrorContains(t, err, "routing learning requires an AWF config")

	compiled.data.RoutingLearningMode = ""
	setup, err := buildAWFCommandConfigSetup(AWFCommandConfig{EngineName: "copilot", WorkflowData: compiled.data})
	require.NoError(t, err)
	require.Empty(t, setup)
}

func TestRoutingLearningPiEngine(t *testing.T) {
	piSource := func(engineBlock, extra string) string {
		return "---\non: workflow_dispatch\npermissions:\n  contents: read\n" + engineBlock + extra + "---\nTriage the newest issue.\n"
	}

	t.Run("eligible pi workflows compile for live, observe, and aw.json defaults", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			engineBlock string
			extra       string
			repoConfig  string
			wantMode    string
		}{
			{
				name:        "explicit live with engine string",
				engineBlock: "engine: pi\n",
				extra:       "model: router/balanced\nmodel-routing:\n  learning: true\n",
				wantMode:    "live",
			},
			{
				name:        "explicit observe with engine object and github provider",
				engineBlock: "engine:\n  id: pi\n  model-provider: github\n",
				extra:       "model-routing:\n  learning: observe\n",
				wantMode:    "observe",
			},
			{
				name:        "repository default includes implicit routed pi",
				engineBlock: "engine: pi\n",
				repoConfig:  `{"model_routing": {"learning": "observe"}}`,
				wantMode:    "observe",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				compiled := compileRoutingLearning(t, piSource(tc.engineBlock, tc.extra), tc.repoConfig, nil)
				require.NoError(t, compiled.err)
				require.Equal(t, tc.wantMode, compiled.data.RoutingLearningMode)

				jobs := lockJobs(t, compiled.lock)
				require.Contains(t, jobs, "evals")
				require.Contains(t, jobs, pushRoutingHistoryJobName)

				prepEnv := stepEnv(t, jobs["agent"], prepareRoutingHistoryStepID)
				assert.Equal(t, "pi", prepEnv["GH_AW_ROUTING_ENGINE"])
				assert.Equal(t, tc.wantMode, prepEnv["GH_AW_ROUTING_MODE"])

				execEnv := stepEnv(t, jobs["agent"], "agentic_execution")
				assert.Equal(t, "${{ steps.prepare_routing_history.outputs.routing_learning_summary_file }}", execEnv["GH_AW_ROUTING_SUMMARY_FILE"])

				writerEnv := stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")
				assert.Equal(t, "pi", writerEnv["GH_AW_ROUTING_ENGINE"])
				assert.Equal(t, tc.wantMode, writerEnv["GH_AW_ROUTING_MODE"])
			})
		}
	})

	t.Run("ineligible pi workflows remain rejected on opt-in and skipped under repository defaults", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			extra  string
			reason string
		}{
			{
				name:   "fixed model",
				extra:  "model: gpt-5.4\n",
				reason: "its primary model is not chosen by model routing",
			},
			{
				name:   "no conclusion job",
				extra:  "tools:\n  comment-memory: true\n",
				reason: "the workflow has no conclusion job to publish the run's unified session",
			},
			{
				name:   "experiments",
				extra:  "experiments:\n  prompt: [a, b]\n",
				reason: "workflows that run experiments are not supported",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				explicit := compileRoutingLearning(t, piSource("engine: pi\n", tc.extra+"model-routing:\n  learning: observe\n"), "", nil)
				require.ErrorContains(t, explicit.err, tc.reason)

				defaulted := compileRoutingLearning(t, piSource("engine: pi\n", tc.extra), `{"model_routing": {"learning": "observe"}}`, nil)
				require.NoError(t, defaulted.err)
				assert.Empty(t, defaulted.data.RoutingLearningMode)
				assert.NotContains(t, defaulted.lock, pushRoutingHistoryJobName)
			})
		}

		nonGitHub := compileRoutingLearning(t, piSource("engine:\n  id: pi\n  model-provider: anthropic\n", "model: router/balanced\nmodel-routing:\n  learning: true\n"), "", nil)
		require.ErrorContains(t, nonGitHub.err, "task-level model routing requires GitHub Copilot inference")

		unsupportedReason := routingLearningIneligibility(&WorkflowData{
			EngineConfig: &EngineConfig{
				ID:           "gemini",
				ModelRouting: &CopilotModelRoutingConfig{Goal: "cost", Mode: "balanced"},
			},
			WorkflowID:  "triage",
			SafeOutputs: &SafeOutputsConfig{},
		})
		assert.Contains(t, unsupportedReason, "recording routing history requires Copilot, Claude, Codex, or Pi")
	})

	t.Run("user engine.env and sandbox.agent.env cannot spoof summary path and host unsets it before awf", func(t *testing.T) {
		spoofSrc := piSource(
			"strict: false\nengine:\n  id: pi\n  env:\n    GH_AW_ROUTING_SUMMARY_FILE: /tmp/engine-spoof.json\n    gh_aw_routing_summary_file: /tmp/engine-lower.json\n",
			"model: router/balanced\nmodel-routing:\n  learning: true\nsandbox:\n  agent:\n    env:\n      GH_AW_ROUTING_SUMMARY_FILE: /tmp/agent-spoof.json\n      Gh_Aw_Routing_Summary_File: /tmp/agent-mixed.json\n",
		)
		compiled := compileRoutingLearning(t, spoofSrc, "", nil)
		require.NoError(t, compiled.err)

		jobs := lockJobs(t, compiled.lock)
		execEnv := stepEnv(t, jobs["agent"], "agentic_execution")
		assert.Equal(t, "${{ steps.prepare_routing_history.outputs.routing_learning_summary_file }}", execEnv["GH_AW_ROUTING_SUMMARY_FILE"])
		for k := range execEnv {
			if strings.EqualFold(k, "GH_AW_ROUTING_SUMMARY_FILE") {
				assert.Equal(t, "GH_AW_ROUTING_SUMMARY_FILE", k, "case-variant summary env key must not duplicate canonical binding")
			}
		}
		assert.NotContains(t, compiled.lock, "/tmp/engine-spoof.json")
		assert.NotContains(t, compiled.lock, "/tmp/engine-lower.json")
		assert.NotContains(t, compiled.lock, "/tmp/agent-spoof.json")
		assert.NotContains(t, compiled.lock, "/tmp/agent-mixed.json")

		var execRun string
		for _, raw := range jobs["agent"]["steps"].([]any) {
			step := raw.(map[string]any)
			if step["id"] == "agentic_execution" {
				execRun = step["run"].(string)
				break
			}
		}
		require.NotEmpty(t, execRun)
		patchLine := `node "${RUNNER_TEMP}/gh-aw/actions/patch_awf_routing_summary.cjs" "${RUNNER_TEMP}/gh-aw/awf-config.json"`
		unsetLine := "unset GH_AW_ROUTING_SUMMARY_FILE"
		patchIdx := strings.Index(execRun, patchLine)
		unsetIdx := strings.Index(execRun, unsetLine)
		awfIdx := strings.Index(execRun, "awf --config ")
		require.GreaterOrEqual(t, patchIdx, 0, "pi execution step must patch awf-config.json with the routing summary")
		require.Greater(t, unsetIdx, patchIdx, "host must unset GH_AW_ROUTING_SUMMARY_FILE right after patching awf-config.json")
		require.Greater(t, awfIdx, unsetIdx, "GH_AW_ROUTING_SUMMARY_FILE must be unset before invoking awf so the guest never receives it")
	})
}

func TestRoutingLearningPullRequestCurrentActivationSkipsPrepare(t *testing.T) {
	compiled := compileRoutingLearning(t,
		routingLearningSource("\n  pull_request:\n    types: [opened]\n  workflow_dispatch:\n  activation-context: current", "model: router/balanced\nmodel-routing:\n  learning: true\n"),
		"", nil)
	require.NoError(t, compiled.err)
	jobs := lockJobs(t, compiled.lock)
	for _, raw := range jobs["agent"]["steps"].([]any) {
		step := raw.(map[string]any)
		if step["id"] == prepareRoutingHistoryStepID {
			assert.Contains(t, step["if"], "github.event_name != 'pull_request'")
			assert.NotContains(t, step["if"], "github.run_attempt")
			assert.Contains(t, jobs["evals"]["if"], "needs.agent.outputs.routing_learning_trusted == 'true'")
			assert.Contains(t, jobs[pushRoutingHistoryJobName]["if"], "needs.agent.outputs.routing_learning_trusted == 'true'")
			return
		}
	}
	t.Fatal("non-PR runs must still have a routing preparation step")
}

func TestRoutingLearningPullRequestConditionsAndTrustWiring(t *testing.T) {
	findStep := func(t *testing.T, job map[string]any, idOrName string) (int, map[string]any) {
		t.Helper()
		for i, raw := range job["steps"].([]any) {
			step := raw.(map[string]any)
			if step["id"] == idOrName || step["name"] == idOrName {
				return i, step
			}
		}
		return -1, nil
	}

	compiled := compileRoutingLearning(t,
		routingLearningSource("\n  pull_request:\n    types: [opened, synchronize]", "model: router/balanced\nmodel-routing:\n  learning: true\n"),
		"", nil)
	require.NoError(t, compiled.err)
	jobs := lockJobs(t, compiled.lock)

	// 1. Pre-run prepare step is gated on attempt 1, same-repo, non-bot, default-base PRs.
	prepIdx, prepStep := findStep(t, jobs["agent"], prepareRoutingHistoryStepID)
	require.GreaterOrEqual(t, prepIdx, 0)
	prepIf, ok := prepStep["if"].(string)
	require.True(t, ok, "prepare step must have a workflow condition on pull_request workflows")
	assert.Contains(t, prepIf, "github.event_name != 'pull_request'")
	assert.Contains(t, prepIf, "github.run_attempt == '1'")
	assert.Contains(t, prepIf, "github.event.pull_request.head.repo.id == github.repository_id")
	assert.Contains(t, prepIf, "github.event.sender.type != 'Bot'")
	assert.Contains(t, prepIf, "github.event.pull_request.user.type != 'Bot'")
	assert.NotContains(t, prepIf, "dependabot[bot]")
	assert.Contains(t, prepIf, "github.event.pull_request.base.ref == github.event.repository.default_branch")

	// 2. Agent job exports routing_learning_trusted separately from routing_learning_explore_allowed.
	agentOutputs := jobs["agent"]["outputs"].(map[string]any)
	assert.Equal(t, "${{ steps.prepare_routing_history.outputs.routing_learning_trusted }}", agentOutputs["routing_learning_trusted"])
	assert.Contains(t, agentOutputs["routing_learning_explore_allowed"], "routing_learning_explore_allowed")

	// 3. Judge-only evals job skips ineligible or untrusted PRs.
	evalsIf := jobs["evals"]["if"].(string)
	assert.Contains(t, evalsIf, "github.event.pull_request.head.repo.id == github.repository_id")
	assert.Contains(t, evalsIf, "github.event.sender.type != 'Bot'")
	assert.Contains(t, evalsIf, "github.event.pull_request.user.type != 'Bot'")
	assert.Contains(t, evalsIf, "needs.agent.outputs.routing_learning_trusted == 'true'")

	// 4. push_routing_history skips ineligible or untrusted PRs, and verifies the lockfile before downloading artifacts.
	writer := jobs[pushRoutingHistoryJobName]
	writerIf := writer["if"].(string)
	assert.Contains(t, writerIf, "needs.agent.result != 'skipped'")
	assert.Contains(t, writerIf, "github.event.pull_request.head.repo.id == github.repository_id")
	assert.Contains(t, writerIf, "github.event.sender.type != 'Bot'")
	assert.Contains(t, writerIf, "github.event.pull_request.user.type != 'Bot'")
	assert.NotContains(t, writerIf, "dependabot[bot]")
	assert.Contains(t, writerIf, "github.event.pull_request.base.ref == github.event.repository.default_branch")
	assert.Contains(t, writerIf, "needs.agent.outputs.routing_learning_trusted == 'true'")

	verifyIdx, verifyStep := findStep(t, writer, verifyRoutingTrustStepID)
	downloadIdx, downloadStep := findStep(t, writer, "Download usage artifact")
	pushIdx, pushStep := findStep(t, writer, "push_routing_history")
	require.GreaterOrEqual(t, verifyIdx, 0)
	require.Greater(t, downloadIdx, verifyIdx, "lockfile verification must run before downloading artifacts")
	require.Greater(t, pushIdx, downloadIdx)
	assert.Equal(t, "github.event_name == 'pull_request'", verifyStep["if"])
	assert.Equal(t, "${{ needs.agent.outputs.routing_learning_trusted }}", verifyStep["env"].(map[string]any)["GH_AW_ROUTING_PR_TRUSTED"])
	assert.Equal(t, "github.event_name != 'pull_request' || steps.verify_routing_trust.outputs.verified == 'true'", downloadStep["if"])
	assert.Equal(t, "github.event_name != 'pull_request' || steps.verify_routing_trust.outputs.verified == 'true'", pushStep["if"])
	assert.Equal(t, "${{ needs.agent.outputs.routing_learning_trusted }}", pushStep["env"].(map[string]any)["GH_AW_ROUTING_PR_TRUSTED"])

	// 5. Mixed workflow evals + routing learning: workflow evals still run on agent success,
	// while failure-only judge runs and the routing_judge step are gated on PR eligibility.
	mixedEvals := compileRoutingLearning(t,
		routingLearningSource("\n  pull_request:\n    types: [opened]", "model: router/balanced\nmodel-routing:\n  learning: observe\nevals:\n  questions:\n    - id: q1\n      question: Did it review?\n"),
		"", nil)
	require.NoError(t, mixedEvals.err)
	mixedJobs := lockJobs(t, mixedEvals.lock)
	mixedEvalsIf := mixedJobs["evals"]["if"].(string)
	assert.Contains(t, mixedEvalsIf, "needs.agent.result == 'success'")
	assert.Contains(t, mixedEvalsIf, "needs.agent.result == 'failure' && (")
	_, judgeStep := findStep(t, mixedJobs["evals"], "routing_judge")
	require.NotNil(t, judgeStep)
	assert.Contains(t, judgeStep["if"], "needs.agent.outputs.routing_learning_trusted == 'true'")

	// 6. Mixed workflow pinning older AWF excludes pull_request completely from evals and writer.
	olderMixed := compileRoutingLearning(t,
		routingLearningSource("\n  pull_request:\n    types: [opened]\n  workflow_dispatch:", "model: router/balanced\nmodel-routing:\n  learning: observe\nsandbox:\n  agent:\n    version: v0.29.23\n"),
		"", nil)
	require.NoError(t, olderMixed.err)
	olderJobs := lockJobs(t, olderMixed.lock)
	assert.Contains(t, olderJobs[pushRoutingHistoryJobName]["if"], "github.event_name != 'pull_request'")
	assert.NotContains(t, olderJobs[pushRoutingHistoryJobName]["if"], "routing_learning_trusted")
	assert.Contains(t, olderJobs["evals"]["if"], "github.event_name != 'pull_request'")
}
