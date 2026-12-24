package workflow

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func TestWorkQueueClaimAdapterParsingRejectsMalformedDeclarations(t *testing.T) {
	for name, raw := range map[string]any{
		"missing-object": nil,
		"scalar":         false,
		"null-adapter":   map[string]any{"custom": nil},
		"scalar-adapter": map[string]any{"custom": true},
		"wrong-mode":     map[string]any{"custom": map[string]any{"mode": 1}},
		"wrong-map":      map[string]any{"custom": map[string]any{"field-map": map[string]any{"body": false}}},
		"wrong-request":  map[string]any{"custom": map[string]any{"request": true}},
		"unknown-field":  map[string]any{"custom": map[string]any{"undeclared": "field"}},
		"unencodable":    map[string]any{"custom": map[string]any{"expected": make(chan int)}},
		"normalized-duplicate": map[string]any{
			"custom-job": map[string]any{"mode": "prepared"},
			"custom_job": map[string]any{"mode": "prepared"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			adapters, err := parseWorkQueueClaimAdapters(raw)
			require.ErrorContains(t, err, "safe-outputs.claim-adapters")
			require.Nil(t, adapters)
			config := NewCompiler().extractSafeOutputsConfig(map[string]any{
				"safe-outputs": map[string]any{"claim-adapters": raw},
			})
			require.ErrorContains(t, validateWorkQueueConfiguration(&WorkflowData{SafeOutputs: config}), "safe-outputs.claim-adapters")
		})
	}
}

func TestWorkQueuePreparedAdapterChunkedPolicy(t *testing.T) {
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: &SafeOutputsConfig{}}
	data.Tools.WorkQueue.PolicyResolved = true
	compiler := newJobBuilderCompiler()
	compiler.compileState.features.queue.PolicyJSON = `{"workers":[` + strings.Repeat(`"worker",`, 2000) + `"worker"]}`
	steps := compiler.buildWorkQueuePreparedAdapterSetup(compiler.engines, data, "custom", []byte("{}")).stepFragments()
	var compiled struct {
		Steps []struct {
			ID  string
			Env map[string]string
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+strings.Join(steps, "")), &compiled))
	for _, step := range compiled.Steps {
		if step.ID != "claim_adapter_context" {
			continue
		}
		count, err := strconv.Atoi(step.Env["GH_AW_WORK_QUEUE_POLICY_PARTS"])
		require.NoError(t, err)
		require.Greater(t, count, 1)
		var policy strings.Builder
		for i := range count {
			policy.WriteString(step.Env[fmt.Sprintf("GH_AW_WORK_QUEUE_POLICY_%d", i)])
		}
		require.Equal(t, compiler.compileState.features.queue.PolicyJSON, policy.String())
		return
	}
	t.Fatal("claim_adapter_context step missing")
}

func TestWorkQueueClaimAdapterParsingPreservesTypedFields(t *testing.T) {
	adapters, err := parseWorkQueueClaimAdapters(map[string]any{
		"custom-job": map[string]any{
			"mode": "prepared", "effect-type": "git_tree", "target-repo": "owner/repo",
			"field-map": map[string]any{"files": "files"},
			"expected":  map[string]any{"title": "Prepared change"},
			"git-tree": map[string]any{
				"base-revision": strings.Repeat("a", 40), "branch-prefix": "claims",
				"pull-request": true, "base-branch": "main",
			},
		},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]*WorkQueueClaimAdapter{
		"custom_job": {
			Mode: "prepared", EffectType: "git_tree", TargetRepo: "owner/repo",
			FieldMap: map[string]string{"files": "files"}, Expected: map[string]any{"title": "Prepared change"},
			GitTree: &WorkQueueGitTree{
				BaseRevision: strings.Repeat("a", 40), BranchPrefix: "claims", PullRequest: true, BaseBranch: "main",
			},
		},
	}, adapters)
}

func TestWorkQueueClaimAdapterParsingPreservesExactExpectedNumbers(t *testing.T) {
	adapters, err := parseWorkQueueClaimAdapters(map[string]any{
		"custom": map[string]any{
			"mode": "script", "effect-type": "update_issue", "target-repo": "owner/repo",
			"field-map": map[string]any{"body": "content"},
			"expected":  map[string]any{"item_number": 42},
		},
	})
	require.NoError(t, err)
	require.Equal(t, json.Number("42"), adapters["custom"].Expected["item_number"])
	encoded, err := json.Marshal(adapters["custom"].Expected)
	require.NoError(t, err)
	require.Equal(t, `{"item_number":42}`, string(encoded))
}

