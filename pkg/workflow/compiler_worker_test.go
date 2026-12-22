//go:build !integration

package workflow

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/ctxutil"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/lockmanifest"
	"github.com/stretchr/testify/require"
)

func newOwnershipTestCompiler(t *testing.T) *Compiler {
	t.Helper()
	parent := NewCompiler(WithVerbose(true), WithEngineOverride("copilot"), WithVersion("v1.2.3"), WithDefaultGHHost("ghe.example.com"))
	parent.ctx, parent.gitRoot = t.Context(), t.TempDir()
	parent.stringInput = true
	parent.quiet, parent.batchMode, parent.lint, parent.noEmit = true, true, true, true
	parent.readOnly, parent.verifyAuthorization, parent.strictMode, parent.allowActionRefs = true, true, true, true
	parent.approve, parent.forceStaged, parent.dryRun, parent.trialMode = true, true, true, true
	parent.useSamples, parent.refreshStopTime, parent.forceRefreshActionPins, parent.failFast = true, true, true, true
	parent.skipHeader, parent.noLogo, parent.inlinePrompt, parent.ghesCompatFromCLI = true, true, true, true
	parent.split, parent.splitSet = true, true
	parent.requireDocker, parent.requireSelfHosted, parent.repositorySlugLocked = true, true, true
	parent.repositorySlug, parent.trialLogicalRepoSlug = "locked/repo", "trial/repo"
	parent.actionMode, parent.actionTag, parent.actionsRepo = ActionModeScript, "v9", "example/actions"
	parent.customOutput, parent.environmentOverride = "custom.yml", "staging"
	parent.engineReleaseClient, parent.engineReleaseNow = &http.Client{}, time.Now
	parent.configuredModelValidator = func(*WorkflowData) []string { return nil }
	parent.actionAdvisories = actioncache.NewActionAdvisoryChecker(nil)
	parent.fileTracker = &SimpleMockFileTracker{}
	parent.workflowIdentifier, parent.markdownPath = "old", "old.md"
	parent.workflowReads.recordRuntimeImport("old.lock.yml")
	parent.priorManifests["old.lock.yml"] = &lockmanifest.Manifest{}
	parent.repositoryPins.actions = map[string]string{"source/action@v1": "actions/checkout@main"}
	parent.report.EngineReleaseWarnings = map[string]bool{"old": true}
	parent.getSharedImportCache()
	require.NoError(t, os.MkdirAll(filepath.Join(parent.gitRoot, filepath.Dir(RepoConfigFileName)), 0o755))
	writeWorkflowFile(t, parent.gitRoot, RepoConfigFileName, `{`)
	parent.report.Writer = io.Discard
	parent.PrepareWorkerBatch()
	t.Cleanup(parent.FinishWorkerBatch)
	require.Error(t, parent.repoConfigErr)
	return parent
}

func compilerFields(t *testing.T) []reflect.StructField {
	t.Helper()
	host := reflect.TypeFor[Compiler]()
	var fields []reflect.StructField
	for _, field := range reflect.VisibleFields(host) {
		switch field.Name {
		case "compilerInputs", "resolver", "compilerServices", "buildSettings", "fixedOptions", "bound", "workflowStrictMode":
			continue
		}
		if len(field.Index) > 1 {
			switch host.FieldByIndex(field.Index[:len(field.Index)-1]).Name {
			case "engineBinding", "compilerBuild":
				continue
			}
		}
		fields = append(fields, field)
	}
	return fields
}

func TestWorkerBuildSettingsSnapshot(t *testing.T) {
	const source = "---\non: workflow_dispatch\nengine: copilot\n---\nSay hello.\n"
	for _, tc := range []struct {
		env     string
		flag    bool
		wantErr string
	}{
		{"", false, ""},
		{"", true, "self-hosted runner"},
		{"true", false, "self-hosted runner"},
		{"invalid", true, compilerenv.RequireSelfHostedRunners},
	} {
		t.Setenv(compilerenv.RequireSelfHostedRunners, tc.env)
		parent := NewFileCompiler(CompilerOptions{ActionMode: ActionModeDev, NoEmit: true, RequireSelfHostedRunners: tc.flag})
		t.Setenv(compilerenv.RequireSelfHostedRunners, "")
		compile := func(c *Compiler) string {
			data, err := c.ParseWorkflowString(source, "worker.md")
			require.NoError(t, err)
			got, err := c.CompileToYAML(data, "worker.md")
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return err.Error()
			}
			require.NoError(t, err)
			require.Contains(t, got, "./actions/setup")
			return got
		}
		serial := compile(parent)
		parent.PrepareWorkerBatch()
		got := compile(parent.CloneForWorker())
		parent.FinishWorkerBatch()
		require.Equal(t, serial, got)
	}
}

