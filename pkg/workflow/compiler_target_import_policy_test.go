//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
)

func TestCompileWorkflowCrossWorkflowReads(t *testing.T) {
	dir := makeTestWorkflowsDir(t)
	createWorker(t, dir, "callee", "")
	writeWorkflowFile(t, dir, "receiver.lock.yml", "on:\n  workflow_dispatch:\n    inputs:\n      gh_aw_continuation: {type: string}\n")
	writeWorkflowFile(t, dir, "stale.md", "---\non: workflow_dispatch\n---\nWorker.\n")
	writeWorkflowFile(t, dir, "stale.lock.yml", "on: push\n")
	writeWorkflowFile(t, dir, "nested.md", "{{#runtime-import /.github/workflows/invalid.lock.yml}}")
	writeWorkflowFile(t, dir, "invalid.lock.yml", "value: ${{ secrets.PRIVATE }}")
	const continuation = "safe-outputs:\n  request-continuation: {route: dispatch, workflow: receiver}\n"
	writeWorkflowFile(t, dir, "shared.md", "---\n"+continuation+"---\n")

	for _, tc := range []struct {
		name, config, prompt, wantErr string
	}{
		{"call", "safe-outputs:\n  call-workflow:\n    workflows: [callee]\n", "", ""},
		{"missing-call", "safe-outputs:\n  call-workflow:\n    workflows: [absent]\n", "", "not found"},
		{"dispatch", "safe-outputs:\n  dispatch-workflow:\n    workflows: [receiver]\n", "", ""},
		{"stale-dispatch", "safe-outputs:\n  dispatch-workflow:\n    workflows: [stale]\n", "", "does not support workflow_dispatch"},
		{"continuation", continuation, "", ""},
		{"imported-continuation", "imports: [shared.md]\n", "", ""},
		{"missing-continuation", "safe-outputs:\n  request-continuation: {route: dispatch, workflow: absent}\n", "", "not found"},
		{"missing-runtime", "", "{{#runtime-import absent.lock.yml}}", ""},
		{"runtime", "", "{{#runtime-import .github/workflows/receiver.lock.yml:1-2}}", ""},
		{"nested-runtime", "", "{{#runtime-import nested.md}}", "secrets.PRIVATE"},
		{"hash-only", "inlined-imports: false\n", "<!-- {{#runtime-import receiver.lock.yml}} -->", ""},
	} {
		file := tc.name + ".md"
		writeWorkflowFile(t, dir, file, "---\non: workflow_dispatch\n"+tc.config+"---\nRun the task.\n"+tc.prompt)
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := NewCompiler(WithNoEmit(true))
			err := c.CompileWorkflow(filepath.Join(dir, file))
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.True(t, c.ReadOtherWorkflow())
		})
	}
	t.Run("standalone", func(t *testing.T) {
		t.Parallel()
		standalone := makeTestWorkflowsDir(t)
		writeWorkflowFile(t, standalone, "unrelated.md", "---\non: workflow_dispatch\n---\nUnrelated workflow.\n")
		writeWorkflowFile(t, standalone, "ordinary.md", "---\non: workflow_dispatch\n---\nRun the task.\n")
		c := NewCompiler(WithNoEmit(true))
		require.NoError(t, c.CompileWorkflow(filepath.Join(standalone, "ordinary.md")))
		require.False(t, c.ReadOtherWorkflow())
	})
}

func TestCrossWorkflowReadsThroughRuntimeImportSymlink(t *testing.T) {
	dir := makeTestWorkflowsDir(t)
	require.NoError(t, os.Symlink("worker.lock.yml", filepath.Join(dir, "alias.txt")))
	writeWorkflowFile(t, dir, "caller.md", "---\non: workflow_dispatch\n---\n{{#runtime-import alias.txt}}")
	path := filepath.Join(dir, "caller.md")
	c := NewCompiler(WithNoEmit(true))
	require.NoError(t, c.CompileWorkflow(path))
	require.True(t, c.ReadOtherWorkflow(), "dangling link to a missing lock")
	writeWorkflowFile(t, dir, "worker.lock.yml", "value: ${{ secrets.PRIVATE }}")
	require.ErrorContains(t, c.CompileWorkflow(path), "secrets.PRIVATE")
	require.True(t, c.ReadOtherWorkflow(), "stale lock reached through an alias")
}

