package workflow // want "remove stale broadparam exception: sample.go narrowed" "remove stale broadparam exception: sample.go removed"

import "github.com/github/gh-aw/pkg/workflow/model"

type WorkflowData = model.Workflow
type Compiler struct {
	report reporter
	worker int
}
type alias = *Compiler
type operation struct{ report reporter }
type resolver struct{ markdownPath string }
type compilation struct{ refs, engines, settings, compileState int }
type reporter struct{}

func (reporter) warn() {}

type hidden struct{ alias }                // want "store only"
type nested struct{ data []*WorkflowData } // want "store only"
type wrapped struct{ op operation }        // want "store only"
type compilerList []*Compiler              // want "store only"
type holder struct{ inputs compilerList }  // want "store only"
type recursive []recursive
type hiddenAlias = struct{ c *Compiler } // want "store only"
func box(c *Compiler)                    { _ = struct{ c *Compiler }{c} }           // want "store only"
func multi(w *WorkflowData) string       { x, n := w, 1; _ = n; return x.Name }     // want "pass Name"
func multiVar(w WorkflowData) string     { var n, x = 1, w; _ = n; return x.Tools } // want "pass Tools"
func callbacks() {
	before := func() {}
	report := func(c *Compiler) { c.report.warn() }
	_, _ = before, report
}

var callback = func(*Compiler) {}

type copied WorkflowData               // want "store only"
type indirect struct{ config *hidden } // want "store only"
func discard(c *Compiler)              { _ = c }         // want "drop unused Compiler"
func discardCopy(w *WorkflowData)      { x := w; _ = x } // want "drop unused Workflow"

//nolint:broadparam
func unused(*Compiler) {} // want "drop unused Compiler"
func closure(c alias) func() { // want "reporter or file inputs instead of Compiler"
	return func() { c.report.warn() }
}
func bound(op *operation) func()   { return op.report.warn }                  // want "instead of operation"
func file(r resolver) string       { return r.markdownPath }                  // want "instead of resolver"
func (c *compilation) narrow() int { return c.refs + c.engines + c.settings } // want "instead of compilation"
func (c *compilation) state() int  { return c.compileState }
func tools(w *WorkflowData) bool { // want "pass Tools"
	return w != nil && w.Tools != "" && (*w).Tools != "none"
}
func forward(w *WorkflowData)         { tools(w) }
func copyName(w *WorkflowData) string { x := w; return x.Name }      // want "pass Name"
func copyCompiler(c *Compiler)        { var x = c; x.report.warn() } // want "instead of Compiler"
func forwardCopy(w *WorkflowData)     { x := w; tools(x) }

var literal = func(w WorkflowData) string { return w.Name } // want "pass Name"
func existing(c *Compiler)                                  { c.report.warn() }
func stillNeeded(c *Compiler) int                           { return c.worker }
func narrowed()                                             {}

type engine interface{ Execute(*WorkflowData) }
type runner struct{}

func (runner) Install(w *WorkflowData) { _ = w.Tools }

func (runner) Execute(w *WorkflowData) { _ = w.Tools }
func (runner) Other(w *WorkflowData)   { _ = w.Tools } // want "pass Tools"
