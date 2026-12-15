package workflow

import (
	"errors"
	"fmt"
	"maps"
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
	c.actionCache.unfreezePinView()
}

// CloneForWorker creates a single-file compiler from a prepared parent. Only
// synchronized services and immutable settings are shared. Injected callbacks
// must be safe to call concurrently.
func (c *Compiler) CloneForWorker() *Compiler {
	w := *c
	w.worker = &deferredWorkflowOutput{}
	w.writer = w.worker
	w.SetContext(c.ctx)
	w.resetForParse("")
	w.workflowIdentifier = ""
	w.fileTracker = nil // Only the parent runs post-processing generators.
	w.allowedDomainsCache = make(map[string]allowedDomain)
	w.permissionWarningShown = make(map[string]string)
	w.priorManifests = maps.Clone(c.priorManifests)
	w.importCache = nil
	cache := w.getSharedImportCache()
	cache.SetLocalIncludeObserver(w.workflowReads.recordRuntimeImport)
	if w.verifyAuthorization {
		cache.SetLocalOnlyRoot(w.gitRoot)
	}

	w.batchState = newBatchState()
	w.actionPinWarnings = make(map[string]bool)
	return &w
}

type deferredWorkflowOutput struct {
	lockFile, yaml string
	replay         []func(*Compiler) error
	lint           func(*Compiler) error
	actionUsage    actionUsage
}

func (out *deferredWorkflowOutput) enqueue(effect func(*Compiler)) {
	out.replay = append(out.replay, func(parent *Compiler) error {
		effect(parent)
		return nil
	})
}

// Write copies one formatted diagnostic before the formatter reuses its buffer.
func (out *deferredWorkflowOutput) Write(p []byte) (int, error) {
	text := string(p)
	out.enqueue(func(parent *Compiler) {
		if _, err := fmt.Fprint(parent.destination(), text); err != nil {
			workflowLog.Printf("Failed to replay compiler diagnostic: %v", err)
		}
	})
	return len(p), nil
}

func (out *deferredWorkflowOutput) writeLock(lockFile, yaml string) (string, error) {
	out.lockFile, out.yaml = lockFile, yaml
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
func (c *Compiler) recordDiagnostic(d CompilerDiagnostic) {
	if c.worker != nil {
		c.worker.enqueue(func(parent *Compiler) {
			parent.recordDiagnostic(d)
		})
		return
	}
	c.diagnostics = append(c.diagnostics, d)
}

// WorkerOutcome retains one attempted file's effects independently of its
// compile result. Discard it without merging to drop a speculative attempt.
type WorkerOutcome struct {
	ReadOtherWorkflow                                       bool
	output                                                  *deferredWorkflowOutput
	markdownPath                                            string
	warningCount, experimentalWarnings, lowSeverityWarnings int
	scheduleWarnings, safeUpdateWarnings                    []string
	copilotTipNeeded                                        bool
	defaultRoutingCount                                     int
	featureUsage                                            map[string]int
}

// WorkerOutcome transfers the worker's accumulated state after success or
// failure, including parse errors. Do not reuse the worker afterwards.
func (c *Compiler) WorkerOutcome() WorkerOutcome {
	return WorkerOutcome{
		ReadOtherWorkflow:    c.ReadOtherWorkflow(),
		output:               c.worker,
		markdownPath:         c.markdownPath,
		warningCount:         c.warningCount,
		experimentalWarnings: c.experimentalWarnings,
		lowSeverityWarnings:  c.lowSeverityWarnings,
		scheduleWarnings:     c.scheduleWarnings,
		safeUpdateWarnings:   c.safeUpdateWarnings,
		copilotTipNeeded:     c.copilotTipNeeded,
		defaultRoutingCount:  c.defaultRoutingCount,
		featureUsage:         c.featureUsage,
	}
}

// MergeBatchState accepts one outcome in input order after the workers join.
// Only an actual lock write (not invalid output) reports a change for replay.
func (c *Compiler) MergeBatchState(result WorkerOutcome) (bool, error) {
	out := result.output
	if out == nil || c.worker != nil {
		return false, errors.New("worker outcomes must be merged on the parent compiler")
	}
	c.warningCount += result.warningCount
	c.experimentalWarnings += result.experimentalWarnings
	c.lowSeverityWarnings += result.lowSeverityWarnings
	c.scheduleWarnings = append(c.scheduleWarnings, result.scheduleWarnings...)
	c.safeUpdateWarnings = append(c.safeUpdateWarnings, result.safeUpdateWarnings...)
	c.copilotTipNeeded = c.copilotTipNeeded || result.copilotTipNeeded
	c.defaultRoutingCount += result.defaultRoutingCount
	for feature, count := range result.featureUsage {
		c.featureUsage[feature] += count
	}
	c.actionResolver.mergeActionUsage(&out.actionUsage)
	for _, replay := range out.replay {
		if err := replay(c); err != nil {
			return false, err
		}
	}
	if out.lint != nil {
		if err := out.lint(c); err != nil {
			return false, err
		}
	}
	if out.lockFile == "" {
		return false, nil
	}
	host := c.workflowOutput()
	err := c.writeWorkflowOutput(host, out.lockFile, out.yaml, result.markdownPath)
	file, ok := host.(*fileWorkflowOutput)
	return ok && file.changed, err
}