func TestCrossWorkflowReadsThroughRuntimeImportSymlinkChain(t *testing.T) {
	dir := makeTestWorkflowsDir(t)
	require.NoError(t, os.Symlink("intermediate.txt", filepath.Join(dir, "alias.txt")))
	require.NoError(t, os.Symlink("worker.lock.yml", filepath.Join(dir, "intermediate.txt")))
	writeWorkflowFile(t, dir, "caller.md", "---\non: workflow_dispatch\n---\n{{#runtime-import alias.txt}}")
	path := filepath.Join(dir, "caller.md")
	c := NewCompiler(WithNoEmit(true))
	require.NoError(t, c.CompileWorkflow(path))
	require.True(t, c.ReadOtherWorkflow(), "chain ending at a missing lock")
	writeWorkflowFile(t, dir, "contents.txt", "value: ${{ secrets.PRIVATE }}")
	require.NoError(t, os.Symlink("contents.txt", filepath.Join(dir, "worker.lock.yml")))
	require.ErrorContains(t, c.CompileWorkflow(path), "secrets.PRIVATE")
	require.True(t, c.ReadOtherWorkflow(), "lock encountered within the chain")
}

func TestCrossWorkflowReadsReset(t *testing.T) {
	t.Parallel()
	dir := makeTestWorkflowsDir(t)
	writeWorkflowFile(t, dir, "standalone.md", "---\non: workflow_dispatch\n---\n{{#runtime-import notes.md}}")
	writeWorkflowFile(t, dir, "reader.md", "---\non: workflow_dispatch\n---\n{{#runtime-import missing.lock.yml}}")
	c := NewCompiler(WithNoEmit(true))
	standalone := filepath.Join(dir, "standalone.md")
	data, err := c.ParseWorkflowFile(standalone)
	require.NoError(t, err)
	require.NoError(t, c.CompileWorkflow(filepath.Join(dir, "reader.md")))
	require.True(t, c.ReadOtherWorkflow())
	require.NoError(t, c.CompileWorkflowData(data, standalone))
	require.False(t, c.ReadOtherWorkflow())
	require.NoError(t, c.CompileWorkflow(filepath.Join(dir, "reader.md")))
	require.True(t, c.ReadOtherWorkflow())
	require.Error(t, c.CompileWorkflow(filepath.Join(dir, "missing.md")))
	require.False(t, c.ReadOtherWorkflow())
}

func TestSourceOnlyCallWorkflowImportedConstants(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "defaults.md"), []byte("---\nconstants:\n  trigger: &trigger workflow_call\n  value: &value hello\n---\n"), 0o600))
	target := filepath.Join(dir, "worker.md")
	source := "---\nimports: [defaults.md]\non:\n  workflow_call:\n    inputs:\n      message: {type: string, default: *value}\n---\nWorker.\n"
	require.NoError(t, os.WriteFile(target, []byte(source), 0o600))
	c := NewAuthorizationVerificationCompiler(root)
	data := &WorkflowData{SafeOutputs: &SafeOutputsConfig{CallWorkflow: &CallWorkflowConfig{Workflows: []string{"worker"}}}}
	caller := filepath.Join(dir, "caller.md")
	require.NoError(t, testWorkflowTargets(c).validateCallWorkflow(data.SafeOutputs, caller))
	inputs, err := extractMDWorkflowCallInputs(target, c.getSharedImportCache())
	require.NoError(t, err)
	require.Equal(t, "hello", inputs["message"].(map[string]any)["default"])
	tools, err := generateDynamicTools(new(workflowReadRecorder), data, caller, c.getSharedImportCache())
	require.NoError(t, err)
	require.NotEmpty(t, tools)
	job, err := c.standaloneSteps().buildCallWorkflowJob(NewJobManager(), data, "worker", caller)
	require.NoError(t, err)
	require.Contains(t, job.With, "message")
	require.Contains(t, c.getSharedImportCache().ResolvedLocalFiles(), filepath.Join(dir, "defaults.md"))

	require.NoError(t, os.WriteFile(target, []byte("---\nimports: [defaults.md]\non: *trigger\n---\n"), 0o600))
	hasCall, err := mdHasWorkflowCall(target, c.getSharedImportCache())
	require.NoError(t, err)
	require.True(t, hasCall)
	require.NoError(t, testWorkflowTargets(c).validateCallWorkflow(data.SafeOutputs, caller))
}

