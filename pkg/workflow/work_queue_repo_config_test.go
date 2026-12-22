package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	workqueueslice "github.com/github/gh-aw/pkg/workflow/feature/workqueue"
	"github.com/github/gh-aw/pkg/workqueue"
	"github.com/stretchr/testify/require"
)

func awQueueCompilerFixture(t *testing.T, config string) (*Compiler, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	for _, name := range []string{"alpha", "beta"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".md"), []byte("---\non:\n  workflow_dispatch:\ntools:\n  work-queue:\n    worker: true\n---\nRun the assignment.\n"), 0o600))
	}
	if config != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "aw.json"), []byte(config), 0o600))
	}
	c := NewCompiler()
	c.gitRoot = root
	return c, filepath.Join(dir, "dispatcher.md")
}

func awQueueDispatcherFixture() *WorkflowData {
	return &WorkflowData{
		Tools: &ToolsConfig{WorkQueue: workQueueObserverSlice()},
		SafeOutputs: &SafeOutputsConfig{
			DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"beta"}},
		},
	}
}

func compileAWQueuePolicy(t *testing.T, c *compilation, data *WorkflowData, path string) workqueue.PolicyEnv {
	t.Helper()
	bound, err := c.prepareWorkQueuePolicy(data, path)
	require.NoError(t, err)
	c.compileState.features.queue = bound
	require.NoError(t, c.settings.validateWorkQueueTargets(data, path))
	// The closed wire shape the JavaScript runtime reads (work_queue_runtime.cjs policy()).
	var wire struct {
		Version            int                          `json:"version"`
		PendingLimit       int                          `json:"pending_limit"`
		Issues             json.RawMessage              `json:"issues"`
		EffectScope        string                       `json:"effect_scope"`
		Workers            []string                     `json:"workers"`
		Pools              map[string]workqueue.PoolEnv `json:"pools"`
		PruneClaimBranches bool                         `json:"prune_claim_branches"`
	}
	decoder := json.NewDecoder(strings.NewReader(strings.ReplaceAll(c.compileState.features.queue.PolicyJSON, "${{ github.repository }}", "owner/repo")))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&wire))
	policy := workqueue.PolicyEnv{Version: wire.Version, PendingLimit: wire.PendingLimit, EffectScope: wire.EffectScope, Workers: wire.Workers, Pools: wire.Pools, PruneClaimBranches: wire.PruneClaimBranches}
	if string(wire.Issues) != "false" {
		policy.Issues = &workqueue.IssuesEnv{}
		require.NoError(t, json.Unmarshal(wire.Issues, policy.Issues))
	}
	require.NoError(t, workqueue.ValidatePolicyEnv(policy))
	return policy
}

func TestAWQueuePolicyTracksOnlyIncludedLocks(t *testing.T) {
	parent, path := awQueueCompilerFixture(t, "")
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	dir := filepath.Dir(path)
	alias := filepath.Join(dir, "earlier.lock.yml")
	require.NoError(t, os.Link(filepath.Join(dir, "alpha.md"), alias))
	worker := parent.CloneForWorker()
	_, err := worker.PrepareWorkQueuePolicy(awQueueDispatcherFixture(), path)
	require.NoError(t, err)
	require.False(t, worker.ReadOtherWorkflow(), "worker discovery and continuation checks only read Markdown")
	var changed LockChanges
	changed.Record(alias)
	require.True(t, changed.RequiresReplay(worker.WorkerOutcome()), "the written lock aliases a discovered worker")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "alpha.md"), []byte("---\non: workflow_dispatch\ntools:\n  work-queue:\n    worker: true\n---\n@include route.LOCK.YML\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "route.LOCK.YML"), []byte("Run.\n"), 0o600))
	worker = parent.CloneForWorker()
	_, err = worker.PrepareWorkQueuePolicy(awQueueDispatcherFixture(), path)
	require.NoError(t, err)
	require.True(t, worker.ReadOtherWorkflow(), "a worker's included lock still matters")
}

