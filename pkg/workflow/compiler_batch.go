package workflow

import (
	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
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

func (c *Compiler) BatchReport() BatchReport { return c.report.BatchReport() }
func (c *operation) IncrementWarningCount()  { c.report.IncrementWarningCount() }
func (c *operation) IncrementExperimentalWarningCount() {
	c.report.IncrementExperimentalWarningCount()
}
func (c *Compiler) ResetWarningCount()                  { c.report.ResetWarningCount() }
func (c *Compiler) AddSafeUpdateWarning(warning string) { c.report.AddSafeUpdateWarning(warning) }