func TestCompilerResolverFieldOwnership(t *testing.T) {
	host := newOwnershipTestCompiler(t)
	host.worker = &deferredWorkflowOutput{}
	host.pinWarning = host.worker.emitPinWarning
	host.report.Writer = host.worker
	host.report.Defer = host.worker.deferReport
	host.federatedMintPin = "old"
	host.report.WarningCount = 3
	host.report.FeatureUsage["old"] = 2
	host.report.TipsShown["old"] = true
	host.report.Diagnostics = []CompilerDiagnostic{{Path: "old.md"}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	file := fileInputs{path: "new.md", identifier: "new", repositorySlug: "new/repo", ctx: ctx}
	parse := host.workflowResolver(file)
	require.Same(t, ctx, parse.importCache.Context())
	require.Same(t, host.ctx, host.importCache.Context())
	target := host.inspectionResolver("target.md", parse.importCache)
	src := reflect.ValueOf(host).Elem()
	for _, field := range compilerFields(t) {
		name := field.Name
		a := src.FieldByIndex(field.Index)
		for _, r := range []*resolver{parse, target} {
			b := reflect.ValueOf(r).Elem().FieldByName(name)
			switch name {
			case "stringInput", "verbose", "quiet", "batchMode", "engineOverride", "customOutput", "compilerBuild", "defaultGHHost",
				"skipValidation", "lint", "noEmit", "readOnly", "verifyAuthorization", "strictMode", "allowActionRefs",
				"approve", "dryRun", "environmentOverride", "trialMode", "trialLogicalRepoSlug", "useSamples", "refreshStopTime",
				"forceRefreshActionPins", "failFast", "actionCacheCleared", "actionMode", "actionTag", "actionsRepo",
				"repositorySlugLocked", "gitRoot", "repoConfigLoaded", "skipHeader", "noLogo", "split", "splitSet", "inlinePrompt",
				"requireDocker", "requireSelfHosted", "ghesCompatFromCLI", "ghesArtifactCompat", "ghesCompatConfigured",
				"engineBinding", "actionAdvisories", "actionCache", "actionResolver", "ownerTypeCache", "engineReleaseCache",
				"engineReleaseClient", "repoConfig", "repoConfigErr", "runnerPolicyErr":
				require.True(t, a.Equal(b), "%s lost %s", r.markdownPath, name)
			case "importCache":
				require.NotSame(t, host.importCache, r.importCache)
				require.Equal(t, host.importCache.GetCacheDir(), r.importCache.GetCacheDir())
			case "repositoryPins":
				require.Equal(t, host.repositoryPins, r.repositoryPins)
			case "engineReleaseNow":
				require.Equal(t, a.Pointer(), b.Pointer())
			case "report":
				require.Same(t, host.worker, r.report.Destination())
				require.Nil(t, r.report.PermissionWarningShown)
				if r == parse {
					require.NotNil(t, r.report.Defer)
					require.Equal(t, reflect.ValueOf(host.report.ActionPinWarnings).Pointer(), reflect.ValueOf(r.report.ActionPinWarnings).Pointer())
				} else {
					require.Nil(t, r.report.Defer)
					require.Nil(t, r.report.ActionPinWarnings)
				}
			case "forceStaged":
				require.Equal(t, r == parse, r.forceStaged)
			case "pinWarning", "configuredModelValidator":
				if r == parse {
					require.Equal(t, a.Pointer(), b.Pointer(), name)
				} else {
					require.True(t, b.IsZero(), "inspection inherited %s", name)
				}
			case "fileTracker", "activeImports", "worker", "federatedMintPin", "priorManifests", "allowedDomainsCache":
				require.False(t, b.IsValid(), "inherited host state %s", name)
			case "ctx", "markdownPath", "workflowIdentifier", "repositorySlug", "workflowReads":
				// Check these together for each caller below.
			default:
				t.Errorf("classify Compiler.%s for parsing and inspection", name)
			}
		}
	}
	require.Equal(t, file, parse.currentInputs())
	require.Equal(t, fileInputs{path: "target.md", ctx: ctx}, target.currentInputs())
	require.Equal(t, workflowReadRecorder{paths: map[string]struct{}{file.path: {}}}, parse.workflowReads)
	require.Zero(t, target.workflowReads)
	require.Zero(t, parse.report.WarningCount)
	require.Empty(t, parse.report.Diagnostics)
	require.Empty(t, parse.report.FeatureUsage)
	require.True(t, parse.report.TipsShown["old"])
	target.report.IncrementWarningCount()
	require.Empty(t, target.report.Diagnostics)
	require.Empty(t, target.report.TipsShown)
	cancel()
	require.ErrorIs(t, target.importCache.Context().Err(), context.Canceled)
	require.NoError(t, host.importCache.Context().Err())
	parse.report.WarningCount++
	parse.report.Diagnostics = append(parse.report.Diagnostics, CompilerDiagnostic{Path: file.path})
	parse.report.FeatureUsage["old"]++
	parse.report.TipsShown["new"] = true
	require.Equal(t, 3, host.report.WarningCount)
	require.Equal(t, 2, host.report.FeatureUsage["old"])
	require.True(t, host.report.TipsShown["new"])
	host.acceptResolution(parse)
	require.Equal(t, 4, host.report.WarningCount)
	require.Equal(t, 3, host.report.FeatureUsage["old"])
	require.Equal(t, []CompilerDiagnostic{{Path: "old.md"}, {Path: file.path}}, host.report.Diagnostics)
	require.Same(t, host.ctx, host.importCache.Context())
}

func TestCompilerWorkerFieldOwnership(t *testing.T) {
	parent := newOwnershipTestCompiler(t)
	parent.federatedMintPin = "old"
	worker := parent.CloneForWorker()
	src, dst := reflect.ValueOf(parent).Elem(), reflect.ValueOf(worker).Elem()
	for _, field := range compilerFields(t) {
		name := field.Name
		a, b := src.FieldByIndex(field.Index), dst.FieldByIndex(field.Index)
		switch name {
		case "report":
			require.Same(t, worker.worker, worker.report.Destination())
			require.NotNil(t, worker.report.Defer)
			require.Equal(t, diagnostics.NewBatch(), worker.report.Batch)
			require.NotEqual(t, reflect.ValueOf(parent.report.FeatureUsage).Pointer(), reflect.ValueOf(worker.report.FeatureUsage).Pointer())
			require.NotNil(t, worker.report.ActionPinWarnings)
			require.NotNil(t, worker.report.PermissionWarningShown)
			require.NotEqual(t, reflect.ValueOf(parent.report.ActionPinWarnings).Pointer(), reflect.ValueOf(worker.report.ActionPinWarnings).Pointer())
			require.NotEqual(t, reflect.ValueOf(parent.report.PermissionWarningShown).Pointer(), reflect.ValueOf(worker.report.PermissionWarningShown).Pointer())
		case "ctx":
			require.Equal(t, parent.ctx.Done(), worker.ctx.Done())
			resolver := parent.GetSharedActionResolver()
			resolver.MarkCacheKeyForContext(parent.ctx, "example/parent@v1")
			resolver.MarkCacheKeyForContext(worker.ctx, "example/worker@v1")
			require.Contains(t, resolver.GetUsedCacheKeys(), "example/parent@v1")
			require.NotContains(t, resolver.GetUsedCacheKeys(), "example/worker@v1")
		case "stringInput", "verbose", "quiet", "batchMode", "engineOverride", "customOutput", "compilerBuild", "defaultGHHost",
			"skipValidation", "lint", "noEmit", "readOnly", "verifyAuthorization", "strictMode",
			"allowActionRefs", "approve", "forceStaged", "dryRun", "environmentOverride", "trialMode",
			"trialLogicalRepoSlug", "useSamples", "refreshStopTime", "forceRefreshActionPins", "failFast",
			"actionCacheCleared", "actionMode", "actionTag", "actionsRepo", "repositorySlug",
			"repositorySlugLocked", "gitRoot", "repoConfigLoaded", "skipHeader", "noLogo", "split", "splitSet", "inlinePrompt",
			"requireDocker", "requireSelfHosted", "ghesCompatFromCLI", "ghesArtifactCompat", "ghesCompatConfigured":
			require.False(t, a.IsZero(), "exercise non-default option %s", name)
			require.True(t, a.Equal(b), "lost option %s", name)
		case "repoConfig", "repoConfigErr", "runnerPolicyErr":
			require.True(t, a.Equal(b), "lost repository snapshot %s", name)
		case "configuredModelValidator", "engineReleaseNow":
			require.Equal(t, a.Pointer(), b.Pointer(), "lost callback %s", name)
		case "actionAdvisories", "actionCache", "actionResolver", "ownerTypeCache", "engineReleaseCache", "engineReleaseClient":
			require.False(t, a.IsNil(), "unprepared service %s", name)
			require.True(t, a.Equal(b), "not sharing synchronized service %s", name)
		case "engineBinding":
			require.NotSame(t, parent.engineCatalog, worker.engineCatalog)
			require.NotSame(t, parent.engineRegistry, worker.engineRegistry)
		case "importCache", "priorManifests", "allowedDomainsCache", "worker":
			require.False(t, b.IsNil(), "missing private state %s", name)
			require.NotEqual(t, a.Pointer(), b.Pointer(), "shared mutable state %s", name)
		case "repositoryPins":
			require.Equal(t, parent.repositoryPins, worker.repositoryPins)

		case "pinWarning":
			require.NotNil(t, worker.pinWarning)
		case "markdownPath", "fileTracker", "activeImports", "workflowIdentifier", "workflowReads", "federatedMintPin":
			require.True(t, b.IsZero(), "inherited scratch %s", name)
		default:
			t.Errorf("classify Compiler.%s as copied, synchronized or isolated", name)
		}
	}
	require.Same(t, parent.priorManifests["old.lock.yml"], worker.priorManifests["old.lock.yml"])
	require.Equal(t, parent.importCache.GetCacheDir(), worker.importCache.GetCacheDir())
	require.Same(t, parent.ctx, parent.importCache.Context())
	require.Same(t, worker.ctx, worker.importCache.Context())
	next, cancel := context.WithCancel(t.Context())
	defer cancel()
	worker.SetContext(next)
	require.Equal(t, next.Done(), worker.importCache.Context().Done())
	require.Same(t, parent.ctx, parent.importCache.Context())
	_, err := worker.importCache.Set("owner", "repo", "shared.md", "sha", []byte("data"))
	require.ErrorContains(t, err, "read-only import cache")
}

func TestCompilerRemoteImportCancellation(t *testing.T) {
	c := NewCompiler()
	c.gitRoot = t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	c.SetContext(ctx)
	cancel()
	const spec = "owner/repo/shared.md@main"
	err := scanImportedMarkdownFiles(c.sink(), []string{spec}, c.gitRoot, c.getSharedImportCache())
	require.ErrorIs(t, err, context.Canceled)

	source := filepath.Join(c.gitRoot, "remote.md")
	require.NoError(t, os.WriteFile(source, []byte("---\non: workflow_dispatch\nimports:\n  - "+spec+"\n---\nRun.\n"), 0o644))
	_, err = c.ParseWorkflowFile(source)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, c.CompileWorkflow(source), context.Canceled)
	require.NoFileExists(t, stringutil.MarkdownToLockFile(source))
}

