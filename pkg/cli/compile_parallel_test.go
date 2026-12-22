//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileDirectoryWorkers(t *testing.T) {
	err := validateCompileConfig(CompileConfig{Workers: -1})
	require.ErrorContains(t, err, "got -1")
	require.ErrorContains(t, err, "--workers 1")
	for _, config := range []CompileConfig{
		{}, {Workers: 1}, {Workers: 4, Watch: true}, {Workers: 4, ForceRefreshActionPins: true},
		{Workers: 4, MCPProgressFile: "progress.json"},
	} {
		assert.Equal(t, 1, config.directoryWorkers(6))
	}
	config := CompileConfig{Workers: 4}
	assert.Equal(t, 1, config.directoryWorkers(1))
	assert.Equal(t, 2, config.directoryWorkers(2))
	assert.Equal(t, 4, config.directoryWorkers(6))
}

func TestCompileParallelReplaysLocalIncludes(t *testing.T) {
	for _, name := range []string{"missing lock", "symlink destination", "alias.LOCK.YML", "alias.txt"} {
		t.Run(name, func(t *testing.T) {
			files := directoryCompileFixture(t, "a-target", "b-include")
			lock := stringutil.MarkdownToLockFile(files[0])
			include := filepath.Base(lock)
			baseline := func() { require.NoError(t, os.Remove(lock)) }
			if name == "symlink destination" {
				include = "contents.txt"
				require.NoError(t, os.Symlink(include, lock))
			}
			if name != "missing lock" {
				baseline = func() {
					require.NoError(t, os.WriteFile(lock, []byte("old prompt text\n"), 0o644))
				}
				baseline()
			}
			if strings.HasPrefix(name, "alias.") {
				include = name
				require.NoError(t, os.Link(lock, filepath.Join(filepath.Dir(lock), include)))
			}
			require.NoError(t, os.WriteFile(files[1], []byte("---\non: workflow_dispatch\n---\n@include "+include+"\n"), 0o644))
			run := func(workers int) ([]byte, []byte) {
				t.Helper()
				var results []ValidationResult
				config := CompileConfig{Workers: workers, JSONOutput: true}
				stage := compilePipelineStage{compiler: createAndConfigureCompiler(config, len(files)), config: config, stats: &CompilationStats{}, results: &results}
				require.NoError(t, stage.compile(t.Context(), files, false))
				require.Len(t, results, 2)
				require.True(t, results[0].Valid)
				encoded, err := json.Marshal(results)
				require.NoError(t, err)
				content, err := os.ReadFile(stringutil.MarkdownToLockFile(files[1]))
				if results[1].Valid {
					require.NoError(t, err)
					require.NotEmpty(t, content)
					require.NoError(t, os.Remove(stringutil.MarkdownToLockFile(files[1])))
				} else {
					require.ErrorIs(t, err, os.ErrNotExist)
				}
				return encoded, content
			}
			wantResult, wantLock := run(1)
			baseline()
			gotResult, gotLock := run(4)
			assert.Equal(t, string(wantResult), string(gotResult))
			assert.Equal(t, wantLock, gotLock)
		})
	}
}