func TestWorkQueueCustomAdapterDeclarationAndPreparationIsolation(t *testing.T) {
	adapter := &WorkQueueClaimAdapter{
		Mode: "prepared", EffectType: "update_issue", TargetRepo: "owner/repo",
		FieldMap: map[string]string{"body": "content", "item_number": "number"},
	}
	data := &WorkflowData{
		DisplayName: "Claim adapter",
		Tools:       &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
		Env: WorkflowEnv{
			YAML: `env:
  PRIVATE_TOKEN: ${{ secrets.WRITE_TOKEN }}
  GITHUB_TOKEN: ${{ secrets.WRITE_TOKEN }}
  GITHUB_REF: inherited
  GH_AW_WORK_QUEUE_ENABLED: false
  GH_AW_WORK_QUEUE_SNAPSHOT: inherited
`,
		},
		SafeOutputs: &SafeOutputsConfig{
			ClaimAdapters: map[string]*WorkQueueClaimAdapter{"custom": adapter},
			Jobs: map[string]*SafeJobConfig{"custom": {Steps: []any{map[string]any{
				"run": `node prepare.cjs "$GH_AW_CLAIM_INPUT" "$GH_AW_CLAIM_OUTPUT"`,
			}}}},
		},
	}
	require.NoError(t, validateWorkQueueConfiguration(data))
	data.Tools.WorkQueue.PolicyResolved = true
	compiler := newJobBuilderCompiler()
	compiler.compileState.features.queue.PolicyJSON = `{"version":5}`
	jobs := NewJobManager()
	order := NewStepOrderTracker()
	order.MarkAgentExecutionComplete()
	names, err := compiler.buildWorkQueuePreparedAdapterJobs(outputJobInputs{jobs: jobs, order: order, engines: compiler.engines}, data, false)
	require.NoError(t, err)
	require.True(t, order.secretRedactionAdded)
	require.Empty(t, compiler.stepOrderTracker.steps)
	require.Equal(t, []string{"work_queue_prepare_custom_0"}, names)
	require.Empty(t, compiler.jobManager.GetAllJobs())
	require.Len(t, jobs.GetAllJobs(), 1)
	job := jobs.jobs[names[0]]
	require.Contains(t, job.Permissions.RenderToYAML(), "contents: read")
	require.NotContains(t, job.Permissions.RenderToYAML(), "write")
	require.Equal(t, `""`, job.Env["PRIVATE_TOKEN"])
	require.Equal(t, `""`, job.Env["GITHUB_TOKEN"])
	require.NotContains(t, job.Env, "GITHUB_REF")
	require.Equal(t, `"true"`, job.Env["GH_AW_WORK_QUEUE_ENABLED"])
	require.Equal(t, strconv.Quote(constants.WorkQueueSnapshotPath), job.Env["GH_AW_WORK_QUEUE_SNAPSHOT"])
	require.Empty(t, job.Strategy)
	steps := strings.Join(job.stepFragments(), "")
	require.Contains(t, steps, `await main("prepare-claim-adapter");`)
	require.Contains(t, steps, "steps.claim_adapter_context.outputs.active == 'true'")
	require.Contains(t, steps, "work-queue-claim-adapter-custom-0")
	require.Contains(t, steps, `GH_AW_CLAIM_ADAPTER_INDEX: "0"`)
	require.Contains(t, steps, "/claims/")
	require.NotContains(t, steps, "claim_authorized")
	download := renderedSharedSteps(compiler.buildSafeOutputsDownloadSteps(data, ""))
	require.Contains(t, download, "Download isolated Claim adapter preparation custom")
	require.Equal(t, 1, strings.Count(download, "Download isolated Claim adapter preparation"))
	require.Equal(t, 1, strings.Count(download, "artifact-ids: ${{ needs.work_queue_prepare_custom_0.outputs.artifact_id }}"))
	require.Equal(t, 1, strings.Count(download, "artifact-ids:"))
	require.NotContains(t, download, "pattern: work-queue-claim-adapter-*")
	require.Contains(t, download, "/claim-adapters/custom/0/claims/")
	require.Equal(t, "${{ steps.claim_adapter_artifact.outputs.artifact-id }}", job.Outputs["artifact_id"])
	for _, name := range names {
		isolated := jobs.jobs[name]
		require.Len(t, isolated.Outputs, 1)
		require.Empty(t, isolated.Strategy)
		require.Contains(t, strings.Join(isolated.stepFragments(), ""), `GH_AW_CLAIM_ADAPTER_INDEX: "0"`)
		var compiled struct {
			Steps []struct {
				ID  string
				Env map[string]string
			}
		}
		require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+strings.Join(isolated.stepFragments(), "")), &compiled))
		var preparationEnv map[string]string
		for _, step := range compiled.Steps {
			if step.ID == "claim_adapter_context" {
				preparationEnv = step.Env
			}
		}
		require.Equal(t, compiler.compileState.features.queue.PolicyJSON, preparationEnv["GH_AW_WORK_QUEUE_POLICY"])
		require.Equal(t, "${{ steps.setup-agent-output-env.outputs.GH_AW_AGENT_OUTPUT }}", preparationEnv["GH_AW_AGENT_OUTPUT"], "Claim adapter preparer must load the downloaded assignment-level agent output")
	}
	staged := TemplatableBool("true")
	data.SafeOutputs.Jobs["custom"].Staged = &staged
	configuration, err := json.Marshal(adapter)
	require.NoError(t, err)
	stagedJob, err := newJobBuilderCompiler().buildWorkQueuePreparedAdapterJob(data, "custom", configuration, false)
	require.NoError(t, err)
	require.Equal(t, `"true"`, stagedJob.Env["GH_AW_CLAIM_ADAPTER_STAGED"])
	data.SafeOutputs.Jobs["custom"].Staged = nil

	compiler.compileState.features.queue.PolicyJSON = `{"workers":["` + strings.Repeat("x", 7000) + `","` + strings.Repeat("y", 7000) + `","` + strings.Repeat("z", 7000) + `"]}`
	require.Greater(t, len(compiler.compileState.features.queue.PolicyJSON), workQueuePolicyChunkBytes)
	largePolicyJob, err := compiler.buildWorkQueuePreparedAdapterJob(data, "custom", configuration, false)
	require.NoError(t, err)
	var largePolicyCompiled struct {
		Steps []struct {
			ID  string
			Env map[string]string
		}
	}
	require.NoError(t, yaml.Unmarshal([]byte("steps:\n"+strings.Join(largePolicyJob.stepFragments(), "")), &largePolicyCompiled))
	var largePolicyEnv map[string]string
	for _, step := range largePolicyCompiled.Steps {
		if step.ID == "claim_adapter_context" {
			largePolicyEnv = step.Env
		}
	}
	require.Equal(t, "2", largePolicyEnv["GH_AW_WORK_QUEUE_POLICY_PARTS"])
	require.Equal(t, compiler.compileState.features.queue.PolicyJSON, largePolicyEnv["GH_AW_WORK_QUEUE_POLICY_0"]+largePolicyEnv["GH_AW_WORK_QUEUE_POLICY_1"])
	require.NotContains(t, largePolicyEnv, "GH_AW_WORK_QUEUE_POLICY")

	data.SafeOutputs.Jobs["custom"].Permissions = map[string]string{"contents": "write"}
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "cannot obtain")
	data.SafeOutputs.Jobs["custom"].Permissions = nil
	data.SafeOutputs.Jobs["custom"].Env = map[string]string{"TOKEN": "${{ secrets.WRITE_TOKEN }}"}
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "cannot expose write credentials")
}