func TestAWQueueDefaultOnlyCompilerPolicy(t *testing.T) {
	for _, config := range []string{"", "{}", `{"work_queue":{}}`} {
		t.Run(config, func(t *testing.T) {
			host, path := awQueueCompilerFixture(t, config)
			c := host.standaloneSteps()
			data := awQueueDispatcherFixture()
			policy := compileAWQueuePolicy(t, c, data, path)
			require.Equal(t, 6, policy.Version)
			require.Equal(t, 4096, policy.PendingLimit)
			require.Nil(t, policy.Issues)
			pool := policy.Pools["default"]
			require.Equal(t, 16, pool.Concurrency)
			require.Equal(t, 3, pool.MaxAttempts)
			require.Equal(t, []string{"alpha", "beta"}, policy.Workers)
			require.Equal(t, "owner/repo", policy.EffectScope)
			require.Contains(t, c.compileState.features.queue.PolicyJSON, `"effect_scope":"${{ github.repository }}"`)
			require.NotContains(t, c.compileState.features.queue.PolicyJSON, `"profiles"`, "workers are listed once, not per pool")
			env := strings.Join(c.workQueuePolicyEnvironment(data), "")
			require.Contains(t, env, "GH_AW_WORK_QUEUE_POLICY:")
			require.NotContains(t, env, "GH_AW_WORK_QUEUE_ISSUES")
			steps, err := c.buildWorkQueueControlProcessingStep(data)
			require.NoError(t, err)
			var controls map[string]any
			for _, line := range steps {
				if !strings.Contains(line, "GH_AW_WORK_QUEUE_CONTROL_CONFIG:") {
					continue
				}
				var encoded string
				require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(strings.SplitN(line, ":", 2)[1])), &encoded))
				require.NoError(t, json.Unmarshal([]byte(encoded), &controls))
			}
			require.Equal(t, []any{"beta"}, controls["work_queue_workflows"])
			require.NotContains(t, controls, "work_queue_dispatch_credential")
		})
	}
}

func TestAWQueueSharedSchedulingAndGlobalIssues(t *testing.T) {
	host, path := awQueueCompilerFixture(t, `{"work_queue":{"concurrency":3,"pending_limit":30,"retry":{"max_attempts":2},"pools":{"default":{},"reports":{"concurrency":2}},"issues":{"label":"cookie","orphaned_after_days":7}}}`)
	c := host.standaloneSteps()
	data := awQueueDispatcherFixture()
	policy := compileAWQueuePolicy(t, c, data, path)
	require.Equal(t, &workqueue.IssuesEnv{Label: "cookie", TitlePrefix: "[WQ]", OrphanedAfterDays: 7}, policy.Issues)
	require.Nil(t, data.EffectiveTools().WorkQueue.Config.Issues, "repository issues must not become a workflow declaration")
	require.Equal(t, 30, policy.PendingLimit)
	require.Equal(t, 3, policy.Pools["default"].Concurrency)
	require.Equal(t, 2, policy.Pools["default"].MaxAttempts)
	require.Equal(t, 2, policy.Pools["reports"].Concurrency)
	require.Len(t, policy.Pools, 2)
}

// TestAWQueueDocumentedSettings compiles the first aw.json example of each work-queue
// guide through the real repository configuration path.
func TestAWQueueDocumentedSettings(t *testing.T) {
	example := regexp.MustCompile("(?s)```json title=\"\\.github/workflows/aw\\.json\"\n(.*?)\n```")
	for _, tc := range []struct {
		doc          string
		concurrency  int
		pendingLimit int
		maxAttempts  int
	}{
		{doc: "patterns/workqueue-ops.md", concurrency: 1, pendingLimit: 4096, maxAttempts: 3},
		{doc: "reference/work-queue.md", concurrency: 3, pendingLimit: 30, maxAttempts: 3},
	} {
		t.Run(tc.doc, func(t *testing.T) {
			source, err := os.ReadFile(filepath.Join("..", "..", "docs", "src", "content", "docs", filepath.FromSlash(tc.doc)))
			require.NoError(t, err)
			match := example.FindSubmatch(source)
			require.NotNil(t, match, "documented aw.json example")
			host, path := awQueueCompilerFixture(t, string(match[1]))
			c := host.standaloneSteps()
			policy := compileAWQueuePolicy(t, c, awQueueDispatcherFixture(), path)
			require.Equal(t, tc.pendingLimit, policy.PendingLimit)
			require.Nil(t, policy.Issues)
			require.Equal(t, map[string]workqueue.PoolEnv{"default": {Concurrency: tc.concurrency, MaxAttempts: tc.maxAttempts}}, policy.Pools)
		})
	}
}

func TestAWQueuePruneClaimBranches(t *testing.T) {
	for config, enabled := range map[string]bool{
		`{}`: false,
		`{"work_queue":{"prune_claim_branches":false}}`: false,
		`{"work_queue":{"prune_claim_branches":true}}`:  true,
	} {
		host, path := awQueueCompilerFixture(t, config)
		c := host.standaloneSteps()
		data := awQueueDispatcherFixture()
		policy := compileAWQueuePolicy(t, c, data, path)
		require.Equal(t, enabled, policy.PruneClaimBranches)
		require.Equal(t, enabled, strings.Contains(WorkQueuePolicies{c.compileState.features.queue}.repositoryPolicyJSON(), `"prune_claim_branches":true`))
	}
	for _, value := range []string{`null`, `1`, `"true"`} {
		_, err := workqueue.ParseSettings([]byte(`{"prune_claim_branches":` + value + `}`))
		require.ErrorContains(t, err, "work_queue.prune_claim_branches")
	}
}