func directoryCompileFixture(t *testing.T, names ...string) []string {
	t.Helper()
	setupGitRepo(t)
	dir, err := filepath.Abs(filepath.Join(".github", "workflows"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	var files []string
	for _, name := range names {
		path := filepath.Join(dir, name+".md")
		require.NoError(t, os.WriteFile(path, []byte("---\non: workflow_dispatch\n---\nRun.\n"), 0o644))
		files = append(files, path)
	}
	return files
}

func TestCompileParallelReplay(t *testing.T) {
	files := directoryCompileFixture(t, "a-target", "b-call", "c-dispatch", "d-import", "e-blocked")
	for i, contents := range []string{
		"---\non:\n  workflow_dispatch:\n  workflow_call:\n---\nRun.\n",
		"---\non:\n  workflow_dispatch:\n  schedule: daily\nsafe-outputs:\n  call-workflow:\n    workflows: [a-target]\n---\nRun.\n",
		"---\non: workflow_dispatch\nsafe-outputs:\n  dispatch-workflow:\n    workflows: [alias]\n---\nRun.\n",
		"---\non: workflow_dispatch\n---\n{{#runtime-import .github/prompt.txt}}\n",
	} {
		require.NoError(t, os.WriteFile(files[i], []byte(contents), 0o644))
	}
	blocked := stringutil.MarkdownToLockFile(files[4])
	require.NoError(t, os.WriteFile(blocked, []byte("unchanged"), 0o644))
	require.NoError(t, os.WriteFile(compileSBOMPath(blocked), []byte("{}"), 0o644))
	// Resolve .. after traversing the directory symlink, not before.
	dir := filepath.Dir(files[0])
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	require.NoError(t, os.Symlink("workflows/sub", filepath.Join(filepath.Dir(dir), "bridge")))
	require.NoError(t, os.Symlink("bridge/../a-target.lock.yml", filepath.Join(filepath.Dir(dir), "prompt.txt")))

	run := func(workers int) ([]byte, [][]byte, int) {
		t.Helper()
		target := stringutil.MarkdownToLockFile(files[0])
		// The old lock is safe to import but cannot be called or dispatched.
		// The new lock enables both triggers but contains non-prompt expressions.
		require.NoError(t, os.WriteFile(target, []byte("on: push\n"), 0o644))
		// Only replaying b-call after a-target makes its YAML alias dispatchable.
		callee := stringutil.MarkdownToLockFile(files[1])
		require.NoError(t, os.WriteFile(callee, []byte("on: push\n"), 0o644))
		require.NoError(t, os.Link(callee, filepath.Join(dir, "alias.yml")))
		var results []ValidationResult
		config := CompileConfig{Workers: workers, ScheduleSeed: "locked/repo", Validate: true, JSONOutput: true, ExplicitBoolFlags: map[string]bool{"validate": true}}
		options := workflow.CompilerOptions{
			Validate: true, Lint: true, BatchMode: true, Quiet: true,
			ActionMode: compileActionMode(config.ActionMode, config.ActionTag),
			ActionAdvisoryChecker: actioncache.NewActionAdvisoryChecker(func(context.Context, string) ([]actioncache.GitHubActionAdvisory, error) {
				return nil, errors.New("offline")
			}),
		}
		setupRepositoryContext(&options, config)
		stage := compilePipelineStage{compiler: workflow.NewFileCompiler(options), config: config, stats: &CompilationStats{}, results: &results}
		_, stderr := captureOutput(t, func() error { return stage.compile(t.Context(), files, false) })
		require.Equal(t, 1, strings.Count(stderr, "Skipped GitHub Security Advisory checks"), stderr)
		require.Len(t, results, len(files))
		require.Equal(t, 3, stage.successes)
		require.Equal(t, "locked/repo", stage.compiler.GetRepositorySlug())
		require.Len(t, results[1].workflowData.Triggers.ScheduleSources, 1)
		require.NotEmpty(t, results[3].Errors)
		require.Contains(t, results[3].Errors[0].Message, "runtime-import")
		require.NoFileExists(t, stringutil.MarkdownToLockFile(files[3]))
		require.NotEmpty(t, results[4].Errors)
		require.Equal(t, "sbom_error", results[4].Errors[0].Type)
		var locks [][]byte
		for _, file := range files[:3] {
			lock, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
			require.NoError(t, err)
			locks = append(locks, lock)
		}
		content, err := os.ReadFile(blocked)
		require.NoError(t, err)
		require.Equal(t, "unchanged", string(content))
		output, err := json.Marshal(results)
		require.NoError(t, err)
		return output, locks, stage.compiler.BatchReport().WarningCount
	}
	want, wantLocks, wantWarnings := run(1)
	require.NoError(t, os.Remove(filepath.Join(dir, "alias.yml")))
	for _, file := range files[1:3] {
		require.NoError(t, os.Remove(stringutil.MarkdownToLockFile(file)))
	}
	got, locks, warnings := run(4)
	assert.Equal(t, string(want), string(got))
	assert.Equal(t, wantLocks, locks)
	assert.Equal(t, wantWarnings, warnings)
}

func TestCompileParallelSkipsUnrelatedLockChanges(t *testing.T) {
	files := directoryCompileFixture(t, "a-changed", "b-stable", "c-worker", "d-reader", "e-later")
	dir := filepath.Dir(files[0])
	writePackageTestFile(t, dir, "c-worker.md", "---\non: workflow_dispatch\ntools:\n  work-queue:\n    worker: true\n---\nRun.\n")
	writePackageTestFile(t, dir, "d-reader.md", "---\non: workflow_dispatch\nsafe-outputs:\n  dispatch-workflow:\n    workflows: [b-stable]\n---\n{{#runtime-import .github/workflows/e-later.lock.yml}}\n")
	var calls atomic.Int32
	compiler := workflow.NewFileCompiler(workflow.CompilerOptions{
		BatchMode: true, Quiet: true,
		ConfiguredModelValidator: func(*workflow.WorkflowData) []string {
			calls.Add(1)
			return nil
		},
	})
	require.NoError(t, compiler.CompileWorkflow(files[1]))
	calls.Store(0)
	var results []ValidationResult
	stage := compilePipelineStage{compiler: compiler, config: CompileConfig{Workers: 4}, stats: &CompilationStats{}, results: &results}
	require.NoError(t, stage.compile(t.Context(), files, false))
	require.Equal(t, len(files), stage.successes, "%+v", results)
	require.EqualValues(t, len(files), calls.Load(), "Markdown siblings and stable or later locks should not trigger replay")
}

func TestCompileParallelPluginResolutionFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh is not supported on Windows")
	}
	prependFakeGH(t, `case "$*" in
  *"/repos/example/plugin/commits/missing"*) echo 'plugin ref not found' >&2 ;;
esac
exit 1
`)
	files := directoryCompileFixture(t, "a-plugin", "b-plugin")
	for _, file := range files {
		const source = "---\non: workflow_dispatch\nplugins:\n  - example/plugin@missing\n---\nRun.\n"
		require.NoError(t, os.WriteFile(file, []byte(source), 0o644))
	}
	run := func(workers int) string {
		t.Helper()
		var results []ValidationResult
		config := CompileConfig{Workers: workers, JSONOutput: true}
		stage := compilePipelineStage{compiler: createAndConfigureCompiler(config, len(files)), config: config, stats: &CompilationStats{}, results: &results}
		require.NoError(t, stage.compile(t.Context(), files, false))
		require.Len(t, results, len(files))
		for i, result := range results {
			require.Len(t, result.Errors, 1)
			require.Contains(t, result.Errors[0].Message, filepath.Base(files[i])+":1:1:")
			require.Contains(t, result.Errors[0].Message, "plugins[0]")
			require.Contains(t, result.Errors[0].Message, "plugin ref not found")
		}
		output, err := json.Marshal(results)
		require.NoError(t, err)
		return string(output)
	}
	assert.Equal(t, run(1), run(4))
}

