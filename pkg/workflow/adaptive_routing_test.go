//go:build !integration

package workflow

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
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

// adaptiveRoutingSource is a routed Copilot workflow (the implicit cost/auto default),
// triggered as on gives and with extra frontmatter.
func adaptiveRoutingSource(on, extra string) string {
	return "---\non:" + on + "\npermissions:\n  contents: read\nengine: copilot\n" + extra + "---\nTriage the newest issue.\n"
}

type adaptiveRoutingCompilation struct {
	lock   string
	data   *WorkflowData
	hashes *workflowHashes
	stderr string
	err    error
}

// compileAdaptiveRouting compiles source as .github/workflows/triage.md with an
// optional aw.json and any other files.
func compileAdaptiveRouting(t *testing.T, source, repoConfig string, files map[string]string) adaptiveRoutingCompilation {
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

	var result adaptiveRoutingCompilation
	result.stderr = testutil.CaptureStderr(t, func() {
		result.data, result.err = compiler.ParseWorkflowFile(workflowPath)
		if result.err == nil {
			run := compiler.testBuild(t, result.data, compiler.inputsFor(compiler.split, workflowPath))
			result.lock, result.err = run.compileToYAML(result.data)
			result.hashes = run.compileState.hashes
		}
	})
	return result
}

func TestAdaptiveRoutingAddsWriterAndJudge(t *testing.T) {
	off := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", ""), "", nil)
	require.NoError(t, off.err)
	on := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", ""), `{"model_routing": {"adaptive": true}}`, nil)
	require.NoError(t, on.err)
	require.False(t, on.data.ModelPolicy.AdaptiveSetting.Enabled, "repository default must not alter the declaration")
	require.Nil(t, on.data.EffectiveTools().Memory.Repo)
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
	require.True(t, foundPrepare, "adaptive routing must emit the prepare_routing_history step")
	require.True(t, foundFallback, "adaptive routing must emit the fallback artifact upload when no explicit safe-outputs are declared")
	onJobs["agent"]["steps"] = filteredSteps
	onAgentOutputs := onJobs["agent"]["outputs"].(map[string]any)
	assert.Equal(t, "${{ steps.prepare_routing_history.outcome == 'skipped' && 'false' || steps.prepare_routing_history.outputs.adaptive_routing_explore_allowed }}", onAgentOutputs["adaptive_routing_explore_allowed"])
	assert.Equal(t, "${{ steps.prepare_routing_history.outputs.adaptive_routing_explore_reason }}", onAgentOutputs["adaptive_routing_explore_reason"])
	delete(onAgentOutputs, "adaptive_routing_explore_allowed")
	delete(onAgentOutputs, "adaptive_routing_explore_reason")
	// The agent execution step adds adaptiveSummaryFile inside awf-config.json (and preserves ${RUNNER_TEMP} expansion).
	assert.Contains(t, on.lock, "adaptiveSummaryFile")
	assert.Contains(t, on.lock, "awf-adaptive-routing-summary.json")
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
	assert.Equal(t, offJobs, onJobs, "adaptive routing must not change any other job")

	assert.Equal(t, []any{"activation", "agent", "conclusion"}, writer["needs"])
	assert.Equal(t, "always() && needs.agent.result != 'skipped'", writer["if"])
	assert.Equal(t, map[string]any{"actions": "read", "contents": "write"}, writer["permissions"])
	assert.NotContains(t, writer, "concurrency")
	env := stepEnv(t, writer, "push_routing_history")
	assert.Equal(t, "triage", env["GH_AW_ROUTING_WORKFLOW"])
	assert.NotContains(t, on.lock, "GH_AW_ROUTING_MODE:")
	assert.NotContains(t, on.lock, "routing_learning_")
	assert.Equal(t, "copilot", env["GH_AW_ROUTING_ENGINE"])
	assert.Equal(t, "cost", env["GH_AW_ROUTING_GOAL"])
	assert.Equal(t, "${{ needs.agent.outputs.adaptive_routing_explore_allowed }}", env["GH_AW_ROUTING_EXPLORE_ALLOWED"])
	assert.Equal(t, "${{ needs.agent.outputs.adaptive_routing_explore_reason }}", env["GH_AW_ROUTING_EXPLORE_REASON"])
	assert.NotContains(t, env, "GH_AW_ROUTING_LEVEL", "a compile-time level shares records across levels")
	assert.Equal(t, "/tmp/gh-aw/usage/aw_session.jsonl", env["GH_AW_ROUTING_SESSION_FILE"])
	assert.Regexp(t, `^[0-9a-f]{64}:[0-9a-f]{64}$`, env["GH_AW_ROUTING_GENERATION"])
	require.NotNil(t, on.hashes)
	assert.Equal(t, on.hashes.routingFrontmatter+":"+on.hashes.body, env["GH_AW_ROUTING_GENERATION"])
}

