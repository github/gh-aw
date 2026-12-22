package workflow

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/workflow/actioncache"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
)

// PrepareWorkerBatch loads the batch snapshot once, before any clones are made.
// Leave the parent idle until all workers have finished. Defer FinishWorkerBatch
// on the parent so even an abandoned batch releases its snapshot.
func (c *Compiler) PrepareWorkerBatch() {
	c.GetSharedActionCache().FreezePinView()
	c.ensureEngineReleaseCache()
	// loadRepoConfig reports and caches failures as well as successful loads.
	_, _ = c.loadRepoConfig()
	c.configureGHESCompatibility()
}

// FinishWorkerBatch restores live pin selection after all workers and replays.
func (c *Compiler) FinishWorkerBatch() {
	c.actionCache.UnfreezePinView()
}

// CloneForWorker creates a single-file compiler from a prepared parent. Only
// synchronized services and immutable settings are shared. Injected callbacks
// must be safe to call concurrently.
func (c *Compiler) CloneForWorker() *Compiler {
	out := &deferredWorkflowOutput{}
	w := &Compiler{
		configuredModelValidator: c.configuredModelValidator,
		compilerInputs: compilerInputs{
			buildSettings: c.buildSettings,
			engineBinding: c.newEngineBinding(),
			worker:        out, report: diagnostics.Reporter{Sink: diagnostics.Sink{Writer: out}, Defer: out.deferReport},
			compilerBuild: c.compilerBuild, defaultGHHost: c.defaultGHHost,
			stringInput: c.stringInput, verbose: c.verbose, quiet: c.quiet, batchMode: c.batchMode,
			engineOverride: c.engineOverride, customOutput: c.customOutput,
			skipValidation: c.skipValidation, lint: c.lint, noEmit: c.noEmit, readOnly: c.readOnly,
			verifyAuthorization: c.verifyAuthorization, failFast: c.failFast,
			allowActionRefs: c.allowActionRefs, approve: c.approve,
			refreshStopTime: c.refreshStopTime, forceRefreshActionPins: c.forceRefreshActionPins,
			actionMode: c.actionMode, actionTag: c.actionTag, actionsRepo: c.actionsRepo,
			skipHeader: c.skipHeader, noLogo: c.noLogo, inlinePrompt: c.inlinePrompt, splitSet: c.splitSet,
			requireDocker: c.requireDocker, requireSelfHosted: c.requireSelfHosted,

			gitRoot: c.gitRoot, repositorySlug: c.repositorySlug, repositorySlugLocked: c.repositorySlugLocked,
			repoConfig: c.repoConfig, repoConfigErr: c.repoConfigErr, repoConfigLoaded: c.repoConfigLoaded,
			repositoryPins: c.repositoryPins, ghesCompatFromCLI: c.ghesCompatFromCLI,
			ghesCompatConfigured: c.ghesCompatConfigured,

			actionCache: c.actionCache, actionResolver: c.actionResolver, actionCacheCleared: c.actionCacheCleared,
			actionAdvisories: c.actionAdvisories, ownerTypeCache: c.ownerTypeCache,
			engineReleaseCache: c.engineReleaseCache, engineReleaseClient: c.engineReleaseClient,
			engineReleaseNow: c.engineReleaseNow,
		},
	}
	w.initLocalState(c.priorManifests)
	w.SetContext(c.ctx)
	cache := w.getSharedImportCache()
	cache.SetLocalIncludeObserver(out.includes.recordRuntimeImport)
	if w.verifyAuthorization {
		cache.SetLocalOnlyRoot(w.gitRoot)
	}

	return w
}

// Each worker compiles one file once, so it can prepare at most one lint
// completion, post-lint report and candidate lock.
type deferredWorkflowOutput struct {
	lockFile, yaml, markdownPath string
	beforeLint                   []func(*Compiler) error
	finishLint                   func(*Compiler) error
	postLint                     *postLintReport
	actionUsage                  actioncache.ActionPinUsage
	reads                        workflowReadRecorder
	includes                     workflowReadRecorder
}

func (out *deferredWorkflowOutput) enqueue(effect func(*Compiler)) {
	out.beforeLint = append(out.beforeLint, func(parent *Compiler) error {
		effect(parent)
		return nil
	})
}

func (out *deferredWorkflowOutput) deferReport(effect func(*diagnostics.Reporter) error) {
	out.beforeLint = append(out.beforeLint, func(parent *Compiler) error { return effect(&parent.report) })
}

// Write copies one formatted diagnostic before the formatter reuses its buffer.
func (out *deferredWorkflowOutput) Write(p []byte) (int, error) {
	text := string(p)
	out.enqueue(func(parent *Compiler) {
		if _, err := fmt.Fprint(parent.report.Destination(), text); err != nil {
			workflowLog.Printf("Failed to replay compiler diagnostic: %v", err)
		}
	})
	return len(p), nil
}

func (out *deferredWorkflowOutput) writeLock(lockFile, yaml, markdownPath string) (string, error) {
	out.lockFile, out.yaml, out.markdownPath = lockFile, yaml, markdownPath
	return "", nil
}

func (out *deferredWorkflowOutput) writeInvalid(lockFile, yaml, message string) {
	// A suppressed diagnostic can be followed by a successful lock write.
	out.enqueue(func(parent *Compiler) {
		parent.workflowOutput().writeInvalid(lockFile, yaml, message)
	})
}