func TestCompilePinsThroughMaintenance(t *testing.T) {
	for _, tc := range []struct {
		name    string
		workers int
		files   []string
	}{
		{"single", 1, []string{"first"}},
		{"serial", 1, []string{"first", "second"}},
		{"parallel", 2, []string{"first", "second"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := directoryCompileFixture(t, tc.files...)
			config := CompileConfig{Workers: tc.workers, JSONOutput: true}
			var results []ValidationResult
			c := createAndConfigureCompiler(config, len(files))
			stage := compilePipelineStage{compiler: c, config: config, stats: &CompilationStats{}, results: &results}
			cache := c.GetSharedActionCache()
			old, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
			cache.Set("actions/checkout", "v900.0.0", old)
			require.NoError(t, stage.compile(t.Context(), files, false))
			defer c.FinishWorkerBatch()
			require.Equal(t, len(files), stage.successes, "%+v", results)
			cache.Set("actions/checkout", "v900.0.0", next)
			cache.Set("actions/checkout", "v901.0.0", next)
			dir := t.TempDir()
			check := func(ref string) {
				t.Helper()
				require.NoError(t, workflow.GenerateAutoUpdateWorkflow(workflow.GenerateAutoUpdateWorkflowOptions{
					WorkflowDir: dir, ActionMode: workflow.ActionModeDev, Resolver: c.GetSharedActionResolver(),
					RepoSlug: "example/repo", Version: "dev", Enabled: true,
				}))
				data, err := os.ReadFile(filepath.Join(dir, workflow.AutoUpdateWorkflowFileName))
				require.NoError(t, err)
				require.Contains(t, string(data), "actions/checkout@"+ref)
			}
			check(old + " # v900.0.0")
			c.FinishWorkerBatch()
			c.PrepareWorkerBatch()
			check(next + " # v901.0.0")
		})
	}
}