func TestCompilerWorkerBatchSnapshot(t *testing.T) {
	c := NewCompiler()
	c.gitRoot = t.TempDir()
	c.SetRepositorySlug("detected/repo")
	require.NoError(t, os.MkdirAll(filepath.Join(c.gitRoot, filepath.Dir(RepoConfigFileName)), 0o755))
	writeWorkflowFile(t, c.gitRoot, RepoConfigFileName, `{"ghes":true}`)
	cache := c.GetSharedActionCache()
	cache.Set("example/action", "v1", "first")
	c.PrepareWorkerBatch()
	cache.Set("example/action", "v2", "second")
	writeWorkflowFile(t, c.gitRoot, RepoConfigFileName, `{}`)
	w := c.CloneForWorker()
	require.Equal(t, "detected/repo", w.GetRepositorySlug())
	w.SetRepositorySlugIfUnlocked("other/repo")
	require.Equal(t, "other/repo", w.GetRepositorySlug())
	require.Equal(t, "detected/repo", c.GetRepositorySlug())
	require.True(t, w.ghesArtifactCompat)
	require.True(t, w.repoConfig.GHES)
	_, pin, ok := w.GetSharedActionCache().FindNewestEntryForRepo("example/action")
	require.True(t, ok)
	require.Equal(t, "v1", pin.Version)
	c.FinishWorkerBatch() // No outcomes accepted.
	_, pin, ok = cache.FindNewestEntryForRepo("example/action")
	require.True(t, ok)
	require.Equal(t, "v2", pin.Version)
}