func TestAdaptiveRoutingPreservesBuiltinPreStepSlot(t *testing.T) {
	source := adaptiveRoutingSource(" workflow_dispatch", `model-routing:
  adaptive: true
jobs:
  agent:
    setup-steps:
      - name: Custom setup
        run: echo setup
    pre-steps:
      - name: Custom pre-step
        run: echo pre
`)
	compiled := compileAdaptiveRouting(t, source, "", nil)
	require.NoError(t, compiled.err)

	agent := lockJobs(t, compiled.lock)["agent"]
	assertStepOrderInSection(t, extractJobSection(compiled.lock, "agent"),
		"name: Custom setup", "id: setup", "name: Custom pre-step", "id: "+prepareRoutingHistoryStepID)
	env := stepEnv(t, agent, prepareRoutingHistoryStepID)
	require.NotEmpty(t, env["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])
	for _, raw := range agent["steps"].([]any) {
		step := raw.(map[string]any)
		if step["id"] == prepareRoutingHistoryStepID {
			continue
		}
		if otherEnv, ok := step["env"].(map[string]any); ok {
			assert.NotContains(t, otherEnv, "GH_AW_ROUTING_MAX_RUN_TIME_MINUTES")
		}
	}
}

func TestAdaptiveRoutingRunTimeLevelHasItsOwnScope(t *testing.T) {
	compiled := compileAdaptiveRouting(t, adaptiveRoutingSource("\n  workflow_dispatch:\n    inputs:\n      level:\n        type: string", "model: ${{ inputs.level }}\nmodel-routing:\n  adaptive: true\n"), "", nil)
	require.NoError(t, compiled.err)
	require.True(t, isModelRoutingDynamic(workflowEngineSettings(compiled.data)))
	env := stepEnv(t, lockJobs(t, compiled.lock)[pushRoutingHistoryJobName], "push_routing_history")
	assert.Equal(t, "${{ needs.activation.outputs.model-routing-mode }}", env["GH_AW_ROUTING_LEVEL"])
}

func TestAdaptiveRoutingSettingPrecedence(t *testing.T) {
	enabledDefault := &RepoConfig{AdaptiveRouting: true}
	tests := []struct {
		name        string
		frontmatter map[string]any
		imported    *bool
		repo        *RepoConfig
		want        modelpolicy.AdaptiveSetting
	}{
		{name: "off by default", want: modelpolicy.AdaptiveSetting{}},
		{name: "repository default", repo: enabledDefault, want: modelpolicy.AdaptiveSetting{Enabled: true}},
		{name: "import beats the repository default", imported: new(false), repo: enabledDefault, want: modelpolicy.AdaptiveSetting{Explicit: true}},
		{name: "import opts in", imported: new(true), want: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true}},
		{name: "workflow false beats an import", frontmatter: map[string]any{"model-routing": map[string]any{"adaptive": false}}, imported: new(true), repo: enabledDefault, want: modelpolicy.AdaptiveSetting{Explicit: true}},
		{name: "workflow opts in", frontmatter: map[string]any{"model-routing": map[string]any{"adaptive": true}}, want: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mainCfg := modelpolicy.Decode(modelPolicySection(tt.frontmatter))
			require.NoError(t, mainCfg.Validate())
			var imports []modelpolicy.ImportEntry
			if tt.imported != nil {
				imports = append(imports, modelpolicy.ImportEntry{
					Path:   "shared/adaptive.md",
					Config: modelpolicy.Config{Adaptive: tt.imported},
				})
			}
			resolved, _, err := modelpolicy.Resolve(mainCfg, imports, modelpolicy.ResolveOptions{})
			require.NoError(t, err)
			assert.Equal(t, tt.want, modelpolicy.Bind(resolved, tt.repo != nil && tt.repo.AdaptiveRouting))
		})
	}
}

func TestAdaptiveRoutingFromAnImport(t *testing.T) {
	compiled := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", "imports: [shared/off.md, shared/on.md]\n"), `{"model_routing":{"adaptive":true}}`, map[string]string{
		".github/workflows/shared/off.md": "---\nmodel-routing:\n  adaptive: false\n---\nDo not record.\n",
		".github/workflows/shared/on.md":  "---\nmodel-routing:\n  adaptive: true\n---\nRecord this run.\n",
	})
	require.NoError(t, compiled.err)
	assert.True(t, isModelRoutingEnabled(workflowEngineSettings(compiled.data)))
	assert.NotContains(t, lockJobs(t, compiled.lock), pushRoutingHistoryJobName, "the first import opts out despite the later opt-ins")
}

func TestAdaptiveRoutingComposesWithShortlist(t *testing.T) {
	for _, tc := range []struct{ name, local, imported string }{
		{"same block", "  allowed-models: [gpt-5.6-luna]\n  adaptive: true\n", ""},
		{"imported adaptive setting", "  allowed-models: [gpt-5.6-luna]\n", "  adaptive: true\n"},
		{"imported shortlist", "  adaptive: true\n", "  allowed-models: [gpt-5.6-luna]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "model: router/balanced\nmodel-routing:\n" + tc.local
			var files map[string]string
			if tc.imported != "" {
				config += "imports: [shared/routing.md]\n"
				files = map[string]string{".github/workflows/shared/routing.md": "---\nmodel-routing:\n" + tc.imported + "---\n"}
			}
			got := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", config), "", files)
			require.NoError(t, got.err)
			require.Equal(t, []string{"gpt-5.6-luna"}, got.data.Engine.ModelRouting.AllowedModels)
			require.Contains(t, lockJobs(t, got.lock), pushRoutingHistoryJobName)
		})
	}
}

func TestAdaptiveRoutingFalsePreservesImplicitRouting(t *testing.T) {
	got := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", "model-routing:\n  adaptive: false\n"), `{"model_routing":{"adaptive":true}}`, nil)
	require.NoError(t, got.err)
	require.True(t, isModelRoutingEnabled(workflowEngineSettings(got.data)))
	require.NotContains(t, lockJobs(t, got.lock), pushRoutingHistoryJobName)
}

func TestAdaptiveRoutingIneligibleWorkflows(t *testing.T) {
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
		{name: "pull_request only with older AWF", on: " pull_request", frontmatter: "sandbox:\n  agent:\n    version: v0.29.23\n", reason: "adaptive routing requires AWF v0.29.24 or newer"},
		// Comment-memory without explicit safe-outputs leaves SafeOutputs nil, so no conclusion job is emitted.
		{name: "no conclusion job", frontmatter: "tools:\n  comment-memory: true\n", reason: "the workflow has no conclusion job to publish the run's unified session"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			on := tt.on
			if on == "" {
				on = " workflow_dispatch"
			}
			explicit := compileAdaptiveRouting(t, adaptiveRoutingSource(on, tt.frontmatter+"imports: [shared/adaptive.md]\n"), "", map[string]string{
				".github/workflows/shared/adaptive.md": "---\nmodel-routing:\n  adaptive: true\n---\n",
			})
			require.ErrorContains(t, explicit.err, tt.reason)
			defaulted := compileAdaptiveRouting(t, adaptiveRoutingSource(on, tt.frontmatter), `{"model_routing": {"adaptive": true}}`, nil)
			require.NoError(t, defaulted.err, "a repository default skips the workflow silently")
			assert.NotContains(t, defaulted.lock, pushRoutingHistoryJobName)
		})
	}
}