func TestAWQueueConfigErrorsDoNotFallBackToDefaults(t *testing.T) {
	for _, config := range []string{
		`{"work_queue":null}`, `{"work_queue":{"concurrency":0}}`,
		`{"work_queue":{"pending_limit":1.5}}`, `{"work_queue":{"producers":{}}}`,
		`{"work_queue":{"issues":{"label":" "}}}`, `{"work_queue":{"issues":{"label":"${{ inputs.label }}"}}}`,
		`{"work_queue":{"issues":{"orphaned_after_days":0}}}`, `{"work_queue":{"issues":{"orphaned_after_days":3651}}}`,
		`{"work_queue":{"retry":{"backoff_seconds":30}}}`, `{"work_queue":{"accounting_weights":{"":1}}}`,
		`{"work_queue":{"mode":"strict-priority"}}`, `{"work_queue":{"pools":{"reports":{"per_account_limit":1}}}}`,
	} {
		t.Run(config, func(t *testing.T) {
			c, _ := awQueueCompilerFixture(t, config)
			_, err := c.PrepareWorkQueuePolicy(awQueueDispatcherFixture(), "dispatcher.md")
			require.ErrorContains(t, err, "work_queue")
		})
	}
}

func TestAWQueueRejectsGlobalAndWorkflowIssueDefinitions(t *testing.T) {
	c, _ := awQueueCompilerFixture(t, `{"work_queue":{"issues":true}}`)
	data := awQueueDispatcherFixture()
	data.Tools.WorkQueue = workqueueslice.FromConfig(workqueueslice.Config{
		Enabled:                true,
		WorkflowIssuesDeclared: true,
		Issues:                 &workqueue.IssuesSettings{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30},
	}, workqueueslice.ParseFacts{})
	_, err := c.PrepareWorkQueuePolicy(data, "dispatcher.md")
	require.ErrorContains(t, err, "conflicts")
}

func TestAWQueueInvalidConfigDoesNotWarnAboutDefaults(t *testing.T) {
	c, _ := awQueueCompilerFixture(t, `{"work_queue":{"concurrency":0}}`)
	prepare := func() {
		_, err := c.PrepareWorkQueuePolicy(awQueueDispatcherFixture(), "dispatcher.md")
		require.Error(t, err)
	}
	stderr := testutil.CaptureStderr(t, prepare)
	require.Contains(t, stderr, "invalid global work_queue configuration")
	require.NotContains(t, stderr, "continue with defaults")
	require.Empty(t, testutil.CaptureStderr(t, prepare), "cached errors must not repeat the diagnostic")
}

func TestAWQueueWorkerCarriesCompiledPolicy(t *testing.T) {
	host, path := awQueueCompilerFixture(t, `{"work_queue":{"pools":{"default":{"concurrency":2}}}}`)
	c := host.standaloneSteps()
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}}
	policy := compileAWQueuePolicy(t, c, data, filepath.Join(filepath.Dir(path), "alpha.md"))
	require.Equal(t, 2, policy.Pools["default"].Concurrency)
	require.Contains(t, policy.Workers, "alpha")
	env := strings.Join(c.workQueuePolicyEnvironment(data), "")
	require.Contains(t, env, "GH_AW_WORK_QUEUE_POLICY:")
	require.NotContains(t, env, "GH_AW_WORK_QUEUE_CONTRACT")
}

func TestAWQueueRepositoryPolicyPrefersIssueProjection(t *testing.T) {
	plain := workqueueslice.Bound{PolicyJSON: `{"plain":true}`}
	issues := workqueueslice.Bound{PolicyJSON: `{"issues":true}`, Issues: &workqueue.IssuesSettings{Label: "work"}}
	observer := workqueueslice.Bound{}
	require.Empty(t, WorkQueuePolicies{observer}.repositoryPolicyJSON())
	require.JSONEq(t, `{"plain":true}`, WorkQueuePolicies{observer, plain}.repositoryPolicyJSON())
	require.JSONEq(t, `{"issues":true}`, WorkQueuePolicies{plain, issues}.repositoryPolicyJSON())
}