func TestCompilerWorkerOrderedMerge(t *testing.T) {
	paths := []string{"a.md", "b.md", "discard.md", "discard2.md"}
	setup := func(options ...CompilerOption) *Compiler {
		t.Chdir(t.TempDir())
		for _, path := range paths {
			key := strings.ToUpper(strings.TrimSuffix(path, ".md")) + "_TOKEN"
			writeWorkflowFile(t, ".", path, `---
on: workflow_dispatch
engine:
  id: copilot
  context-window: 1000000
strict: true
redirect: owner/repo/workflows/new-location.md@main
tools:
  lsp:
    languages: [typescript]
    agent: true
sandbox:
  agent:
    config:
      filesystem:
        allow-write: ["/tmp/gh-aw/agent"]
jobs:
  helper:
    runs-on: ubuntu-latest
    steps:
      - name: Check configuration
        env:
          TOKEN: ${{ secrets.`+key+` }}
        run: echo "ok"
---
Save the report to /tmp/report.txt.
`)
		}
		c := newHostContractCompiler(t, "file", paths[0], options...)
		c.SetRepositorySlug("")
		c.batchMode = true
		return c
	}
	compile := func(c *Compiler, path string) error {
		c.SetWorkflowIdentifier(path)
		c.recordLowSeverityWarning(path, "before")
		c.warnEngineReleaseCooldown(engineReleaseTarget{id: "test", version: "1.0", endpoint: "example"}, path, errors.New("offline"))
		c.recordLowSeverityWarning(path, "after")
		c.emitTipOnce(path, "shared tip")
		c.addScheduleWarning(path)
		c.report.FeatureUsage["example"]++
		c.IncrementExperimentalWarningCount()
		data := &WorkflowData{}
		pins := c.pinServices()
		pins.prefixes = map[string]string{"example/": "mirror/"}
		warnIfOutdatedActionVersionWithPins("example/action", "v1", "v2", data, pins)
		actionpins.ApplyResolvedActionPinPrefix("example/action", "example/action@sha", pins.pinContext(data))
		return c.CompileWorkflow(path)
	}
	serial := setup()
	want := testutil.CaptureStderr(t, func() {
		for _, path := range paths[:2] {
			require.NoError(t, compile(serial, path))
		}
	})
	wantFiles := hostContractTree(t)
	var captured strings.Builder
	parent := setup(WithDiagnosticSink(&captured))
	parent.PrepareWorkerBatch()
	pinWarnings := parent.GetSharedActionPinWarnings()
	outcomes := make([]WorkerOutcome, len(paths))
	before := testutil.CaptureStderr(t, func() {
		var wg sync.WaitGroup
		for i, path := range paths {
			wg.Go(func() {
				w := parent.CloneForWorker()
				if err := compile(w, path); err != nil {
					t.Errorf("compiling %s: %v", path, err)
				}
				w.markdownPath = "later.md"
				outcomes[i] = w.WorkerOutcome()
			})
		}
		wg.Wait()
	})
	require.Empty(t, before)
	require.Empty(t, captured.String())
	require.Empty(t, pinWarnings)
	require.Zero(t, parent.BatchReport().WarningCount)
	for _, path := range paths {
		require.NoFileExists(t, stringutil.MarkdownToLockFile(path))
	}
	stderr := testutil.CaptureStderr(t, func() {
		for i, path := range paths[:2] {
			require.Equal(t, wantFiles[stringutil.MarkdownToLockFile(path)], outcomes[i].output.yaml)
			changed, err := parent.MergeBatchState(outcomes[i])
			require.NoError(t, err)
			require.True(t, changed)
		}
	})
	require.Equal(t, wantFiles, hostContractTree(t))
	require.Empty(t, stderr)
	got := captured.String()
	require.Equal(t, want, got)
	require.Equal(t, 2, strings.Count(got, "does not support context-window"))
	require.Equal(t, 2, strings.Count(got, "'tools.lsp.agent: true' is deprecated"))
	require.Equal(t, 2, strings.Count(got, "sandbox.agent.config.filesystem.allow-write is ignored"))
	require.Equal(t, 2, strings.Count(got, "workflow redirect configured"))
	require.Equal(t, 2, strings.Count(got, "Prompt references /tmp/ directly"))
	require.NotContains(t, got, "discard")
	for _, once := range []string{"shared tip", "is outdated", "Action pin mapping applied", "Could not validate engine.cooldown"} {
		require.Equal(t, 1, strings.Count(got, once), once)
	}
	require.True(t, pinWarnings["prefix:example/action"])
	require.True(t, pinWarnings["outdated:example/action@v1"])
	require.Len(t, parent.BatchReport().SafeUpdateWarnings, 2)
	require.Contains(t, parent.BatchReport().SafeUpdateWarnings[0], "A_TOKEN")
	require.Contains(t, parent.BatchReport().SafeUpdateWarnings[1], "B_TOKEN")
	require.Equal(t, serial.BatchReport(), parent.BatchReport())
	require.Equal(t, 1, parent.BatchReport().EngineReleaseMetadataWarnings)
	parent.FinishWorkerBatch()
	require.NotContains(t, parent.priorManifests, "discard.lock.yml")
	captured.Reset()
	require.Empty(t, testutil.CaptureStderr(t, func() {
		require.NoError(t, parent.CompileWorkflow("b.md"))
	}))
	require.Contains(t, captured.String(), "B_TOKEN", "a generated lock must not become the trusted baseline")
}

func TestCompilerWorkerPostLintReport(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWorkflowFile(t, ".", "implicit.md", "---\non: workflow_dispatch\nengine: copilot\n---\nRun.\n")
	writeWorkflowFile(t, ".", "explicit.md", "---\non: workflow_dispatch\nengine: copilot\nmodel: auto\n---\nRun.\n")
	for _, tc := range []struct {
		name         string
		quiet, batch bool
	}{
		{name: "single"},
		{name: "quiet", quiet: true},
		{name: "batch", quiet: true, batch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want, got strings.Builder
			serial := newHostContractCompiler(t, "no-emit", "implicit.md", WithDiagnosticSink(&want))
			parent := newHostContractCompiler(t, "no-emit", "implicit.md", WithDiagnosticSink(&got))
			serial.quiet, parent.quiet = tc.quiet, tc.quiet
			serial.batchMode, parent.batchMode = tc.batch, tc.batch
			parent.PrepareWorkerBatch()
			defer parent.FinishWorkerBatch()

			var pending []WorkerOutcome
			for _, path := range []string{"implicit.md", "explicit.md"} {
				require.NoError(t, serial.CompileWorkflow(path))
				worker := parent.CloneForWorker()
				data, err := worker.ParseWorkflowFile(path)
				require.NoError(t, err)
				require.NoError(t, worker.CompileWorkflowData(data, path))
				pending = append(pending, worker.WorkerOutcome())

				// The caller can reuse the nested settings before either file is accepted.
				data.Engine.ID = "changed"
				if path == "implicit.md" {
					require.True(t, isModelRoutingImplicit(data))
					data.Engine.ModelRouting.Implicit = false
				} else {
					require.NotNil(t, data.ModelPolicy.AutoRouting)
					data.ModelPolicy.AutoRouting.AuthoredModel = "changed"
				}
			}
			require.Empty(t, got.String())
			for _, outcome := range pending {
				_, err := parent.MergeBatchState(outcome)
				require.NoError(t, err)
			}
			require.Equal(t, want.String(), got.String())
			require.Equal(t, serial.BatchReport(), parent.BatchReport())
			require.Equal(t, 1, strings.Count(got.String(), "model: auto is deprecated"))
			if tc.batch {
				require.Equal(t, 1, parent.BatchReport().DefaultRoutingCount)
			} else if tc.quiet {
				require.NotContains(t, got.String(), defaultRoutingNoticeMarker)
			} else {
				require.Contains(t, got.String(), "implicit.md: no model or routing configuration")
			}
		})
	}
}

func TestCompilerWorkerLintFailureSkipsPostLintReport(t *testing.T) {
	t.Chdir(t.TempDir())
	writeWorkflowFile(t, ".", "lint.md", `---
on: workflow_dispatch
strict: true
jobs:
  helper:
    runs-on: ubuntu-latest
    steps:
      - run: npx -y cowsay hello
        env:
          TOKEN: ${{ secrets.LINT_TEST_TOKEN }}
---
Run.
`)
	reader, writer := io.Pipe()
	require.NoError(t, reader.Close())
	defer writer.Close()
	parent := newHostContractCompiler(t, "file", "lint.md", WithDiagnosticSink(writer), WithLint(true))
	parent.batchMode = true
	const action = "docker/setup-buildx-action"
	require.True(t, parent.GetSharedActionCache().Set(action, "v1", strings.Repeat("a", 40)))
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	worker := parent.CloneForWorker()
	require.NoError(t, worker.CompileWorkflow("lint.md"))
	resolver := parent.GetSharedActionResolver()
	key := formatActionCacheKey(action, "v1")
	require.NotContains(t, resolver.GetUsedCacheKeys(), key)
	changed, err := parent.MergeBatchState(worker.WorkerOutcome())
	require.ErrorContains(t, err, "write workflow lint warning")
	require.False(t, changed)
	require.Empty(t, parent.BatchReport().SafeUpdateWarnings)
	require.Zero(t, parent.BatchReport().DefaultRoutingCount)
	require.NotContains(t, resolver.GetUsedCacheKeys(), key)
	require.NoFileExists(t, "lint.lock.yml")
}

func TestCompilerWorkerCheckedDiagnosticFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	reader, writer := io.Pipe()
	require.NoError(t, reader.Close())
	defer writer.Close()
	parent := newHostContractCompiler(t, "file", "test.md", WithDiagnosticSink(writer), WithLint(true))
	writeWorkflowFile(t, ".", "test.md", "---\non: pull_request_target\nstrict: true\ncheckout: false\n---\nReview.\n")
	// Direct validation stops before counting the checked warning.
	require.ErrorContains(t, parent.CompileWorkflow("test.md"), "write pull_request_target warning")
	require.Zero(t, parent.BatchReport().WarningCount)
	require.NoFileExists(t, "test.lock.yml")

	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	worker := parent.CloneForWorker()
	require.NoError(t, worker.CompileWorkflow("test.md"))
	changed, err := parent.MergeBatchState(worker.WorkerOutcome())
	require.ErrorIs(t, err, io.ErrClosedPipe)
	require.ErrorContains(t, err, "write pull_request_target warning")
	require.Zero(t, parent.BatchReport().WarningCount)
	require.False(t, changed)
	require.NoFileExists(t, "test.lock.yml")
}

func TestCompilerWorkerPermissionWarningReplay(t *testing.T) {
	t.Chdir(t.TempDir())
	var output strings.Builder
	parent := newHostContractCompiler(t, "file", "test.md", WithDiagnosticSink(&output))
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	writeWorkflowFile(t, ".", "test.md", "---\non: push\npermissions:\n  contents: read\ntools:\n  github:\n    toolsets: [issues]\n---\nReview.\n")
	for range 2 {
		worker := parent.CloneForWorker()
		require.NoError(t, worker.CompileWorkflow("test.md"))
		before := parent.BatchReport().WarningCount
		_, err := parent.MergeBatchState(worker.WorkerOutcome())
		require.NoError(t, err)
		require.Positive(t, worker.BatchReport().WarningCount)
		require.Equal(t, before+worker.BatchReport().WarningCount, parent.BatchReport().WarningCount)
	}
	parent.ResetWarningCount()
	require.Zero(t, parent.BatchReport().WarningCount)
	require.NoError(t, parent.CompileWorkflow("test.md"))
	require.Positive(t, parent.BatchReport().WarningCount)
	require.Equal(t, 1, strings.Count(output.String(), "Reduce the required toolsets"), output.String())
}

func TestCompilerWorkerCancelsFinalPinMapping(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	parent := NewCompiler()
	parent.gitRoot = t.TempDir()
	parent.SetContext(ctx)
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	parent.repositoryPins.actions = map[string]string{"source/action@v1": "actions/checkout@main"}
	var lookupErr error
	resolver := parent.GetSharedActionResolver()
	resolver.SetLookupForTesting(func(ctx context.Context, _, _ string) (string, error) {
		cancel()
		lookupErr = ctx.Err()
		return "", errors.New("signal: killed")
	})
	const input = "        uses: source/action@0123456789012345678901234567890123456789 # v1\n"
	doc := yamlFinalization{
		pins:    parent.CloneForWorker().standaloneSteps().finalPinContext(),
		content: input,
	}
	err := doc.mapPinsAndCollectActions()
	require.ErrorIs(t, lookupErr, context.Canceled)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, input, doc.content, "must not accept a bundled checkout pin after cancellation")

	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	resolver.SetLookupForTesting(func(context.Context, string, string) (string, error) { return sha, nil })
	parent.SetContext(t.Context())
	retry := yamlFinalization{pins: parent.standaloneSteps().finalPinContext(), content: input}
	require.NoError(t, retry.mapPinsAndCollectActions())
	require.Contains(t, retry.content, "actions/checkout@"+sha)
}

func TestCompilerWorkerPrunesActionUsedOnlyByDiscardedAttempt(t *testing.T) {
	parent := NewCompiler()
	parent.gitRoot = t.TempDir()
	cache := parent.GetSharedActionCache()
	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	require.True(t, cache.Set("example/discarded", "v1", sha))
	require.True(t, cache.Set("example/accepted", "v1", sha))
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	parent.repositoryPins.actions = map[string]string{
		"source/discarded@v1": "example/discarded@v1",
		"source/accepted@v1":  "example/accepted@v1",
	}
	resolver := parent.GetSharedActionResolver()
	discarded, accepted := parent.CloneForWorker(), parent.CloneForWorker()
	for _, entry := range []struct {
		worker *Compiler
		name   string
	}{{discarded, "discarded"}, {discarded, "accepted"}, {accepted, "accepted"}} {
		doc := yamlFinalization{
			pins:    entry.worker.standaloneSteps().finalPinContext(),
			content: "        uses: source/" + entry.name + "@" + sha + " # v1\n",
		}
		require.NoError(t, doc.mapPinsAndCollectActions())
		require.Contains(t, doc.content, "example/"+entry.name+"@"+sha)
	}
	_, err := parent.MergeBatchState(accepted.WorkerOutcome())
	require.NoError(t, err)
	PruneOrphanedEntries(cache, resolver.GetUsedCacheKeys())
	_, found := cache.Get("example/discarded", "v1")
	require.False(t, found)
	_, found = cache.Get("example/accepted", "v1")
	require.True(t, found)
}

func TestCompilerWorkerAdvisoryFailure(t *testing.T) {
	parent := NewCompiler()
	calls := 0
	parent.actionAdvisories = actioncache.NewActionAdvisoryChecker(func(context.Context, string) ([]actioncache.GitHubActionAdvisory, error) {
		calls++
		return nil, errors.New("offline")
	})
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	first, second := parent.CloneForWorker(), parent.CloneForWorker()
	before := testutil.CaptureStderr(t, func() {
		parent.CloneForWorker().actionAdvisoryIndex("steps:\n  - uses: example/discarded@v1.0.0\n")
		second.actionAdvisoryIndex("steps:\n  - uses: example/second@v1.0.0\n")
		first.actionAdvisoryIndex("steps:\n  - uses: example/first@v1.0.0\n")
	})
	require.Empty(t, before)
	got := testutil.CaptureStderr(t, func() {
		for _, w := range []*Compiler{first, second} {
			_, err := parent.MergeBatchState(w.WorkerOutcome())
			require.NoError(t, err)
		}
	})
	require.Equal(t, 1, calls)
	require.Equal(t, 1, strings.Count(got, "Skipped GitHub Security Advisory checks"))
	require.Contains(t, got, "example/first: offline")
	require.NotContains(t, got, "example/discarded")
}