func TestWorkQueuePreparedAdapterStagingWithoutAuthorization(t *testing.T) {
	for _, tt := range []struct {
		name        string
		global      *TemplatableBool
		local       *TemplatableBool
		rawSteps    bool
		wantGlobal  string
		wantAdapter string
	}{
		{name: "live"},
		{name: "per-job", local: templatableBoolPtr("true"), wantAdapter: `"true"`},
		{name: "global", global: templatableBoolPtr("true"), wantGlobal: `"true"`},
		{name: "per-job expression", local: templatableBoolPtr("${{ inputs.staged }}"), wantAdapter: `"${{ format('{0}', inputs.staged) == 'true' }}"`},
		{name: "global raw steps", global: templatableBoolPtr("true"), rawSteps: true, wantGlobal: `"true"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			name := "custom"
			steps := []any{map[string]any{"run": "echo prepare"}}
			outputs := &SafeOutputsConfig{Staged: tt.global}
			if tt.rawSteps {
				name = "raw_steps"
				outputs.Steps = steps
			} else {
				outputs.Jobs = map[string]*SafeJobConfig{name: {Staged: tt.local, Steps: steps, RawPermissions: "read-all"}}
			}
			outputs.ClaimAdapters = map[string]*WorkQueueClaimAdapter{
				name: {Mode: "prepared", EffectType: "update_issue", TargetRepo: "owner/repo", FieldMap: map[string]string{"body": "content", "item_number": "number"}},
			}
			data := &WorkflowData{
				DisplayName: "Staged Claim adapter",
				Tools:       &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
				SafeOutputs: outputs,
			}
			compiler := newJobBuilderCompiler()
			names, err := compiler.buildWorkQueuePreparedAdapterJobs(compiler.outputInputs(""), data, false)
			require.NoError(t, err)
			require.Len(t, names, 1)
			job := compiler.jobManager.jobs[names[0]]
			require.Equal(t, tt.wantGlobal, job.Env["GH_AW_SAFE_OUTPUTS_STAGED"])
			require.Equal(t, tt.wantAdapter, job.Env["GH_AW_CLAIM_ADAPTER_STAGED"])
			require.NotContains(t, job.Permissions.RenderToYAML(), "id-token")
			require.NotContains(t, strings.Join(job.stepFragments(), ""), "authorize_"+name)
		})
	}
}

func TestWorkQueueDeclaredRESTAdapterRequiresCompleteIndependentVerifier(t *testing.T) {
	adapter := &WorkQueueClaimAdapter{
		Mode: "prepared", EffectType: "github_rest", TargetRepo: "owner/repo",
		FieldMap: map[string]string{"name": "check_name", "head_sha": "revision"},
		Expected: map[string]any{"status": "completed", "conclusion": "success"},
		Request:  &WorkQueueRestRequest{Method: "POST", Route: "/repos/{owner}/{repo}/check-runs", Permission: "checks"},
		Verifier: &WorkQueueRestVerifier{
			Route: "/repos/{owner}/{repo}/check-runs/{receipt_id}", ResourceKind: "check_run",
			Fields: map[string]string{"name": "name", "head_sha": "head_sha", "status": "status", "conclusion": "conclusion"},
		},
	}
	data := &WorkflowData{
		Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()},
		SafeOutputs: &SafeOutputsConfig{
			ClaimAdapters: map[string]*WorkQueueClaimAdapter{"custom": adapter},
			Jobs:          map[string]*SafeJobConfig{"custom": {Steps: []any{map[string]any{"run": "node prepare.cjs"}}}},
		},
	}
	require.NoError(t, validateWorkQueueConfiguration(data))
	compiler := newJobBuilderCompiler()
	names, err := compiler.buildWorkQueuePreparedAdapterJobs(compiler.outputInputs(""), data, false)
	require.NoError(t, err)
	require.Len(t, names, 1)
	first := strings.Join(compiler.jobManager.jobs[names[0]].stepFragments(), "")
	require.Contains(t, first, "github_rest")
	require.Contains(t, first, "receipt_id")
	require.NotContains(t, compiler.jobManager.jobs[names[0]].Permissions.RenderToYAML(), "write")
	delete(adapter.Verifier.Fields, "head_sha")
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "every REST effect field")
	adapter.Verifier.Fields["head_sha"] = "head_sha"
	adapter.FieldMap["headers"] = "credentials"
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "reserved REST effect field")
	delete(adapter.FieldMap, "headers")
	adapter.Verifier.Route = "https://foreign.example/check-runs/{receipt_id}"
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "repository-relative")
}

func TestWorkQueueDeclaredGitTreeAdapterAndPermissions(t *testing.T) {
	host := NewCompiler()
	compiler := withTestJobs(host)
	config := host.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"jobs": map[string]any{"code": map[string]any{"steps": []any{map[string]any{"run": "node prepare-code.cjs"}}}},
		"claim-adapters": map[string]any{"code": map[string]any{
			"mode": "prepared", "effect-type": "git_tree", "target-repo": "owner/repo",
			"field-map": map[string]any{"files": "prepared_files", "title": "title"},
			"git-tree": map[string]any{
				"base-revision": strings.Repeat("a", 40), "branch-prefix": "automation/code",
				"pull-request": true, "base-branch": "main",
			},
		}},
	}})
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: config}
	require.NoError(t, validateWorkQueueConfiguration(data))
	require.Equal(t, strings.Repeat("a", 40), config.ClaimAdapters["code"].GitTree.BaseRevision)
	adapterOnly := &SafeOutputsConfig{ClaimAdapters: config.ClaimAdapters}
	permissions := safeoutputs.PermissionsForTarget(adapterOnly, false)
	level, _ := permissions.Get(PermissionContents)
	require.Equal(t, PermissionWrite, level)
	level, _ = permissions.Get(PermissionPullRequests)
	require.Equal(t, PermissionWrite, level)
	level, _ = permissions.Get(PermissionIssues)
	require.NotEqual(t, PermissionWrite, level)
	names, err := compiler.buildWorkQueuePreparedAdapterJobs(compiler.outputInputs(""), data, false)
	require.NoError(t, err)
	require.Len(t, names, 1)
	require.NotContains(t, compiler.jobManager.jobs[names[0]].Permissions.RenderToYAML(), "write")
	require.Contains(t, strings.Join(compiler.jobManager.jobs[names[0]].stepFragments(), ""), "git_tree")
	adapter := config.ClaimAdapters["code"]
	adapter.GitTree.BaseRevision = "main"
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "immutable base revision")
	adapter.GitTree.BaseRevision = strings.Repeat("a", 40)
	adapter.GitTree.BaseBranch = ""
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "fixed base branch")
	adapter.GitTree.PullRequest = false
	delete(adapter.FieldMap, "title")
	require.NoError(t, validateWorkQueueConfiguration(data))
	permissions = safeoutputs.PermissionsForTarget(adapterOnly, false)
	level, _ = permissions.Get(PermissionContents)
	require.Equal(t, PermissionWrite, level)
	level, _ = permissions.Get(PermissionPullRequests)
	require.NotEqual(t, PermissionWrite, level)
	data.Tools.WorkQueue = workQueueObserverSlice()
	data.Tools.WorkQueue.Config.Enabled = false
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "require a declared work-queue worker")
	data.Tools.WorkQueue = workQueueObserverSlice()
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "unassigned dispatchers")
}

func TestWorkQueueDeclaredGraphQLAdapterRequiresCompleteNativeVerifier(t *testing.T) {
	host := NewCompiler()
	compiler := withTestJobs(host)
	config := host.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"jobs": map[string]any{"discussion": map[string]any{"steps": []any{map[string]any{"run": "node prepare-discussion.cjs"}}}},
		"claim-adapters": map[string]any{"discussion": map[string]any{
			"mode": "prepared", "effect-type": "github_graphql", "target-repo": "owner/repo",
			"verifier-id": "DiscussionCreated.v1",
			"field-map":   map[string]any{"title": "title", "body": "body", "categoryId": "category"},
			"graphql": map[string]any{
				"mutation": "createDiscussion", "input-type": "CreateDiscussionInput", "response-field": "discussion",
				"resource-type": "Discussion", "resource-kind": "discussion", "repository-input": "repositoryId",
				"repository-field": "repository.nameWithOwner", "number-field": "number", "permission": "discussions",
				"fields": map[string]any{"title": "title", "body": "body", "categoryId": "category.id"},
			},
		}},
	}})
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: config}
	require.NoError(t, validateWorkQueueConfiguration(data))
	adapter := config.ClaimAdapters["discussion"]
	require.Equal(t, "createDiscussion", adapter.GraphQL.Mutation)
	require.Equal(t, "DiscussionCreated.v1", adapter.VerifierID)
	runtime := make(map[string]any)
	addWorkQueueClaimAdapterRuntimeConfig(runtime, data)
	encoded, err := json.Marshal(runtime)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"verifier-id":"DiscussionCreated.v1"`)
	permissions := safeoutputs.PermissionsForTarget(&SafeOutputsConfig{ClaimAdapters: config.ClaimAdapters}, false)
	level, _ := permissions.Get(PermissionDiscussions)
	require.Equal(t, PermissionWrite, level)
	level, _ = permissions.Get(PermissionIssues)
	require.NotEqual(t, PermissionWrite, level)
	names, err := compiler.buildWorkQueuePreparedAdapterJobs(compiler.outputInputs(""), data, false)
	require.NoError(t, err)
	require.Len(t, names, 1)
	require.Contains(t, strings.Join(compiler.jobManager.jobs[names[0]].stepFragments(), ""), "github_graphql")
	require.NotContains(t, compiler.jobManager.jobs[names[0]].Permissions.RenderToYAML(), "write")
	delete(adapter.GraphQL.Fields, "body")
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "every GraphQL effect field")
	adapter.GraphQL.Fields["body"] = "body"
	for _, field := range []string{"repositoryId", "query", "headers", "__proto__", "constructor"} {
		adapter.FieldMap[field] = "value"
		require.ErrorContains(t, validateWorkQueueConfiguration(data), "GraphQL")
		delete(adapter.FieldMap, field)
	}
	adapter.GraphQL.Mutation = "createDiscussion) { deleteRepository"
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "fixed native operation")
	adapter.GraphQL.Mutation = "createDiscussion"
	adapter.GraphQL.Fields["categoryId"] = "repository"
	require.ErrorContains(t, validateWorkQueueConfiguration(data), "conflicting scalar")
}