func TestCompileParallelActionCacheValidation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh is not supported on Windows")
	}
	// The floating tag has moved upstream, but this batch must use its cached SHA.
	const pinned = "1111111111111111111111111111111111111111"
	const latest = "2222222222222222222222222222222222222222"
	prependFakeGH(t, `case "$*" in
  *"/advisories"*) echo '[]' ;;
  *"/repos/example/"*"/git/ref/tags/v1"*) printf '`+latest+`\tcommit\n' ;;
  *) exit 1 ;;
esac
`)
	run := func(t *testing.T, workers int) []string {
		t.Helper()
		files := directoryCompileFixture(t, "a-update", "b-alias")
		for i, ref := range []string{"example/update@" + pinned + " # v1", "example/tool@v1"} {
			content := "---\non: workflow_dispatch\nsteps:\n  - uses: " + ref + "\n---\nRun.\n"
			require.NoError(t, os.WriteFile(files[i], []byte(content), 0o644))
		}
		const seed = `{"entries":{
  "example/tool@v1":{"repo":"example/tool","version":"v1","sha":"` + pinned + `"},
  "example/tool@v1.2.3":{"repo":"example/tool","version":"v1.2.3","sha":"` + pinned + `"}
}}`
		const path = ".github/aw/actions-lock.json"
		writePackageTestFile(t, ".", path, seed)
		config := CompileConfig{Workers: workers, Validate: true, JSONOutput: true}
		var results []ValidationResult
		stage := compilePipelineStage{compiler: createAndConfigureCompiler(config, len(files)), config: config, stats: &CompilationStats{}, results: &results}
		_, stderr := captureOutput(t, func() error { return stage.compile(t.Context(), files, false) })
		require.Equal(t, len(files), stage.successes, "%+v\n%s", results, stderr)
		require.Contains(t, stderr, "example/update@v1 has a newer SHA available")
		require.Contains(t, stderr, "To apply updated action SHAs")
		read := func(path string) string {
			t.Helper()
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			return string(data)
		}
		assert.Equal(t, seed, read(path), "per-file validation must not save the cache") //nolint:testifylint // A rewrite can change bytes without changing JSON values.
		first, second := read(stringutil.MarkdownToLockFile(files[0])), read(stringutil.MarkdownToLockFile(files[1]))
		assert.Contains(t, second, "uses: example/tool@"+pinned)
		root, err := os.Getwd()
		require.NoError(t, err)
		_, err = stage.finishDirectory(t.Context(), root, filepath.Dir(files[0]), files, nil, nil, nil)
		require.NoError(t, err)
		cache := actioncache.NewActionCache(root)
		require.NoError(t, cache.Load())
		assert.Equal(t, latest, cache.Entries["example/update@v1"].SHA)
		assert.Equal(t, pinned, cache.Entries["example/tool@v1"].SHA)
		return []string{first, second, read(path)}
	}
	var serial []string
	t.Run("serial", func(t *testing.T) { serial = run(t, 1) })
	t.Run("parallel", func(t *testing.T) { assert.Equal(t, serial, run(t, 4)) })
}