func TestTargetReadersRespectImportPolicy(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	target := filepath.Join(dir, "worker.md")
	caller := filepath.Join(dir, "caller.md")
	source := "---\nimports: [owner/repo/defaults.md@" + sha + "]\non:\n  workflow_dispatch:\n    inputs:\n      gh_aw_continuation: {type: string, default: *value}\ntools:\n  work-queue: {worker: true}\n---\nWorker.\n"
	require.NoError(t, os.WriteFile(target, []byte(source), 0o600))
	cache := parser.NewImportCache(root)
	_, err := cache.Set("owner", "repo", "defaults.md", sha, []byte("---\nconstants:\n  value: &value ''\n---\n"))
	require.NoError(t, err)
	cache.SetReadOnly(true)
	worker, err := mdHasWorkQueueWorker(target, cache)
	require.NoError(t, err)
	require.True(t, worker)
	_, err = extractMDWorkflowDispatchInputs(target, cache)
	require.NoError(t, err)

	localOnly := parser.NewImportCache(root)
	localOnly.SetLocalOnlyRoot(root)
	compiler := NewAuthorizationVerificationCompiler(root)
	dispatchData := &WorkflowData{SafeOutputs: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}}}}
	callData := &WorkflowData{SafeOutputs: &SafeOutputsConfig{CallWorkflow: &CallWorkflowConfig{Workflows: []string{"worker"}}}}
	readers := map[string]func() error{
		"dispatch":    func() error { _, err := mdHasWorkflowDispatch(target, localOnly); return err },
		"call":        func() error { _, err := mdHasWorkflowCall(target, localOnly); return err },
		"queue":       func() error { _, err := mdHasWorkQueueTools(target, localOnly); return err },
		"worker":      func() error { _, err := mdHasWorkQueueWorker(target, localOnly); return err },
		"inputs":      func() error { _, err := extractMDWorkflowDispatchInputs(target, localOnly); return err },
		"permissions": func() error { _, err := extractPermissionsFromMDFile(target, localOnly); return err },
		"discovery": func() error {
			_, err := discoverWorkQueueWorkers(new(workflowReadRecorder), caller, false, localOnly)
			return err
		},
		"continuation": func() error {
			_, _, err := resolveRequestContinuationDispatchTarget(new(workflowReadRecorder), "worker", caller, localOnly)
			return err
		},
		"continuation worker route": func() error {
			build := compiler.standaloneSteps()
			_, err := build.settings.workQueueWorkerContinuationRoute(build.engines, target)
			return err
		},
		"compiler dispatch validation": func() error {
			return testWorkflowTargets(compiler).validateDispatchWorkflow(dispatchData, caller, compiler.repositorySlug)
		},
		"compiler call validation": func() error { return testWorkflowTargets(compiler).validateCallWorkflow(callData.SafeOutputs, caller) },
		"call job": func() error {
			_, err := compiler.standaloneSteps().buildCallWorkflowJob(NewJobManager(), callData, "worker", caller)
			return err
		},
		"dispatch mapping": func() error {
			return populateDispatchWorkflowFiles(new(workflowReadRecorder), dispatchData.SafeOutputs, isWorkQueueParticipant(dispatchData), caller, localOnly)
		},
		"dynamic tools": func() error {
			_, err := generateToolsMetaJSON(new(workflowReadRecorder), dispatchData, caller, localOnly)
			return err
		},
		"call dynamic tools": func() error {
			_, err := generateToolsMetaJSON(new(workflowReadRecorder), callData, caller, localOnly)
			return err
		},
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, read(), "protected verification requires local dependency inputs")
		})
	}
	missing := parser.NewImportCache(t.TempDir())
	missing.SetReadOnly(true)
	_, err = extractMDWorkflowDispatchInputs(target, missing)
	require.ErrorContains(t, err, "is not cached")
}

