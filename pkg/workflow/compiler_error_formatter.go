package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
)

// formatCompilerError creates a formatted compiler error at line 1, column 1.
// Use this when the exact source position is unknown; IDE tooling can still navigate to the file.
// Use formatCompilerErrorWithPosition when a specific line/column is available.
// When cause is a *WorkflowValidationError with Line > 0, the error's own position is used
// instead of the default 1:1, giving precise IDE-navigable locations.
//
// filePath: the file path to include in the error (typically markdownPath or lockFile)
// errType: the error type ("error" or "warning")
// message: the error message text
// cause: optional underlying error to wrap (use nil for validation errors)
func formatCompilerError(filePath string, errType string, message string, cause error) error {
	line, column := 1, 1
	// Promote precise source location from WorkflowValidationError when available so that
	// the emitted "file:line:col: error:" prefix points directly at the problematic field
	// rather than always defaulting to line 1, column 1.
	var vErr *WorkflowValidationError
	if errors.As(cause, &vErr) && vErr.Line > 0 {
		line = vErr.Line
		if vErr.Column > 0 {
			column = vErr.Column
		}
		if vErr.File != "" {
			filePath = vErr.File
		}
	}
	return formatCompilerErrorWithPosition(filePath, line, column, errType, message, cause)
}

// isFormattedCompilerError reports whether err is already a console-formatted compiler error
// produced by formatCompilerError, formatCompilerErrorWithPosition, or parser.FormatImportError.
// Use this instead of fragile string-contains checks to avoid double-wrapping.
func isFormattedCompilerError(err error) bool {
	var wce *diagnostics.FormattedError
	if errors.As(err, &wce) {
		return true
	}
	// Also detect errors from the parser package (e.g. FormatImportError) which are already
	// console-formatted with source location and must not be re-wrapped.
	var fpe *parser.FormattedParserError
	return errors.As(err, &fpe)
}

func formatCompilerErrorWithPosition(path string, line, column int, kind, message string, cause error) error {
	return diagnostics.WithPosition(path, line, column, kind, message, cause)
}
func formatCompilerErrorWithContext(path string, line, column int, kind, message string, cause error, context []string) error {
	return diagnostics.WithContext(path, line, column, kind, message, cause, context)
}
func formatCompilerMessage(path, kind, message string) string {
	return diagnostics.Message(path, kind, message)
}

type diagnosticSink diagnostics.Sink

func (c *compilerInputs) sink() diagnosticSink { return diagnosticSink(c.report.Sink) }

func (s diagnosticSink) emitDiagnostic(line string)      { diagnostics.Sink(s).Notice(line) }
func (c *compilerInputs) emitDiagnostic(line string)     { c.report.Notice(line) }
func (c *compilerInputs) emitCountedWarning(line string) { c.report.Warning(line) }
func (c *compilerInputs) emitTipOnce(path, message string) {
	if !c.quiet {
		c.report.TipOnce(path, message)
	}
}