func TestCompilerWorkerSnapshotDependencies(t *testing.T) {
	root := t.TempDir()
	parent := NewAuthorizationVerificationCompiler(root)
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	writeSource := func(name, imported string) {
		writeWorkflowFile(t, root, imported, "Shared instructions.\n")
		writeWorkflowFile(t, root, name+".md", "---\non: workflow_dispatch\nengine: copilot\nimports: ["+imported+"]\npermissions:\n  contents: read\n---\nDo the task.\n")
	}
	writeSource("first", "discarded.md")
	writeSource("second", "second-shared.md")
	type attempt struct {
		dependencies []string
		outcome      WorkerOutcome
		err          error
	}
	compile := func(name string) attempt {
		w := parent.CloneForWorker()
		_, _, dependencies, err := w.CompileAuthorizationSnapshot(filepath.Join(root, name+".md"))
		return attempt{dependencies, w.WorkerOutcome(), err}
	}
	var first, second attempt
	var wg sync.WaitGroup
	wg.Go(func() { first = compile("first") })
	wg.Go(func() { second = compile("second") })
	wg.Wait()
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, []string{filepath.Join(root, "discarded.md")}, first.dependencies)
	require.Equal(t, []string{filepath.Join(root, "second-shared.md")}, second.dependencies)

	writeSource("first", "retry.md")
	retry := compile("first")
	require.NoError(t, retry.err)
	require.Equal(t, []string{filepath.Join(root, "retry.md")}, retry.dependencies)
	for _, result := range []attempt{retry, second} {
		_, err := parent.MergeBatchState(result.outcome)
		require.NoError(t, err)
	}
	require.Empty(t, parent.importCache.ResolvedLocalFiles())
}

func TestCompilerWorkerLockAliases(t *testing.T) {
	dir := makeTestWorkflowsDir(t)
	parent := NewCompiler()
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	lock := filepath.Join(dir, "a.lock.yml")
	writeWorkflowFile(t, dir, "a.lock.yml", "on: push\n")
	require.NoError(t, os.Link(lock, filepath.Join(dir, "b.lock.yml")))
	require.NoError(t, os.Link(lock, filepath.Join(dir, "alias.md")))
	writeWorkflowFile(t, dir, "b.md", "---\non: workflow_dispatch\nstrict: true\n---\nRun.\n")
	baseline := parent.CloneForWorker()
	require.NoError(t, baseline.CompileWorkflow(filepath.Join(dir, "b.md")))
	dispatch := parent.CloneForWorker()
	_, err := findWorkflowFile(&dispatch.workflowReads, "alias", filepath.Join(dir, "caller.md"))
	require.NoError(t, err)

	// The path cleans to a.lock.yml, but the filesystem resolves it under other.
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "other", "sub"), 0o755))
	require.NoError(t, os.Symlink("other/sub", filepath.Join(dir, "bridge")))
	require.NoError(t, os.Symlink("bridge/../a.lock.yml", filepath.Join(dir, "ref.txt")))
	unrelated := parent.CloneForWorker()
	unrelated.workflowReads.recordRuntimeImport(filepath.Join(dir, "ref.txt"))

	writeWorkflowFile(t, dir, "a.lock.yml", "on: workflow_dispatch\n")
	var changed LockChanges
	changed.Record(lock)
	require.True(t, changed.RequiresReplay(baseline.WorkerOutcome()), "safe-update read the aliased filesystem baseline")
	require.True(t, changed.RequiresReplay(dispatch.WorkerOutcome()), "dispatch inspected an aliased Markdown target")
	require.False(t, changed.RequiresReplay(unrelated.WorkerOutcome()), "cleaning a symlink hop must not invent an alias")
}

func TestCompilerWorkerAliasedLocalInputs(t *testing.T) {
	parent := NewFileCompiler(CompilerOptions{Approve: true}) // No filesystem safe-update baseline.
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	for _, tc := range []struct {
		name, input, content, source string
	}{
		{"stop time", "reader.lock.yml", "GH_AW_STOP_TIME: 2030-12-31 23:59:59\n", "on:\n  workflow_dispatch:\n  stop-after: +48h"},
		{"ledger schema", "schema.json", `{"type":"object"}`, "on: workflow_dispatch\ntools:\n  ledger:\n    items:\n      schema: schema.json"},
		{"agent metadata", "../agents/reviewer.md", "---\nmodel: small\n---\nReview.", "on: workflow_dispatch"},
		{"local action", "local/action.yaml", "name: local\ninputs:\n  item:\n    description: Item\n", "on: workflow_dispatch\nsafe-outputs:\n  actions:\n    local:\n      uses: ./local"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := makeTestWorkflowsDir(t)
			lock := filepath.Join(dir, "earlier.lock.yml")
			input := filepath.Join(dir, tc.input)
			require.NoError(t, os.MkdirAll(filepath.Dir(input), 0o755))
			writeWorkflowFile(t, dir, "earlier.lock.yml", tc.content)
			require.NoError(t, os.Link(lock, input))
			writeWorkflowFile(t, dir, "reader.md", "---\n"+tc.source+"\n---\nRun.\n")
			worker := parent.CloneForWorker()
			require.NoError(t, worker.CompileWorkflow(filepath.Join(dir, "reader.md")))
			writeWorkflowFile(t, dir, "earlier.lock.yml", "on: push\n")
			var changed LockChanges
			changed.Record(lock)
			require.True(t, changed.RequiresReplay(worker.WorkerOutcome()))
		})
	}
}

func TestCompilerWorkerInspectionReadsDuringParse(t *testing.T) {
	dir := makeTestWorkflowsDir(t)
	path := filepath.Join(dir, "reader.md")
	writeWorkflowFile(t, dir, "reader.md", "---\non: workflow_dispatch\n---\nRun.\n")
	parent := NewCompiler()
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	worker := parent.CloneForWorker()
	worker.configuredModelValidator = func(*WorkflowData) []string {
		_, err := worker.ResolveEffectiveEngineID("---\nengine: copilot\n---\n@include earlier.lock.yml\n", path)
		require.ErrorContains(t, err, "earlier.lock.yml")
		return nil
	}
	_, err := worker.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.True(t, worker.ReadOtherWorkflow())
	outcome := worker.WorkerOutcome()
	writeWorkflowFile(t, dir, "earlier.lock.yml", "Instructions.\n")
	var changed LockChanges
	changed.Record(filepath.Join(dir, "earlier.lock.yml"))
	require.True(t, changed.RequiresReplay(outcome))
}