func TestAdaptiveRoutingRejectsUnsupportedSyntax(t *testing.T) {
	for _, tt := range []struct{ config, workflowDiagnostic, importDiagnostic string }{
		{"adaptive-routing: false", "Unknown property: adaptive-routing", "adaptive-routing is no longer supported; set adaptive under model-routing"},
		{"model-routing: {learning: false}", "use model-routing.adaptive", "use model-routing.adaptive"},
		{"model-routing: {learning: observe, adaptive: true}", "use model-routing.adaptive", "use model-routing.adaptive"},
		{"model-routing: {adaptive: observe}", "adaptive", "adaptive"},
		{`model-routing: {adaptive: "true"}`, "adaptive", "adaptive"},
		{"model-routing: {}", "minProperties: got 0, want 1", "minProperties: got 0, want 1"},
	} {
		t.Run(tt.config, func(t *testing.T) {
			got := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", tt.config+"\n"), "", nil)
			require.ErrorContains(t, got.err, tt.workflowDiagnostic)
			imported := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", "imports: [../prompts/config.md]\n"), `{"model_routing":{"adaptive":true}}`, map[string]string{
				".github/prompts/config.md": "---\n" + tt.config + "\n---\n",
			})
			require.ErrorContains(t, imported.err, tt.importDiagnostic)
		})
	}
}

func TestRepoMemoryCannotWriteTheRoutingHistories(t *testing.T) {
	for _, memory := range []string{
		"tools:\n  repo-memory:\n    branch-name: memory/adaptive-routing/triage\n",
		// The root itself would block every history branch.
		"tools:\n  repo-memory:\n    branch-name: memory/adaptive-routing\n",
	} {
		source := adaptiveRoutingSource(" workflow_dispatch", memory)
		require.ErrorContains(t, compileAdaptiveRouting(t, source, "", nil).err, "memory/adaptive-routing/ is reserved for adaptive routing histories")
	}
}

func TestLoadRepoConfig_AdaptiveRouting(t *testing.T) {
	root := t.TempDir()
	writeAWJSON(t, root, `{"model_routing": {"adaptive": true}}`)
	config, err := LoadRepoConfig(root)
	require.NoError(t, err)
	assert.True(t, config.AdaptiveRouting)

	writeAWJSON(t, root, `{"model_routing": {"adaptive": false}}`)
	config, err = LoadRepoConfig(root)
	require.NoError(t, err)
	assert.False(t, config.AdaptiveRouting)

	for _, invalid := range []string{`{"adaptive_routing":"observe"}`, `{"model_routing":{"learning":false}}`, `{"model_routing":{"adaptive":"observe"}}`, `{"model_routing":{"allowed-models":["small"]}}`} {
		writeAWJSON(t, root, invalid)
		_, err = LoadRepoConfig(root)
		require.Error(t, err, invalid)
	}
}