func TestWorkerContinuationRouteRejectsMalformedConfiguration(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "worker.md")
	require.NoError(t, os.WriteFile(path, []byte("---\nsafe-outputs:\n  request-continuation:\n    route: invalid\n---\n"), 0o600))
	build := NewAuthorizationVerificationCompiler(root).standaloneSteps()
	_, err := build.settings.workQueueWorkerContinuationRoute(build.engines, path)
	require.Error(t, err)
}

func TestDispatchMappingSkipsSourceWithoutClaimInput(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	target := filepath.Join(dir, "worker")
	require.NoError(t, os.WriteFile(target+".md", []byte("---\nimports: [owner/repo/defaults.md@0123456789abcdef0123456789abcdef01234567]\non: workflow_dispatch\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(target+".lock.yml", []byte("on:\n  workflow_dispatch:\n    inputs:\n      aw_context: {type: string}\n"), 0o600))
	data := &WorkflowData{
		Tools:       &ToolsConfig{WorkQueue: workQueueObserverSlice()},
		SafeOutputs: &SafeOutputsConfig{DispatchWorkflow: &DispatchWorkflowConfig{Workflows: []string{"worker"}}},
	}
	c := NewAuthorizationVerificationCompiler(root)
	require.NoError(t, populateDispatchWorkflowFiles(new(workflowReadRecorder), data.SafeOutputs, isWorkQueueParticipant(data), filepath.Join(dir, "caller.md"), c.getSharedImportCache()))
	require.Equal(t, []string{"worker"}, data.SafeOutputs.DispatchWorkflow.AwContextWorkflows)
	require.Empty(t, data.SafeOutputs.DispatchWorkflow.WorkQueueWorkflows)
}

func TestEarlyFrontmatterUsesCompilerImportPolicy(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	root := t.TempDir()
	path := filepath.Join(root, "workflow.md")
	source := "---\nimports: [owner/repo/defaults.md@" + sha + "]\non: *trigger\n---\nPrompt.\n"
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	c := NewFileCompiler(CompilerOptions{ReadOnly: true})
	c.gitRoot = root
	_, err := c.parseFrontmatter(path, &source)
	require.ErrorContains(t, err, "is not cached")
	_, err = c.parseFrontmatter(path, nil)
	require.ErrorContains(t, err, "is not cached")
	verification := NewAuthorizationVerificationCompiler(root)
	_, err = verification.parseFrontmatter(path, &source)
	require.ErrorContains(t, err, "protected verification requires local dependency inputs")
	_, err = verification.parseFrontmatter(path, nil)
	require.ErrorContains(t, err, "protected verification requires local dependency inputs")
	_, err = parser.NewImportCache(root).Set("owner", "repo", "defaults.md", sha, []byte("---\nconstants:\n  trigger: &trigger push\n---\n"))
	require.NoError(t, err)
	result, err := c.parseFrontmatter(path, nil)
	require.NoError(t, err)
	require.Equal(t, "push", result.frontmatterResult.Frontmatter["on"])
	_, err = verification.parseFrontmatter(path, &source)
	require.ErrorContains(t, err, "protected verification requires local dependency inputs")
}

func TestResolveEffectiveEngineIDImportedConstants(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "workflow.md")
	require.NoError(t, os.WriteFile(filepath.Join(root, "defaults.md"), []byte("---\nconstants:\n  engine: &engine copilot\n---\n"), 0o600))
	source := "---\nimports: [defaults.md]\non: workflow_dispatch\nengine: *engine\n---\nPrompt.\n"
	c := NewAuthorizationVerificationCompiler(root)
	id, err := c.ResolveEffectiveEngineID(source, path)
	require.NoError(t, err)
	require.Equal(t, "copilot", id)
	require.Contains(t, c.getSharedImportCache().ResolvedLocalFiles(), filepath.Join(root, "defaults.md"))

	remote := "---\nimports: [owner/repo/defaults.md@0123456789abcdef0123456789abcdef01234567]\non: workflow_dispatch\nengine: *engine\n---\nPrompt.\n"
	_, err = c.ResolveEffectiveEngineID(remote, path)
	require.ErrorContains(t, err, "protected verification requires local dependency inputs")
	_, configErr := c.ResolveEffectiveEngineConfig(remote, path)
	require.EqualError(t, configErr, err.Error())
}
