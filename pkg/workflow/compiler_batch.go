package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/diagnostics"

	"github.com/github/gh-aw/pkg/actionpins"
)

// StartBatch prepares the compiler for another batch after all workers finish.
// Only container mapping notices repeat; other pin warnings last for the session.
func (c *Compiler) StartBatch() {
	c.ResetWarningCount()
	actionpins.ResetContainerMappingNotices(c.GetSharedActionPinWarnings())
	resolver := c.GetSharedActionResolver()
	resolver.ResetResolutionMemo()
	resolver.ResetCommitReachability()
}

type BatchReport = diagnostics.BatchReport

func (c *compilerInputs) BatchReport() BatchReport { return c.report.BatchReport() }
func (c *compilerInputs) IncrementWarningCount()   { c.report.IncrementWarningCount() }
func (c *compilerInputs) IncrementExperimentalWarningCount() {
	c.report.IncrementExperimentalWarningCount()
}
func (c *compilerInputs) ResetWarningCount()                  { c.report.ResetWarningCount() }
func (c *compilerInputs) AddSafeUpdateWarning(warning string) { c.report.AddSafeUpdateWarning(warning) }