func TestAdaptiveRoutingCompileAndPrepare(t *testing.T) {
	source := strings.Replace(
		adaptiveRoutingSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  adaptive: true\n"),
		"permissions:\n  contents: read\n",
		"permissions:\n  issues: read\n",
		1,
	)
	compiled := compileAdaptiveRouting(t, source, "", nil)
	require.NoError(t, compiled.err)
	require.True(t, compiled.data.ModelPolicy.AdaptiveSetting.Enabled)
	require.Nil(t, compiled.data.EffectiveTools().Memory.Repo)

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
	assert.NotContains(t, prepEnv, "GH_AW_ROUTING_MODE")
	assert.Equal(t, "balanced", prepEnv["GH_AW_ROUTING_LEVEL"])
	assert.Equal(t, "queued", prepEnv["GH_AW_ROUTING_CONCURRENCY_MODE"])
	assert.Regexp(t, `^[1-9][0-9]*$`, prepEnv["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])
	assert.Equal(t, "${{ runner.temp }}/awf-adaptive-routing-summary.json", prepEnv["GH_AW_ROUTING_SUMMARY_FILE"])
	assert.NotContains(t, prepEnv, "GH_AW_ROUTING_DYNAMIC_LEVEL")

	writerEnv := stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")
	assert.NotContains(t, writerEnv, "GH_AW_ROUTING_MODE")
	assert.Equal(t, 2, strings.Count(compiled.lock, `await main({ mode: "live" });`))
	assert.Equal(t, "${{ needs.agent.outputs.adaptive_routing_explore_allowed }}", writerEnv["GH_AW_ROUTING_EXPLORE_ALLOWED"])
	assert.Equal(t, "${{ needs.agent.outputs.adaptive_routing_explore_reason }}", writerEnv["GH_AW_ROUTING_EXPLORE_REASON"])

	// Overlapping trigger (issues) classifies concurrency as overlapping.
	overlapping := compileAdaptiveRouting(t, adaptiveRoutingSource("\n  issues:\n    types: [opened]", "model: router/balanced\nmodel-routing:\n  adaptive: true\n"), "", nil)
	require.NoError(t, overlapping.err)
	overlapPrep := stepEnv(t, lockJobs(t, overlapping.lock)["agent"], prepareRoutingHistoryStepID)
	assert.Equal(t, "overlapping", overlapPrep["GH_AW_ROUTING_CONCURRENCY_MODE"])
}

func TestAdaptiveRoutingRequiresCompatibleAWFAndAPIProxy(t *testing.T) {
	for _, tc := range []struct {
		name        string
		sandbox     string
		pin         string
		routedImage bool
		implicit    bool
	}{
		{name: "older AWF with routing endpoints", sandbox: "    version: v0.29.23\n", pin: "v0.29.23", routedImage: true},
		{name: "older AWF without routing endpoints", sandbox: "    version: v0.29.20\n", pin: "v0.29.20"},
		{name: "implicit routing unavailable on old AWF", sandbox: "    version: v0.29.20\n", pin: "v0.29.20", implicit: true},
		{name: "older proxy on current AWF", sandbox: "    images:\n      api-proxy: ghcr.io/github/gh-aw-firewall/api-proxy:0.29.23@sha256:" + strings.Repeat("0", 64) + "\n", pin: "api-proxy:0.29.23@", routedImage: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := "sandbox:\n  agent:\n" + tc.sandbox
			if !tc.implicit {
				config = "model: router/balanced\n" + config
			}
			explicit := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", config+"model-routing:\n  adaptive: true\n"), "", nil)
			require.ErrorContains(t, explicit.err, "adaptive routing requires AWF v0.29.24 or newer and a compatible apiProxy image")

			defaulted := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", config), `{"model_routing":{"adaptive":true}}`, nil)
			require.NoError(t, defaulted.err)
			assert.False(t, defaulted.data.ModelPolicy.AdaptiveSetting.Enabled)
			assert.NotContains(t, defaulted.stderr, "adaptive routing")
			assert.NotContains(t, defaulted.lock, "adaptiveSummaryFile")
			assert.NotContains(t, defaulted.lock, prepareRoutingHistoryStepID)
			assert.NotContains(t, defaulted.lock, pushRoutingHistoryJobName)
			assert.Contains(t, defaulted.lock, tc.pin)
			assert.Equal(t, tc.routedImage, apiProxySupportsRoutingEndpointsWithCache(workflowEngineSettings(defaulted.data), nil))
		})
	}
}

func TestAdaptiveRoutingPullRequestTriggerWarning(t *testing.T) {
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
		require.NoError(t, os.WriteFile(workflowPath, []byte(adaptiveRoutingSource(onSection, frontmatter)), 0o600))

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
		return data, stderr, compiler.BatchReport().WarningCount, err
	}

	t.Run("pull_request alone and mixed compile without warning on current AWF", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			onSection   string
			frontmatter string
			repoCfg     string
		}{
			{
				name:        "pull_request only explicit",
				onSection:   "\n  pull_request:\n    types: [opened]",
				frontmatter: "model: router/balanced\nmodel-routing:\n  adaptive: true\n",
			},
			{
				name:        "pull_request only repo default",
				onSection:   "\n  pull_request:\n    types: [opened]",
				frontmatter: "model: router/economy\n",
				repoCfg:     `{"model_routing":{"adaptive":true}}`,
			},
			{
				name:        "mixed pull_request and workflow_dispatch",
				onSection:   "\n  pull_request:\n    types: [ready_for_review]\n  workflow_dispatch:",
				frontmatter: "model: router/economy\nmodel-routing:\n  adaptive: true\n",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				data, stderr, warnings, err := compileWithStderr(t, tc.onSection, tc.frontmatter, tc.repoCfg)
				require.NoError(t, err)
				assert.Equal(t, tc.repoCfg == "", data.ModelPolicy.AdaptiveSetting.Enabled)
				assert.NotContains(t, stderr, "skips")
				assert.Zero(t, warnings)
			})
		}
	})

	t.Run("mixed pull_request_review warns when explicit but stays silent under repo default", func(t *testing.T) {
		data, stderr, warnings, err := compileWithStderr(t,
			"\n  pull_request:\n    types: [ready_for_review]\n  pull_request_review:\n    types: [submitted]",
			"model: router/economy\nmodel-routing:\n  adaptive: true\n",
			"",
		)
		require.NoError(t, err)
		assert.True(t, data.ModelPolicy.AdaptiveSetting.Enabled)
		assert.Contains(t, stderr, "model-routing.adaptive on reviewer skips pull_request_review runs")
		assert.NotContains(t, stderr, "skips pull_request,")
		assert.Positive(t, warnings)

		defData, defStderr, _, defErr := compileWithStderr(t,
			"\n  pull_request:\n    types: [ready_for_review]\n  pull_request_review:\n    types: [submitted]",
			"model: router/economy\n",
			`{"model_routing":{"adaptive":true}}`,
		)
		require.NoError(t, defErr)
		assert.False(t, defData.ModelPolicy.AdaptiveSetting.Enabled)
		assert.NotContains(t, defStderr, "skips")
	})

	t.Run("mixed pull_request on older AWF skips repository default silently", func(t *testing.T) {
		data, stderr, warnings, err := compileWithStderr(t,
			"\n  pull_request:\n    types: [opened]\n  workflow_dispatch:",
			"model: router/economy\nsandbox:\n  agent:\n    version: v0.29.23\n",
			`{"model_routing":{"adaptive":true}}`,
		)
		require.NoError(t, err)
		assert.False(t, data.ModelPolicy.AdaptiveSetting.Enabled)
		assert.NotContains(t, stderr, "adaptive routing")
		assert.Zero(t, warnings)
	})

	t.Run("pull_request_target compiles without warning", func(t *testing.T) {
		data, stderr, _, err := compileWithStderr(t,
			"\n  pull_request_target:\n    types: [opened]",
			"checkout: false\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n",
			"",
		)
		require.NoError(t, err)
		assert.True(t, data.ModelPolicy.AdaptiveSetting.Enabled)
		assert.NotContains(t, stderr, "skips")
	})
}

func TestAdaptiveRoutingMaxRunTimeMinutes(t *testing.T) {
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
	assert.Equal(t, 485, adaptiveRoutingMaxRunTimeMinutes(standard))

	// With untimeouted evals -> push_evals_state -> conclusion: 60 + 10 + 360 + 360 + 360 + 10 = 1160.
	withEvals := maps.Clone(standard)
	withEvals["evals"] = &Job{Name: "evals", Needs: []string{"agent", "detection"}}
	withEvals["push_evals_state"] = &Job{Name: "push_evals_state", Needs: []string{"evals"}}
	withEvals["conclusion"] = &Job{Name: "conclusion", Needs: []string{"agent", "detection", "safe_outputs", "push_evals_state"}}
	assert.Equal(t, 1160, adaptiveRoutingMaxRunTimeMinutes(withEvals))

	standard["agent"].TimeoutMinutesExpression = "${{ inputs.timeout }}"
	assert.Equal(t, 785, adaptiveRoutingMaxRunTimeMinutes(standard))
}