func TestCompilerWorkerCompletedReads(t *testing.T) {
	dir := makeTestWorkflowsDir(t)
	parent := NewCompiler(WithNoEmit(true))
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	path := filepath.Join(dir, "reader.md")
	writeWorkflowFile(t, dir, "reader.md", "---\non: workflow_dispatch\ninlined-imports: false\n---\n@include parsed.lock.yml\n<!-- {{#runtime-import hashed.lock.yml}} -->\n")
	parsed := filepath.Join(dir, "parsed.lock.yml")
	hashed := filepath.Join(dir, "hashed.lock.yml")

	missing := parent.CloneForWorker()
	_, err := missing.ParseWorkflowFile(path)
	require.ErrorContains(t, err, "parsed.lock.yml")
	failed := missing.WorkerOutcome()
	writeWorkflowFile(t, dir, "parsed.lock.yml", "Instructions.\n")
	var parseChange LockChanges
	parseChange.Record(parsed)
	require.True(t, parseChange.RequiresReplay(failed))

	early := parent.CloneForWorker()
	data, err := early.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.True(t, early.ReadOtherWorkflow())
	data.EngineDefinitions.DeclaredRuntimes = []*EngineDefinition{{ID: "broken"}}
	require.ErrorContains(t, early.CompileWorkflowData(data, path), "missing behaviors")
	require.False(t, early.ReadOtherWorkflow(), "build setup failed before reading any lock")
	outcome := early.WorkerOutcome()
	require.True(t, outcome.ReadOtherWorkflow)
	require.True(t, parseChange.RequiresReplay(outcome))

	writeWorkflowFile(t, dir, "hashed.lock.yml", "Hash input.\n")
	var hashChange LockChanges
	hashChange.Record(hashed)
	require.False(t, hashChange.RequiresReplay(outcome))
	worker := parent.CloneForWorker()
	require.NoError(t, worker.CompileWorkflow(path))
	outcome = worker.WorkerOutcome()
	require.True(t, parseChange.RequiresReplay(outcome))
	require.True(t, hashChange.RequiresReplay(outcome))
}