func TestCompileParallelMultiFeatureParity(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake gh is not supported on Windows")
	}
	setupGitRepo(t)
	dockerDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dockerDir, "docker"), []byte("#!/bin/sh\nexit 0\n"), 0o755))
	t.Setenv("PATH", dockerDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	prependFakeGH(t, `case "$*" in
  *"/advisories"*) echo '[]' ;;
  *) exit 1 ;;
esac
`)
	const dir = ".github/workflows"
	const cache = ".github/aw/actions-lock.json"
	const copilot = "---\non: workflow_dispatch\nengine: {id: copilot, cooldown: 0}\n"
	// The speculative dispatcher sees a push-only lock. Only replay against
	// the newly emitted target can pass dispatch validation.
	writePackageTestFile(t, dir, "a-target.lock.yml", "on: push\n")
	writePackageTestFile(t, dir, "a-target.md", copilot+`imports: [shared/common.md]
jobs:
  prepare:
    runs-on: ubuntu-latest
    steps:
      - run: echo prepare
        network: {}
---
Run.
`)
	writePackageTestFile(t, dir, "b-dispatch.md", copilot+`safe-outputs:
  dispatch-workflow:
    workflows: [a-target]
---
Dispatch the target.
`)
	writePackageTestFile(t, dir, "c-custom.md", `---
on: workflow_dispatch
imports: [shared/engine.md, shared/common.md]
---
Run with the imported engine.
`)
	writePackageTestFile(t, dir, "shared/engine.md", `---
engine:
  cooldown: 0
  runtime: {id: codex}
  provider:
    id: openai
    auth: {secret: CODEX_API_KEY}
---
`)
	writePackageTestFile(t, dir, "shared/common.md", `---
steps:
  - run: echo setup
    network: {}
tools:
  bash: false
mcp-servers:
  analyzer:
    container: ghcr.io/example/analyzer:v1
---
Shared instructions.
`)
	writePackageTestFile(t, dir, "d-expire.md", copilot+`safe-outputs:
  create-issue:
    expires: 2d
---
Create an issue.
`)
	writePackageTestFile(t, dir, "orphan.lock.yml", "on: push\n")
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	writePackageTestFile(t, dir, "aw.json", `{
  "action_pin_prefixes":{"actions/":"mirror/actions-"},
  "container_pins":{"ghcr.io/example/analyzer:v1":{"image":"mirror.example.com/analyzer:v1","digest":"`+digest+`"}}
}`)
	writePackageTestFile(t, ".", cache, `{"entries":{
  "actions/checkout@v4":{"repo":"actions/checkout","version":"v4","sha":"0123456789012345678901234567890123456789"},
  "unused/action@v1":{"repo":"unused/action","version":"v1","sha":"abcdef0123456789abcdef0123456789abcdef01"}
}}`)

	// compiled_file contains absolute paths. Restore the entire repository,
	// including its git state, at the same path for every compilation.
	repo := filepath.Join(t.TempDir(), "repo")
	reset := func(t *testing.T) {
		t.Helper()
		require.NoError(t, os.RemoveAll(repo))
		require.NoError(t, os.CopyFS(repo, os.DirFS(".")))
		t.Chdir(repo)
	}
	type snapshot struct {
		files            map[string]string
		json             string
		buffered, direct []string
		warnings         int
	}
	run := func(workers int) snapshot {
		t.Helper()
		config := CompileConfig{Workers: workers, JSONOutput: true, Purge: true, Validate: true}
		var out snapshot
		t.Run("compile", func(t *testing.T) {
			reset(t)
			var err error
			stdout, stderr := captureOutput(t, func() error {
				_, err = CompileWorkflows(t.Context(), config)
				return nil
			})
			require.NoError(t, err, "%s\n%s", stdout, stderr)
			out.json = stdout
			var results []ValidationResult
			require.NoError(t, json.Unmarshal([]byte(stdout), &results))
			require.Len(t, results, 4)
			for line := range strings.Lines(stderr) {
				// The purge notice is printed directly, unlike the worker's
				// pin mappings and multiline safe-update diagnostics.
				if strings.Contains(line, "Removed orphaned lock file:") {
					out.direct = append(out.direct, line)
				} else {
					out.buffered = append(out.buffered, line)
				}
			}
			slices.Sort(out.direct)
			require.GreaterOrEqual(t, strings.Count(stderr, "Action pin mapping applied:"), 2, stderr)
			require.Equal(t, 1, strings.Count(stderr, "Container pin mapping applied: ghcr.io/example/analyzer:v1"), stderr)
			require.Contains(t, stderr, "safe update mode detected unapproved changes")
			paths, err := filepath.Glob(filepath.Join(dir, "*.yml"))
			require.NoError(t, err)
			out.files = make(map[string]string)
			for _, path := range append(paths, cache) {
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				out.files[filepath.Base(path)] = string(data)
			}
			require.NotContains(t, out.files, "orphan.lock.yml")
			require.Contains(t, out.files["a-target.lock.yml"], "mirror/actions-checkout@")
			require.Regexp(t, `GH_AW_AWF_STEP_INDEX: ["']?000002`, out.files["a-target.lock.yml"])
			require.Contains(t, out.files["b-dispatch.lock.yml"], "a-target")
			require.Contains(t, out.files["c-custom.lock.yml"], "Install Codex CLI")
			for _, name := range []string{"a-target.lock.yml", "c-custom.lock.yml"} {
				require.Regexp(t, `GH_AW_AWF_STEP_INDEX: ["']?000001`, out.files[name])
				require.Contains(t, out.files[name], "mirror.example.com/analyzer:v1@"+digest)
			}
			require.NotEmpty(t, out.files["d-expire.lock.yml"])
			require.NotEmpty(t, out.files["agentics-maintenance.yml"])
			require.Contains(t, out.files["actions-lock.json"], "actions/checkout@v4")
			require.NotContains(t, out.files["actions-lock.json"], "unused/action")
		})
		// CompileWorkflows doesn't expose the aggregate count in JSON mode.
		t.Run("warnings", func(t *testing.T) {
			reset(t)
			var stats CompilationStats
			var results []ValidationResult
			captureOutput(t, func() error {
				_, err := compileAllFilesInDirectory(t.Context(), config, dir, &stats, &results)
				return err
			})
			require.Positive(t, stats.Warnings)
			out.warnings = stats.Warnings
		})
		return out
	}
	serial, parallel := run(1), run(4)
	assert.Equal(t, serial.json, parallel.json)
	assert.Equal(t, serial.warnings, parallel.warnings)
	assert.Equal(t, serial.buffered, parallel.buffered)
	assert.Equal(t, serial.direct, parallel.direct)
	assert.Equal(t, serial.files, parallel.files)
}