func TestAdaptiveRoutingPreservesAuthoredTimeLimitText(t *testing.T) {
	source := adaptiveRoutingSource(" workflow_dispatch", `model: router/balanced
model-routing:
  adaptive: true
steps:
  - run: echo keep-__GH_AW_ROUTING_MAX_RUN_TIME_MINUTES__
`)
	compiled := compileAdaptiveRouting(t, source, "", nil)
	require.NoError(t, compiled.err)
	assert.Contains(t, compiled.lock, "echo keep-__GH_AW_ROUTING_MAX_RUN_TIME_MINUTES__")
	prep := stepEnv(t, lockJobs(t, compiled.lock)["agent"], prepareRoutingHistoryStepID)
	assert.Equal(t, "445", prep["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])
}

func TestAdaptiveRoutingPreservesExplicitPermissionDenialsAndRuntimeBypass(t *testing.T) {
	for _, tc := range []struct{ name, permissions, reason string }{
		{"contents denied", "permissions:\n  contents: none\n", "permissions.contents: none conflicts with adaptive routing"},
		{"actions denied", "permissions:\n  contents: read\n  actions: none\n", "permissions.actions: none conflicts with adaptive routing"},
		{"empty permissions", "permissions: {}\n", "permissions: {} denies contents: read and actions: read"},
		{"actions denied in agent job", "permissions:\n  contents: read\njobs:\n  agent:\n    permissions:\n      actions: none\n", "jobs.agent.permissions.actions: none conflicts with adaptive routing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			compile := func(extra, defaults string) adaptiveRoutingCompilation {
				source := strings.Replace(adaptiveRoutingSource(" workflow_dispatch", extra), "permissions:\n  contents: read\n", tc.permissions, 1)
				return compileAdaptiveRouting(t, source, defaults, nil)
			}
			require.ErrorContains(t, compile("model-routing:\n  adaptive: true\n", "").err, tc.reason)

			got := compile("", `{"model_routing":{"adaptive":true}}`)
			require.NoError(t, got.err)
			assert.False(t, got.data.ModelPolicy.AdaptiveSetting.Enabled)
			assert.NotContains(t, got.stderr, "adaptive routing")
			assert.NotContains(t, got.lock, prepareRoutingHistoryStepID)
			assert.NotContains(t, got.lock, pushRoutingHistoryJobName)
		})
	}

	// Runtime-guarded implicit routing wires GH_AW_ROUTING_ENABLED to both prepare and writer steps.
	guarded := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", "model-routing:\n  adaptive: true\n"), "", nil)
	require.NoError(t, guarded.err)
	jobs := lockJobs(t, guarded.lock)
	assert.Equal(t, "${{ needs.activation.outputs.model-routing == 'true' && 'true' || 'false' }}", stepEnv(t, jobs["agent"], prepareRoutingHistoryStepID)["GH_AW_ROUTING_ENABLED"])
	assert.Equal(t, "${{ needs.activation.outputs.model-routing == 'true' && 'true' || 'false' }}", stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")["GH_AW_ROUTING_ENABLED"])
}

func TestAdaptiveRoutingWindowsPrepareUsesRuntimeRunnerTempAndFinalizedTimeouts(t *testing.T) {
	// Windows prepare step must resolve setup_globals and prepare_routing_history via process.env.RUNNER_TEMP
	// and gh-aw-setup/actions rather than interpolating ${{ runner.temp }} inside a JS string literal.
	winSrc := adaptiveRoutingSource(" workflow_dispatch", "runs-on: windows-latest\nmodel: router/balanced\nmodel-routing:\n  adaptive: true\n")
	winCompiled := compileAdaptiveRouting(t, winSrc, "", nil)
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
	withSafeOutputs := adaptiveRoutingSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  adaptive: true\ntools:\n  repo-memory: true\nsafe-outputs:\n  add-comment: {}\n")
	soCompiled := compileAdaptiveRouting(t, withSafeOutputs, "", nil)
	require.NoError(t, soCompiled.err)
	soJobs := lockJobs(t, soCompiled.lock)
	assert.Contains(t, soJobs, "push_repo_memory")
	assert.Contains(t, soJobs, pushRoutingHistoryJobName)
	soPrepEnv := stepEnv(t, soJobs["agent"], prepareRoutingHistoryStepID)
	safeOutputsTimeout := soJobs["safe_outputs"]["timeout-minutes"]
	require.EqualValues(t, 15, safeOutputsTimeout, "API-only safe_outputs on ubuntu-slim should be capped at 15 minutes")
	// agent (60) -> detection (10) -> safe_outputs (15, capped from 45) -> push_repo_memory (10) -> conclusion (360) -> push_routing_history (10) = 465.
	assert.Equal(t, "465", soPrepEnv["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])

	withCustom := adaptiveRoutingSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  adaptive: true\nsafe-outputs:\n  add-comment: {}\njobs:\n  follow_up:\n    runs-on: ubuntu-latest\n    needs: [agent]\n    timeout-minutes: 90\n    steps:\n      - run: echo ok\n")
	customCompiled := compileAdaptiveRouting(t, withCustom, "", nil)
	require.NoError(t, customCompiled.err)
	customJobs := lockJobs(t, customCompiled.lock)
	assert.Contains(t, customJobs["follow_up"]["needs"], "detection")
	customPrepEnv := stepEnv(t, customJobs["agent"], prepareRoutingHistoryStepID)
	// guardCustomJobDetection wires follow_up behind detection, so critical path includes detection (10) + follow_up (90):
	// agent (60) -> detection (10) -> follow_up (90) -> conclusion (360) -> push_routing_history (10) = 530.
	assert.Equal(t, "530", customPrepEnv["GH_AW_ROUTING_MAX_RUN_TIME_MINUTES"])

	// Execution step binds GH_AW_ROUTING_SUMMARY_FILE from the trusted prepare output,
	// ignoring any spoofed value (including case variants) in sandbox.agent.env.
	spoofSrc := adaptiveRoutingSource(" workflow_dispatch", "strict: false\nruns-on: windows-latest\nmodel: router/balanced\nmodel-routing:\n  adaptive: true\nsandbox:\n  agent:\n    env:\n      GH_AW_ROUTING_SUMMARY_FILE: /tmp/spoofed.json\n      gh_aw_routing_summary_file: /tmp/lower-spoofed.json\n")
	spoofCompiled := compileAdaptiveRouting(t, spoofSrc, "", nil)
	require.NoError(t, spoofCompiled.err)
	assert.Contains(t, spoofCompiled.lock, "GH_AW_ROUTING_SUMMARY_FILE: ${{ steps.prepare_routing_history.outputs.adaptive_routing_summary_file }}")
	assert.NotContains(t, spoofCompiled.lock, "/tmp/spoofed.json")
	assert.NotContains(t, spoofCompiled.lock, "gh_aw_routing_summary_file")

	// --use-samples replays omit both live prepare and push_routing_history so replays never increment unexplained.
	samplesRoot := t.TempDir()
	samplesPath := filepath.Join(samplesRoot, ".github", "workflows", "triage.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(samplesPath), 0o755))
	require.NoError(t, os.WriteFile(samplesPath, []byte(adaptiveRoutingSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  adaptive: true\n")), 0o600))
	samplesCompiler := NewCompiler(WithNoEmit(true))
	samplesCompiler.gitRoot = samplesRoot
	samplesCompiler.useSamples = true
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

	// Scalar concurrency form (`concurrency: gh-aw-${{ github.workflow }}`) classifies as queued.
	scalarConc := &WorkflowData{Concurrency: "concurrency: gh-aw-${{ github.workflow }}"}
	assert.Equal(t, "queued", adaptiveRoutingConcurrencyMode(scalarConc))
	scalarSource := adaptiveRoutingSource(" workflow_dispatch", "concurrency: gh-aw-${{ github.workflow }}\nmodel: router/balanced\nmodel-routing:\n  adaptive: true\n")
	scalarCompiled := compileAdaptiveRouting(t, scalarSource, "", nil)
	require.NoError(t, scalarCompiled.err)
	assert.Equal(t, "queued", stepEnv(t, lockJobs(t, scalarCompiled.lock)["agent"], prepareRoutingHistoryStepID)["GH_AW_ROUTING_CONCURRENCY_MODE"])
}

func TestAdaptiveRoutingDryRunOmitsWriterJob(t *testing.T) {
	root := t.TempDir()
	workflowPath := filepath.Join(root, ".github", "workflows", "triage.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(workflowPath), 0o755))
	require.NoError(t, os.WriteFile(workflowPath, []byte(adaptiveRoutingSource(" workflow_dispatch", "model-routing:\n  adaptive: true\n")), 0o600))

	compiler := NewCompiler(WithNoEmit(true))
	compiler.gitRoot = root
	for _, dryRun := range []bool{true, false} {
		compiler.dryRun = dryRun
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
		assert.True(t, data.ModelPolicy.AdaptiveSetting.Enabled, "dry-run compilation must not mutate parsed WorkflowData")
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
	writeAWJSON(t, defaultRoot, `{"model_routing": {"adaptive": true}}`)
	defaultPath := filepath.Join(defaultRoot, ".github", "workflows", "triage.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(defaultPath), 0o755))
	require.NoError(t, os.WriteFile(defaultPath, []byte(adaptiveRoutingSource(" workflow_dispatch", "")), 0o600))
	defaultCompiler := NewCompiler(WithNoEmit(true))
	defaultCompiler.gitRoot = defaultRoot
	defaultCompiler.dryRun = true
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
	assert.False(t, defaultData.ModelPolicy.AdaptiveSetting.Enabled)
	assert.NotContains(t, lockJobs(t, defaultLock), pushRoutingHistoryJobName)

	// Validation of ineligible explicit settings still runs under --dry-run.
	invalidPath := filepath.Join(root, ".github", "workflows", "invalid.md")
	invalidSource := adaptiveRoutingSource(" workflow_dispatch", "model: gpt-5.4\nmodel-routing:\n  adaptive: true\n")
	require.NoError(t, os.WriteFile(invalidPath, []byte(invalidSource), 0o600))
	compiler.dryRun = true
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
		require.NoError(t, os.WriteFile(workflowPath, []byte(adaptiveRoutingSource(" workflow_dispatch", "model-routing:\n  adaptive: true\n")), 0o600))
		compiler := NewCompiler(WithNoEmit(true), WithVersion("1.0.0"))
		compiler.gitRoot = root
		compiler.actionMode = mode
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

func TestAdaptiveRoutingGenerationHashExcludesRoutingSettings(t *testing.T) {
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

	base := compileAdaptiveRouting(t,
		adaptiveRoutingSource(" workflow_dispatch", "model: router/economy\nmodel-routing:\n  adaptive: true\n"),
		"", nil)
	require.NoError(t, base.err)
	baseGen := generationFromLock(t, base.lock)
	require.NotNil(t, base.hashes)

	for _, tc := range []struct {
		name       string
		source     string
		repoConfig string
	}{
		{
			name:   "upgrade economy to balanced",
			source: adaptiveRoutingSource(" workflow_dispatch", "model: router/balanced\nmodel-routing:\n  adaptive: true\n"),
		},
		{
			name:   "upgrade economy to robust",
			source: adaptiveRoutingSource(" workflow_dispatch", "model: router/robust\nmodel-routing:\n  adaptive: true\n"),
		},
		{
			name:   "switch to router auto tier",
			source: adaptiveRoutingSource(" workflow_dispatch", "model: router\nmodel-routing:\n  adaptive: true\n"),
		},
		{
			name:       "implicit routing with repository default",
			source:     adaptiveRoutingSource(" workflow_dispatch", ""),
			repoConfig: `{"model_routing":{"adaptive":true}}`,
		},
		{
			name:   "engine.model router tier",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine:\n  id: copilot\n  model: router/balanced\nmodel-routing:\n  adaptive: true\n---\nTriage the newest issue.\n",
		},
	} {
		t.Run("preserves generation on "+tc.name, func(t *testing.T) {
			compiled := compileAdaptiveRouting(t, tc.source, tc.repoConfig, nil)
			require.NoError(t, compiled.err)
			assert.Equal(t, baseGen, generationFromLock(t, compiled.lock))
			require.NotNil(t, compiled.hashes)
			assert.NotEqual(t, base.hashes.frontmatter, compiled.hashes.frontmatter, "lockfile frontmatter hash must still change")
		})
	}

	for _, tc := range []struct {
		name   string
		source string
	}{
		{
			name:   "prompt body edit",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n---\nTriage the newest issue and label bugs.\n",
		},
		{
			name:   "permissions edit",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\n  issues: read\nengine: copilot\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n---\nTriage the newest issue.\n",
		},
		{
			name:   "tools edit",
			source: adaptiveRoutingSource(" workflow_dispatch", "tools:\n  bash: [\"echo\"]\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n"),
		},
		{
			name:   "safe-outputs edit",
			source: adaptiveRoutingSource(" workflow_dispatch", "safe-outputs:\n  add-comment: {}\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n"),
		},
		{
			name:   "engine edit",
			source: "---\non: workflow_dispatch\npermissions:\n  contents: read\nengine:\n  id: claude\n  model-provider: github\nmodel: router/economy\nmodel-routing:\n  adaptive: true\n---\nTriage the newest issue.\n",
		},
		{
			name:   "model-routing.allowed-models edit",
			source: adaptiveRoutingSource(" workflow_dispatch", "model: router/economy\nmodel-routing:\n  adaptive: true\n  allowed-models: [gpt-5.6-luna]\n"),
		},
		{
			name:   "models.blocked edit",
			source: adaptiveRoutingSource(" workflow_dispatch", "model: router/economy\nmodel-routing:\n  adaptive: true\nmodels:\n  blocked: [claude-opus-*]\n"),
		},
	} {
		t.Run("starts new generation on "+tc.name, func(t *testing.T) {
			compiled := compileAdaptiveRouting(t, tc.source, "", nil)
			require.NoError(t, compiled.err)
			assert.NotEqual(t, baseGen, generationFromLock(t, compiled.lock))
		})
	}
}

func TestAdaptiveRoutingRequiresAWFConfig(t *testing.T) {
	compiled := compileAdaptiveRouting(t, adaptiveRoutingSource(" workflow_dispatch", "model-routing:\n  adaptive: true\n"), "", nil)
	require.NoError(t, compiled.err)
	require.True(t, adaptiveRoutingActive(compiled.data))

	compiled.data.Engine.FallbackModels = []string{"gpt-5.4"}
	_, err := buildAWFCommandConfigSetup(AWFCommandConfig{EngineName: "copilot", Run: NewMainEngineRun(compiled.data)})
	require.ErrorContains(t, err, "adaptive routing requires an AWF config")

	compiled.data.ModelPolicy.AdaptiveSetting.Enabled = false
	setup, err := buildAWFCommandConfigSetup(AWFCommandConfig{EngineName: "copilot", Run: NewMainEngineRun(compiled.data)})
	require.NoError(t, err)
	require.Empty(t, setup)
}

func TestAdaptiveRoutingPiEngine(t *testing.T) {
	piSource := func(engineBlock, extra string) string {
		return "---\non: workflow_dispatch\npermissions:\n  contents: read\n" + engineBlock + extra + "---\nTriage the newest issue.\n"
	}

	t.Run("eligible pi workflows compile for explicit and repository settings", func(t *testing.T) {
		for _, tc := range []struct {
			name        string
			engineBlock string
			extra       string
			repoConfig  string
		}{
			{
				name:        "explicit with engine string",
				engineBlock: "engine: pi\n",
				extra:       "model: router/balanced\nmodel-routing:\n  adaptive: true\n",
			},
			{
				name:        "explicit with engine object and github provider",
				engineBlock: "engine:\n  id: pi\n  model-provider: github\n",
				extra:       "model-routing:\n  adaptive: true\n",
			},
			{
				name:        "repository default includes implicit routed pi",
				engineBlock: "engine: pi\n",
				repoConfig:  `{"model_routing": {"adaptive": true}}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				compiled := compileAdaptiveRouting(t, piSource(tc.engineBlock, tc.extra), tc.repoConfig, nil)
				require.NoError(t, compiled.err)
				require.Equal(t, tc.repoConfig == "", compiled.data.ModelPolicy.AdaptiveSetting.Enabled)

				jobs := lockJobs(t, compiled.lock)
				require.Contains(t, jobs, "evals")
				require.Contains(t, jobs, pushRoutingHistoryJobName)

				prepEnv := stepEnv(t, jobs["agent"], prepareRoutingHistoryStepID)
				assert.Equal(t, "pi", prepEnv["GH_AW_ROUTING_ENGINE"])
				assert.NotContains(t, prepEnv, "GH_AW_ROUTING_MODE")

				execEnv := stepEnv(t, jobs["agent"], "agentic_execution")
				assert.Equal(t, "${{ steps.prepare_routing_history.outputs.adaptive_routing_summary_file }}", execEnv["GH_AW_ROUTING_SUMMARY_FILE"])

				writerEnv := stepEnv(t, jobs[pushRoutingHistoryJobName], "push_routing_history")
				assert.Equal(t, "pi", writerEnv["GH_AW_ROUTING_ENGINE"])
				assert.NotContains(t, writerEnv, "GH_AW_ROUTING_MODE")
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
				explicit := compileAdaptiveRouting(t, piSource("engine: pi\n", tc.extra+"model-routing:\n  adaptive: true\n"), "", nil)
				require.ErrorContains(t, explicit.err, tc.reason)

				defaulted := compileAdaptiveRouting(t, piSource("engine: pi\n", tc.extra), `{"model_routing": {"adaptive": true}}`, nil)
				require.NoError(t, defaulted.err)
				assert.False(t, defaulted.data.ModelPolicy.AdaptiveSetting.Enabled)
				assert.NotContains(t, defaulted.lock, pushRoutingHistoryJobName)
			})
		}

		nonGitHub := compileAdaptiveRouting(t, piSource("engine:\n  id: pi\n  model-provider: anthropic\n", "model: router/balanced\nmodel-routing:\n  adaptive: true\n"), "", nil)
		require.ErrorContains(t, nonGitHub.err, "task-level model routing requires GitHub Copilot inference")

		unsupportedReason := adaptiveRoutingIneligibilityWithCache(&WorkflowData{
			Engine: &EngineConfig{
				ID:           "gemini",
				ModelRouting: &CopilotModelRoutingConfig{Goal: "cost", Mode: "balanced"},
			},
			WorkflowID:  "triage",
			SafeOutputs: &SafeOutputsConfig{},
		}, nil)
		assert.Contains(t, unsupportedReason, "recording routing history requires Copilot, Claude, Codex, or Pi")
	})

	t.Run("user engine.env and sandbox.agent.env cannot spoof summary path and host unsets it before awf", func(t *testing.T) {
		spoofSrc := piSource(
			"strict: false\nengine:\n  id: pi\n  env:\n    GH_AW_ROUTING_SUMMARY_FILE: /tmp/engine-spoof.json\n    gh_aw_routing_summary_file: /tmp/engine-lower.json\n",
			"model: router/balanced\nmodel-routing:\n  adaptive: true\nsandbox:\n  agent:\n    env:\n      GH_AW_ROUTING_SUMMARY_FILE: /tmp/agent-spoof.json\n      Gh_Aw_Routing_Summary_File: /tmp/agent-mixed.json\n",
		)
		compiled := compileAdaptiveRouting(t, spoofSrc, "", nil)
		require.NoError(t, compiled.err)

		jobs := lockJobs(t, compiled.lock)
		execEnv := stepEnv(t, jobs["agent"], "agentic_execution")
		assert.Equal(t, "${{ steps.prepare_routing_history.outputs.adaptive_routing_summary_file }}", execEnv["GH_AW_ROUTING_SUMMARY_FILE"])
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

func TestAdaptiveRoutingPullRequestCurrentActivationSkipsPrepare(t *testing.T) {
	compiled := compileAdaptiveRouting(t,
		adaptiveRoutingSource("\n  pull_request:\n    types: [opened]\n  workflow_dispatch:\n  activation-context: current", "model: router/balanced\nmodel-routing:\n  adaptive: true\n"),
		"", nil)
	require.NoError(t, compiled.err)
	jobs := lockJobs(t, compiled.lock)
	for _, raw := range jobs["agent"]["steps"].([]any) {
		step := raw.(map[string]any)
		if step["id"] == prepareRoutingHistoryStepID {
			assert.Contains(t, step["if"], "github.event_name != 'pull_request'")
			assert.NotContains(t, step["if"], "github.run_attempt")
			assert.Contains(t, jobs["evals"]["if"], "needs.agent.outputs.adaptive_routing_trusted == 'true'")
			assert.Contains(t, jobs[pushRoutingHistoryJobName]["if"], "needs.agent.outputs.adaptive_routing_trusted == 'true'")
			return
		}
	}
	t.Fatal("non-PR runs must still have a routing preparation step")
}

func TestAdaptiveRoutingPullRequestConditionsAndTrustWiring(t *testing.T) {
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

	compiled := compileAdaptiveRouting(t,
		adaptiveRoutingSource("\n  pull_request:\n    types: [opened, synchronize]", "model: router/balanced\nmodel-routing:\n  adaptive: true\n"),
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

	// 2. Agent job exports adaptive_routing_trusted separately from adaptive_routing_explore_allowed.
	agentOutputs := jobs["agent"]["outputs"].(map[string]any)
	assert.Equal(t, "${{ steps.prepare_routing_history.outputs.adaptive_routing_trusted }}", agentOutputs["adaptive_routing_trusted"])
	assert.Contains(t, agentOutputs["adaptive_routing_explore_allowed"], "adaptive_routing_explore_allowed")

	// 3. Judge-only evals job skips ineligible or untrusted PRs.
	evalsIf := jobs["evals"]["if"].(string)
	assert.Contains(t, evalsIf, "github.event.pull_request.head.repo.id == github.repository_id")
	assert.Contains(t, evalsIf, "github.event.sender.type != 'Bot'")
	assert.Contains(t, evalsIf, "github.event.pull_request.user.type != 'Bot'")
	assert.Contains(t, evalsIf, "needs.agent.outputs.adaptive_routing_trusted == 'true'")

	// 4. push_routing_history skips ineligible or untrusted PRs, and verifies the lockfile before downloading artifacts.
	writer := jobs[pushRoutingHistoryJobName]
	writerIf := writer["if"].(string)
	assert.Contains(t, writerIf, "needs.agent.result != 'skipped'")
	assert.Contains(t, writerIf, "github.event.pull_request.head.repo.id == github.repository_id")
	assert.Contains(t, writerIf, "github.event.sender.type != 'Bot'")
	assert.Contains(t, writerIf, "github.event.pull_request.user.type != 'Bot'")
	assert.NotContains(t, writerIf, "dependabot[bot]")
	assert.Contains(t, writerIf, "github.event.pull_request.base.ref == github.event.repository.default_branch")
	assert.Contains(t, writerIf, "needs.agent.outputs.adaptive_routing_trusted == 'true'")

	verifyIdx, verifyStep := findStep(t, writer, verifyRoutingTrustStepID)
	downloadIdx, downloadStep := findStep(t, writer, "Download usage artifact")
	pushIdx, pushStep := findStep(t, writer, "push_routing_history")
	require.GreaterOrEqual(t, verifyIdx, 0)
	require.Greater(t, downloadIdx, verifyIdx, "lockfile verification must run before downloading artifacts")
	require.Greater(t, pushIdx, downloadIdx)
	assert.Equal(t, "github.event_name == 'pull_request'", verifyStep["if"])
	assert.Equal(t, "${{ needs.agent.outputs.adaptive_routing_trusted }}", verifyStep["env"].(map[string]any)["GH_AW_ROUTING_PR_TRUSTED"])
	assert.Equal(t, "github.event_name != 'pull_request' || steps.verify_routing_trust.outputs.verified == 'true'", downloadStep["if"])
	assert.Equal(t, "github.event_name != 'pull_request' || steps.verify_routing_trust.outputs.verified == 'true'", pushStep["if"])
	assert.Equal(t, "${{ needs.agent.outputs.adaptive_routing_trusted }}", pushStep["env"].(map[string]any)["GH_AW_ROUTING_PR_TRUSTED"])

	// 5. Mixed workflow evals + adaptive routing: workflow evals still run on agent success,
	// while failure-only judge runs and the routing_judge step are gated on PR eligibility.
	mixedEvals := compileAdaptiveRouting(t,
		adaptiveRoutingSource("\n  pull_request:\n    types: [opened]", "model: router/balanced\nmodel-routing:\n  adaptive: true\nevals:\n  questions:\n    - id: q1\n      question: Did it review?\n"),
		"", nil)
	require.NoError(t, mixedEvals.err)
	mixedJobs := lockJobs(t, mixedEvals.lock)
	mixedEvalsIf := mixedJobs["evals"]["if"].(string)
	assert.Contains(t, mixedEvalsIf, "needs.agent.result == 'success'")
	assert.Contains(t, mixedEvalsIf, "needs.agent.result == 'failure' && (")
	_, judgeStep := findStep(t, mixedJobs["evals"], "routing_judge")
	require.NotNil(t, judgeStep)
	assert.Contains(t, judgeStep["if"], "needs.agent.outputs.adaptive_routing_trusted == 'true'")
}