// Queue only the values needed for replay, never the worker or its job graph.
func (out *deferredWorkflowOutput) emitPinWarning(key, message string) {
	out.enqueue(func(parent *Compiler) {
		warnings := parent.GetSharedActionPinWarnings()
		if !warnings[key] {
			warnings[key] = true
			parent.emitDiagnostic(message)
		}
	})
}

// Keep diagnostics in order relative to release warnings, whose attribution,
// diagnostic and count are decided together on the parent.
func (c *compilerInputs) recordDiagnostic(d CompilerDiagnostic) {
	if c.worker != nil {
		c.worker.enqueue(func(parent *Compiler) {
			parent.recordDiagnostic(d)
		})
		return
	}
	report := c.report.Totals()
	report.Diagnostics = append(report.Diagnostics, d)
}

// WorkerOutcome retains one attempted file's effects independently of its
// compile result. Discard it without merging to drop a speculative attempt.
type WorkerOutcome struct {
	ReadOtherWorkflow bool
	reads             workflowReadRecorder
	output            *deferredWorkflowOutput
	contribution      diagnostics.FileContribution
}

// The import cache reports includes (even from nested inspections) directly
// to the attempt. Combine them with direct reads on each operation's exit.
func (c *Compiler) collectWorkflowReads() workflowReadRecorder {
	if c.worker == nil {
		return c.workflowReads
	}
	c.workflowReads.absorb(c.worker.includes)
	c.worker.includes = workflowReadRecorder{}
	c.worker.reads.absorb(c.workflowReads)
	c.workflowReads.paths = nil
	return c.worker.reads
}

func (reads *workflowReadRecorder) absorb(other workflowReadRecorder) {
	if reads.paths == nil {
		reads.paths = other.paths
	} else {
		maps.Copy(reads.paths, other.paths)
	}
	reads.namedLock = reads.namedLock || other.namedLock
	reads.unresolved = reads.unresolved || other.unresolved
}

// WorkerOutcome transfers the worker's accumulated state after success or
// failure, including parse errors. Do not reuse the worker afterwards.
func (c *Compiler) WorkerOutcome() WorkerOutcome {
	// Standalone helpers such as PrepareWorkQueuePolicy can also observe files.
	reads := c.collectWorkflowReads()
	return WorkerOutcome{
		ReadOtherWorkflow: reads.readOtherWorkflow(),
		reads:             reads,
		output:            c.worker,
		contribution:      c.report.FileContribution,
	}
}

// MergeBatchState accepts one outcome in input order after the workers join.
// Unlike a discarded attempt, an accepted failure keeps the contributions and
// diagnostics already delivered. A checked failure stops the remaining stages:
// lint, routing and safe-update reports, generated action usage, then the lock.
// Only an actual lock write (not invalid output) reports a change for replay.
func (c *Compiler) MergeBatchState(result WorkerOutcome) (bool, error) {
	out := result.output
	if out == nil || c.worker != nil {
		return false, errors.New("worker outcomes must be merged on the parent compiler")
	}
	c.report.AddFileContribution(result.contribution)
	c.actionResolver.MergeActionUsage(&out.actionUsage)
	for _, replay := range out.beforeLint {
		if err := replay(c); err != nil {
			return false, err
		}
	}
	if out.finishLint != nil {
		if err := out.finishLint(c); err != nil {
			return false, err
		}
	}
	if out.postLint != nil {
		out.postLint.publish(&c.compilerInputs)
	}
	if out.lockFile == "" {
		return false, nil
	}
	host := c.workflowOutput()
	err := c.writeWorkflowOutput(host, out.lockFile, out.yaml, out.markdownPath)
	return wroteLock(host), err
}

// LockChanges tracks actual writes in emission order, including serial replays.
type LockChanges struct {
	files        map[string]os.FileInfo
	changedAlias bool
}

// Record remembers a written lock's identity once for all remaining readers.
func (changes *LockChanges) Record(path string) {
	info, err := os.Lstat(path)
	if err != nil {
		workflowLog.Printf("Cannot inspect lock path %s for replay: %v", path, err)
		changes.changedAlias = true
		return
	}
	// A write through a symlink can affect readers of a non-lock destination.
	if info.Mode()&os.ModeSymlink != 0 {
		changes.changedAlias = true
		return
	}
	if changes.files == nil {
		changes.files = make(map[string]os.FileInfo)
	}
	changes.files[filepath.Clean(path)] = info
}

// RequiresReplay checks the live filesystem after emission so even a missing
// read can now match an earlier write through a differently spelled path.
func (changes *LockChanges) RequiresReplay(outcome WorkerOutcome) bool {
	if changes.changedAlias {
		return true
	}
	if len(changes.files) == 0 {
		return false
	}
	if outcome.reads.unresolved {
		return true
	}
	for path := range outcome.reads.paths {
		if _, ok := changes.files[path]; ok {
			return true
		}
		read, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			workflowLog.Printf("Cannot inspect input %s for replay: %v", path, err)
			return true
		}
		for _, written := range changes.files {
			if os.SameFile(read, written) {
				return true
			}
		}
	}
	return false
}