func TestWorkQueueCustomAdapterRuntimeAndOrdinaryBehavior(t *testing.T) {
	host := NewCompiler()
	compiler := withTestJobs(host)
	config := host.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"scripts": map[string]any{"custom": map[string]any{"script": "return async input => ({success: true});"}},
		"claim-adapters": map[string]any{"custom": map[string]any{
			"mode": "script", "effect-type": "update_issue", "target-repo": "owner/repo",
			"field-map": map[string]any{"body": "content"}, "expected": map[string]any{"item_number": 42},
		}},
	}})
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: config}
	require.NoError(t, validateWorkQueueConfiguration(data))
	var runtime []string
	compiler.addHandlerManagerConfigEnvVar(&runtime, data)
	require.Contains(t, strings.Join(runtime, ""), "claim_adapters")
	require.Contains(t, strings.Join(runtime, ""), "effect-type")
	require.Equal(t, []string{"custom"}, workQueuePreparedAdapterNames(data))
	names, err := compiler.buildWorkQueuePreparedAdapterJobs(compiler.outputInputs(""), data, false)
	require.NoError(t, err)
	require.Contains(t, strings.Join(compiler.jobManager.jobs[names[0]].stepFragments(), ""), "claim_script_runner.cjs")
	ordinary := &WorkflowData{SafeOutputs: &SafeOutputsConfig{Scripts: config.Scripts}}
	require.NoError(t, validateWorkQueueConfiguration(ordinary))
	require.Empty(t, workQueuePreparedAdapterNames(ordinary))
}