func TestCompileWatchReportsContainerMappingOncePerBatch(t *testing.T) {
	files := directoryCompileFixture(t, "a-watch", "b-watch")
	dir := filepath.Dir(files[0])
	const image = "ghcr.io/example/analyzer:v1"
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	writePackageTestFile(t, dir, "aw.json", `{"container_pins":{"`+image+`":{"image":"mirror.example.com/analyzer:v1","digest":"`+digest+`"}}}`)
	for _, file := range files {
		require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nengine: {id: copilot, cooldown: 0}\nmcp-servers:\n  analyzer:\n    container: "+image+"\n---\nRun.\n"), 0o644))
	}
	compiler := createAndConfigureCompiler(CompileConfig{Watch: true}, len(files))
	graph := NewDependencyGraph(dir)
	require.NoError(t, graph.BuildGraph(compiler))
	for _, batch := range []string{"first", "second"} {
		t.Run(batch, func(t *testing.T) {
			_, stderr := captureOutput(t, func() error {
				compileModifiedFilesWithDependencies(t.Context(), compiler, graph, files, false)
				return nil
			})
			require.Equal(t, 1, strings.Count(stderr, "Container pin mapping applied: "+image), stderr)
			for _, file := range files {
				require.FileExists(t, stringutil.MarkdownToLockFile(file))
			}
		})
	}
}

type lintDiagnosticSink struct {
	strings.Builder
	fail bool
}

func (s *lintDiagnosticSink) Write(p []byte) (int, error) {
	if s.fail && strings.Contains(string(p), "[impostor-commit]") {
		return 0, io.ErrClosedPipe
	}
	return s.Builder.Write(p)
}

func TestCompileParallelLintOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh requires a POSIX shell")
	}
	files := directoryCompileFixture(t, "a-lint", "b", "c", "d")
	t.Setenv("GH_HOST", "github.com")
	prependFakeGH(t, `case "$2" in
  /repos/octo/action/compare/*) echo diverged ;;
  https://github.com/octo/action/branch_commits/*) echo 0 ;;
  */compare/*) echo identical ;;
  *) exit 1 ;;
esac
`)
	require.NoError(t, os.WriteFile(files[0], []byte(`---
on: workflow_dispatch
engine: {id: copilot, context-window: 1000000}
strict: true
jobs:
  helper:
    runs-on: ubuntu-latest
    steps:
      - uses: octo/action@aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
      - run: npx -y cowsay hello
        env:
          TOKEN: ${{ secrets.LINT_TEST_TOKEN }}
---
Run.
`), 0o644))
	run := func(workers int, fail bool) (string, workflow.BatchReport, []ValidationIssue) {
		t.Helper()
		sink := &lintDiagnosticSink{fail: fail}
		compiler := workflow.NewFileCompiler(workflow.CompilerOptions{
			Lint: true, BatchMode: true, Quiet: true, NoEmit: true, DiagnosticSink: sink,
		})
		var results []ValidationResult
		config := CompileConfig{Workers: workers, JSONOutput: true, NoEmit: true}
		stage := compilePipelineStage{compiler: compiler, config: config, stats: &CompilationStats{}, results: &results}
		require.NoError(t, stage.compile(t.Context(), files, false))
		require.Len(t, results, len(files))
		require.Equal(t, !fail, results[0].Valid, "%+v", results[0].Errors)
		return sink.String(), compiler.BatchReport(), results[0].Errors
	}
	for _, fail := range []bool{false, true} {
		want, report, issues := run(1, fail)
		require.Contains(t, want, "does not support context-window")
		if fail {
			require.NotEmpty(t, issues)
			require.Contains(t, issues[0].Message, "write workflow lint warning")
			require.NotContains(t, want, "LINT_TEST_TOKEN")
		} else {
			require.Contains(t, want, "[impostor-commit]")
			require.Contains(t, want, "LINT_TEST_TOKEN")
		}
		require.Contains(t, want, "[unpinned-package-exec]")
		got, parallel, parallelIssues := run(4, fail)
		assert.Equal(t, want, got)
		assert.Equal(t, report, parallel)
		assert.Equal(t, issues, parallelIssues)
	}
}

func TestCompileParallelReportsInvalidSuppressionOnce(t *testing.T) {
	files := directoryCompileFixture(t, "a-target", "b-invalid")
	require.NoError(t, os.WriteFile(files[1], []byte(`---
on: workflow_dispatch
pre-steps:
  # gh-aw: ignore[typo-rule] -- Reviewed
  - run: echo ok
---
Run.
`), 0o644))
	var serial []ValidationIssue
	for _, workers := range []int{1, 2} {
		var results []ValidationResult
		config := CompileConfig{Workers: workers, JSONOutput: true}
		stage := compilePipelineStage{compiler: createAndConfigureCompiler(config, len(files)), config: config, stats: &CompilationStats{}, results: &results}
		require.NoError(t, stage.compile(t.Context(), files, false))
		require.Len(t, results, 2)
		require.False(t, results[1].Valid)
		require.Len(t, results[1].Errors, 1)
		require.Contains(t, results[1].Errors[0].Message, "must name a registered lint rule")
		if workers == 1 {
			serial = results[1].Errors
		} else {
			assert.Equal(t, serial, results[1].Errors)
		}
	}
}