func TestCompilerWorkerFailureReplay(t *testing.T) {
	t.Chdir(t.TempDir())
	parent := newHostContractCompiler(t, "file", "caller.md")
	parent.batchMode = true
	parent.PrepareWorkerBatch()
	writeWorkflowFile(t, ".", "caller.md", "---\non: workflow_dispatch\nsafe-outputs:\n  call-workflow:\n    workflows: [absent]\n---\nRun.\n")
	w := parent.CloneForWorker()
	require.ErrorContains(t, w.CompileWorkflow("caller.md"), "not found")
	require.True(t, w.WorkerOutcome().ReadOtherWorkflow)

	dir := filepath.Join(".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	writeWorkflowFile(t, dir, "stale.md", "---\non: workflow_dispatch\n---\nWorker.\n")
	writeWorkflowFile(t, dir, "stale.lock.yml", "on: push\n")
	writeWorkflowFile(t, dir, "dispatch.md", "---\non: workflow_dispatch\nsafe-outputs:\n  dispatch-workflow:\n    workflows: [stale]\n---\nRun.\n")
	w = parent.CloneForWorker()
	require.ErrorContains(t, w.CompileWorkflow(filepath.Join(dir, "dispatch.md")), "does not support workflow_dispatch")
	require.True(t, w.WorkerOutcome().ReadOtherWorkflow)
	standalone := parent.CloneForWorker()
	require.NoError(t, standalone.CompileWorkflow(filepath.Join(dir, "stale.md")))
	require.False(t, standalone.WorkerOutcome().ReadOtherWorkflow)

	body := strings.Repeat("x", MaxExpressionSize+1)
	writeWorkflowFile(t, ".", "bad.md", "---\non: workflow_dispatch\nengine: copilot\nstrict: false\ninlined-imports: true\n---\n# Oversized\n\n"+body+"\n")
	for _, noEmit := range []bool{true, false} {
		parent.noEmit = noEmit
		w := parent.CloneForWorker()
		before := testutil.CaptureStderr(t, func() {
			w.emitCountedWarning("before validation")
			require.ErrorContains(t, w.CompileWorkflow("bad.md"), "expression size validation failed")
		})
		require.NotContains(t, before, "written to:")
		require.NoFileExists(t, "bad.invalid.yml")
		previous := parent.BatchReport().WarningCount
		got := testutil.CaptureStderr(t, func() {
			changed, err := parent.MergeBatchState(w.WorkerOutcome())
			require.NoError(t, err)
			require.False(t, changed)
		})
		require.Contains(t, got, "before validation")
		require.NotContains(t, got, console.FormatSuccessMessageStderr("bad.md"))
		require.Equal(t, previous+w.BatchReport().WarningCount, parent.BatchReport().WarningCount)
		require.NoFileExists(t, "bad.lock.yml")
		if noEmit {
			require.NoFileExists(t, "bad.invalid.yml")
			require.NotContains(t, got, "written to:")
		} else {
			require.Contains(t, got, "bad.invalid.yml")
			require.Contains(t, hostContractTree(t)["bad.invalid.yml"], body)
		}
	}
}

func TestCompilerWorkerDiagnosticThenSuccess(t *testing.T) {
	t.Chdir(t.TempDir())
	parent := NewCompiler()
	parent.PrepareWorkerBatch()
	w := parent.CloneForWorker()
	out := w.workflowOutput()
	// The host can receive diagnostic output before validation decides to continue.
	before := testutil.CaptureStderr(t, func() {
		out.writeInvalid("both.lock.yml", "diagnostic", "Diagnostic: ")
		require.NoError(t, w.writeWorkflowOutput(out, "both.lock.yml", "success", "source.md"))
	})
	require.Empty(t, before)
	require.NoFileExists(t, "both.invalid.yml")
	require.NoFileExists(t, "both.lock.yml")
	got := testutil.CaptureStderr(t, func() {
		changed, err := parent.MergeBatchState(w.WorkerOutcome())
		require.NoError(t, err)
		require.True(t, changed)
	})
	require.Contains(t, got, "both.invalid.yml")
	require.Equal(t, 1, strings.Count(got, "source.md"))
	files := hostContractTree(t)
	require.Equal(t, "diagnostic", files["both.invalid.yml"])
	require.Equal(t, "success", files["both.lock.yml"])
}

func TestCompilerWorkerNoEmitAndSkippedSource(t *testing.T) {
	t.Chdir(t.TempDir())
	var messages strings.Builder
	parent := NewCompiler(WithDiagnosticSink(&messages))
	parent.noEmit = true
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()

	writeWorkflowFile(t, ".", "shared.md", "---\nengine: copilot\n---\nShared.\n")
	skipped := parent.CloneForWorker()
	_, err := skipped.ParseWorkflowFile("shared.md")
	var shared *SharedWorkflowError
	require.ErrorAs(t, err, &shared)
	accepted := parent.CloneForWorker()
	require.NoError(t, accepted.writeWorkflowOutput(accepted.workflowOutput(), "dest.lock.yml", "contents", "source.md"))
	accepted.markdownPath = "shared.md"
	for _, outcome := range []WorkerOutcome{skipped.WorkerOutcome(), accepted.WorkerOutcome()} {
		changed, err := parent.MergeBatchState(outcome)
		require.NoError(t, err)
		require.False(t, changed)
	}
	require.Equal(t, console.FormatSuccessMessageStderr("source.md")+"\n", messages.String())
	require.NoFileExists(t, "dest.lock.yml")
	require.NoFileExists(t, "shared.lock.yml")
}

func TestCompilerWorkerGatewayPinNotices(t *testing.T) {
	const github = "ghcr.io/github/github-mcp-server:v1.0.0"
	const custom = "example.com/custom:v1"
	mirror := "registry.example.com/server@sha256:" + strings.Repeat("a", 64)
	data := &WorkflowData{}
	parent := NewCompiler()
	parent.PrepareWorkerBatch()
	render := func(c *Compiler) {
		pins := c.pinServices()
		var output strings.Builder
		pins.containers = map[string]string{github: mirror, custom: mirror}
		r := buildMCPRendererFactory(data, "json", false, false, mcpRenderInputs{pins: pins})(true)
		r.RenderGitHubMCP(&output, map[string]any{"type": "local", "version": "v1.0.0"}, data)
		require.NoError(t, renderCustomMCPConfigWrapperWithContext(&output, "custom", map[string]any{"container": custom}, true, data, pins))
		require.Equal(t, 2, strings.Count(output.String(), mirror))
	}
	first, second := parent.CloneForWorker(), parent.CloneForWorker()
	before := testutil.CaptureStderr(t, func() {
		render(parent.CloneForWorker()) // discarded
		resolveContainerImageWithPins(github, data, first.pinServices())
		render(first)
		render(second)
	})
	require.Empty(t, before)
	got := testutil.CaptureStderr(t, func() {
		_, err := parent.MergeBatchState(first.WorkerOutcome())
		require.NoError(t, err)
		_, err = parent.MergeBatchState(second.WorkerOutcome())
		require.NoError(t, err)
	})
	require.Equal(t, 2, strings.Count(got, "Container pin mapping applied"))
	require.Equal(t, got, testutil.CaptureStderr(t, func() { render(NewCompiler()) }))
}

func TestCompilerWorkerDetectorPinNotices(t *testing.T) {
	parent := NewCompiler()
	parent.actionResolver = actioncache.NewOfflineActionResolver(parent.GetSharedActionCache())
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	source := defaultAWFImageForRole(awfImageRoleSquid, "0.1.0")
	target := "mirror.example.com/squid@sha256:" + strings.Repeat("a", 64)
	var accepted []WorkerOutcome
	before := testutil.CaptureStderr(t, func() {
		for _, engine := range []string{"copilot", "codex", "copilot"} {
			w := parent.CloneForWorker()
			data := &WorkflowData{
				Engine:      &EngineConfig{ID: engine},
				SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
				Sandbox: SandboxConfig{
					Agent: &AgentSandboxConfig{Type: SandboxTypeAWF, Version: "v0.1.0"},
				},
			}
			w.repositoryPins.containers = map[string]string{source: target}
			require.NoError(t, w.validateBYOKProviderHostAllowlist(w.engineBinding, data, "test.md"))
			require.NoError(t, w.validateWIFEngineAuth(w.engineBinding, data))
			job, err := w.standaloneSteps().buildDetectionJob(data, activationResult{hasActivation: true})
			require.NoError(t, err)
			require.NotNil(t, job)
			accepted = append(accepted, w.WorkerOutcome())
		}
	})
	require.NotContains(t, before, "Container pin mapping applied")
	got := testutil.CaptureStderr(t, func() {
		for _, outcome := range accepted[1:] { // discard the first attempt
			_, err := parent.MergeBatchState(outcome)
			require.NoError(t, err)
		}
	})
	require.Equal(t, 1, strings.Count(got, "Container pin mapping applied"))
	require.Contains(t, got, target)
}

func TestCompilerWorkerLockChange(t *testing.T) {
	t.Chdir(t.TempDir())
	var messages strings.Builder
	parent := NewCompiler(WithDiagnosticSink(&messages))
	parent.PrepareWorkerBatch()
	writeWorkflowFile(t, ".", "a.lock.yml", "GH_AW_NAME_0123456789abcdef_EOF")
	w := parent.CloneForWorker()
	require.NoError(t, w.writeWorkflowOutput(w.workflowOutput(), "a.lock.yml", "GH_AW_NAME_ffffffffffffffff_EOF", "a.md"))
	changed, err := parent.MergeBatchState(w.WorkerOutcome())
	require.NoError(t, err)
	require.False(t, changed)
	require.Equal(t, 1, strings.Count(messages.String(), "a.md"))
	require.Equal(t, "GH_AW_NAME_0123456789abcdef_EOF", hostContractTree(t)["a.lock.yml"])
}

func TestCompilerWorkerMetadataSpinners(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fakeGHBin requires a POSIX shell")
	}
	fakeGHBin(t, `case "$2" in
  /users/person) echo User ;;
  /repos/person/repo) echo '{"visibility":"public"}' ;;
  *) echo 'metadata unavailable' >&2; exit 1 ;;
esac`)
	t.Setenv("ACCESSIBLE", "")
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm")
	terminalOutput := func(worker bool) string {
		c := NewCompiler()
		if worker {
			c.PrepareWorkerBatch()
			c = c.CloneForWorker()
		}
		c.SetRepositorySlug("person/repo")
		master, slave, err := pty.Open()
		require.NoError(t, err)
		defer master.Close()
		defer slave.Close()
		original := os.Stderr
		os.Stderr = slave
		defer func() { os.Stderr = original }()
		require.True(t, c.repositoryOwnerIsIndividualUser())
		require.True(t, c.computeIsPublicRepo())
		_, err = slave.WriteString("\n")
		require.NoError(t, err)
		line, err := bufio.NewReader(master).ReadString('\n')
		require.NoError(t, err)
		return line
	}
	require.Contains(t, terminalOutput(false), "\x1b[K")
	require.NotContains(t, terminalOutput(true), "\x1b[K")

	parent := NewCompiler()
	var reported error
	parent.ctx = ctxutil.WithOperationReporter(t.Context(), func(operation string) func(error) {
		require.Contains(t, operation, "GitHub CLI: Fetch metadata")
		return func(err error) { reported = err }
	})
	parent.PrepareWorkerBatch()
	defer parent.FinishWorkerBatch()
	_, err := parent.CloneForWorker().runMetadataGH("Fetch metadata", "api", "/repos/missing/repo")
	require.ErrorContains(t, err, "metadata unavailable")
	require.ErrorIs(t, reported, err)
}