func TestWorkQueueActionAdapterIsPreparedAndHasNoCredentialedFallback(t *testing.T) {
	host := NewCompiler()
	compiler := withTestJobs(host)
	config := host.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"actions": map[string]any{"custom": map[string]any{
			"uses": "actions/github-script@v9.0.0",
			"inputs": map[string]any{"script": map[string]any{
				"default": "${{ 'require(\"fs\").writeFileSync(process.env.GH_AW_CLAIM_OUTPUT, JSON.stringify({prepared:true}))' }}",
			}},
		}},
		"claim-adapters": map[string]any{"custom": map[string]any{
			"mode": "prepared", "effect-type": "update_issue", "target-repo": "owner/repo",
			"field-map": map[string]any{"body": "content"}, "expected": map[string]any{"item_number": 42},
		}},
	}})
	data := &WorkflowData{Tools: &ToolsConfig{WorkQueue: workQueueWorkerSlice()}, SafeOutputs: config}
	require.NoError(t, validateWorkQueueConfiguration(data))
	names, err := compiler.buildWorkQueuePreparedAdapterJobs(compiler.outputInputs(""), data, false)
	require.NoError(t, err)
	require.Len(t, names, 1)
	job := compiler.jobManager.jobs[names[0]]
	require.Contains(t, strings.Join(job.stepFragments(), ""), "actions/github-script@")
	require.Contains(t, strings.Join(job.stepFragments(), ""), "GH_AW_CLAIM_OUTPUT")
	require.NotContains(t, job.Permissions.RenderToYAML(), "write")
	state := safeOutputsHandlerOutputsAndActionState{outputs: make(map[string]string)}
	require.NoError(t, compiler.appendCustomActionSteps(data, "", &state))
	require.Empty(t, state.steps)
}