func TestCompileRemoteImportCancellation(t *testing.T) {
	for _, tc := range []struct {
		name, source, endpoint string
		workers                int
		replay                 bool
	}{
		{"serial optional lookup", "---\n@include? owner/repo/shared.md@main\n", "/commits/main", 1, false},
		{"parallel download", "imports:\n  - owner/repo/shared.md@0123456789abcdef0123456789abcdef01234567\n---\nRun.\n", "/contents/shared.md", 4, false},
		{"final replay", "---\n@include first.lock.yml\n@include owner/repo/shared.md@main\n", "/commits/main", 4, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := directoryCompileFixture(t, "first", "remote")
			firstLock := stringutil.MarkdownToLockFile(files[0])
			remoteLock := stringutil.MarkdownToLockFile(files[1])
			if tc.workers == 1 {
				files = files[1:]
			}
			require.NoError(t, os.WriteFile(remoteLock, []byte("previous lock\n"), 0o644))
			require.NoError(t, os.WriteFile(files[len(files)-1], []byte("---\non: workflow_dispatch\n"+tc.source), 0o644))
			t.Setenv("GH_TOKEN", "test-token")
			t.Setenv("GH_HOST", "github.com")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			original := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = original })
			var requests atomic.Int32
			http.DefaultTransport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				requests.Add(1)
				assert.True(t, strings.HasSuffix(req.URL.Path, tc.endpoint), req.URL.Path)
				cancel()
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-time.After(2 * time.Second):
					t.Error("remote import did not observe compilation cancellation")
					return nil, errors.New("stalled request")
				}
			})
			var results []ValidationResult
			stage := compilePipelineStage{compiler: workflow.NewCompiler(), config: CompileConfig{Workers: tc.workers}, stats: &CompilationStats{}, results: &results}
			require.ErrorIs(t, stage.compile(ctx, files, false), context.Canceled)
			assert.Equal(t, int32(1), requests.Load())
			content, err := os.ReadFile(remoteLock)
			require.NoError(t, err)
			assert.Equal(t, "previous lock\n", string(content))
			if tc.replay {
				assert.FileExists(t, firstLock, "the remote lookup should only run during replay")
			} else {
				assert.NoFileExists(t, firstLock)
			}
		})
	}
}

func TestCompileParallelCancellation(t *testing.T) {
	files := directoryCompileFixture(t, "first", "second", "third", "fourth")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var calls atomic.Int32
	compiler := workflow.NewCompiler(func(options *workflow.CompilerOptions) {
		options.ConfiguredModelValidator = func(*workflow.WorkflowData) []string {
			if calls.Add(1) == 2 {
				cancel()
			}
			<-ctx.Done()
			return nil
		}
	})
	var results []ValidationResult
	stage := compilePipelineStage{compiler: compiler, config: CompileConfig{Workers: 2}, stats: &CompilationStats{}, results: &results}
	cache := compiler.GetSharedActionCache()
	cache.Set("example/action", "v1", "first")
	require.ErrorIs(t, stage.compile(ctx, files, false), context.Canceled)
	assert.Equal(t, int32(2), calls.Load())
	assert.Empty(t, results)
	cache.Set("example/action", "v2", "second")
	_, pin, ok := cache.FindNewestEntryForRepo("example/action")
	require.True(t, ok)
	assert.Equal(t, "v2", pin.Version, "cancellation must release the batch pin snapshot")
	for _, file := range files {
		assert.NoFileExists(t, stringutil.MarkdownToLockFile(file))
	}
}

func TestCompileParallelExclusions(t *testing.T) {
	files := directoryCompileFixture(t, "first", "second")
	for _, explicit := range []bool{false, true} {
		config := CompileConfig{Workers: 4}
		input := files
		if explicit {
			input = []string{files[0], files[0]}
		} else {
			config.MCPProgressFile = filepath.Join(t.TempDir(), "progress.json")
		}
		var results []ValidationResult
		var calls atomic.Int32
		compiler := workflow.NewCompiler(func(options *workflow.CompilerOptions) {
			options.ConfiguredModelValidator = func(*workflow.WorkflowData) []string {
				if calls.Add(1) == 2 {
					assert.Len(t, results, 1)
					if !explicit {
						data, err := os.ReadFile(config.MCPProgressFile)
						assert.NoError(t, err)
						var partial []ValidationResult
						assert.NoError(t, json.Unmarshal(data, &partial))
						assert.Len(t, partial, 1)
					}
				}
				return nil
			}
		})
		stage := compilePipelineStage{compiler: compiler, config: config, stats: &CompilationStats{}, results: &results}
		require.NoError(t, stage.compile(t.Context(), input, explicit))
		require.Equal(t, int32(2), calls.Load())
		require.Equal(t, 2, stage.successes)
	}
}
