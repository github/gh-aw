package cli

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/github/gh-aw/pkg/workflow"
)

type directoryCompileOutcome struct {
	result compileWorkflowFileResult
	worker *workflow.WorkerOutcome // nil when the existing lock failed SBOM validation
}

func (stage *compilePipelineStage) compileParallel(ctx context.Context, files []string, opts compileWorkflowFileOptions) error {
	outcomes := make([]directoryCompileOutcome, len(files))
	pending := make(chan int, len(files))
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		outcomes[i].result = prepareWorkflowFile(file, opts.validateSBOM)
		if outcomes[i].result.validationResult.Valid {
			pending <- i
		}
	}
	close(pending)

	stage.compiler.PrepareWorkerBatch()
	defer stage.compiler.FinishWorkerBatch()
	start := time.Now()
	var workers sync.WaitGroup
	count := stage.config.directoryWorkers(len(pending))
	for range count {
		workers.Go(func() {
			for i := range pending {
				if ctx.Err() != nil {
					return
				}
				worker := stage.compiler.CloneForWorker()
				outcomes[i].result.compile(ctx, worker, files[i])
				state := worker.WorkerOutcome()
				outcomes[i].worker = &state
			}
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	compileOrchestrationLog.Printf("Directory workers (%d) finished in %s", count, time.Since(start))

	start = time.Now()
	changed := false
	changedAlias := false
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		outcome := &outcomes[i]
		result := &outcome.result
		switch {
		case outcome.worker == nil:
			// Preserve the preflight error without touching the existing lock.
		case changedAlias || changed && outcome.worker.ReadOtherWorkflow:
			// Even a failed read may now succeed. Discard all speculative effects.
			*result = compileWorkflowFile(ctx, stage.compiler, file, opts)
			changedAlias = changedAlias || isLockSymlink(result.lockFile)
		default:
			wrote, err := stage.compiler.MergeBatchState(*outcome.worker)
			changed = changed || wrote
			changedAlias = changedAlias || wrote && isLockSymlink(result.lockFile)
			if err != nil {
				result.fail("compilation_error", err)
			}
			result.finish(ctx, stage.compiler, file, opts)
		}
		stage.stats.Total++
		stage.recordFile(file, *result)
		*stage.results = append(*stage.results, result.validationResult)
	}
	compileOrchestrationLog.Printf("Ordered emission and validation finished in %s", time.Since(start))
	return nil
}

// Writes through a lock symlink can change a file that has no lock-named alias at its read site.
func isLockSymlink(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		compileOrchestrationLog.Printf("Cannot inspect lock path %s for replay: %v", path, err)
		return !os.IsNotExist(err)
	}
	return info.Mode()&os.ModeSymlink != 0
}
