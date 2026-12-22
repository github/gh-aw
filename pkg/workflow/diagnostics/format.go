package diagnostics

import (
	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/logger"
)

var compilerErrorLog = logger.New("workflow:compiler_error_formatter")

// FormattedError carries the formatted diagnostic string (returned by Error())
// and the original underlying error (returned by Unwrap()), preserving the error chain
// for errors.Is/As callers while keeping the displayed string free of duplication.
type FormattedError struct {
	formatted string
	cause     error
}

func (e *FormattedError) Error() string { return e.formatted }
func (e *FormattedError) Unwrap() error { return e.cause }

// WithPosition creates a formatted compiler error with specific line/column position.
//
// filePath: the file path to include in the error
// line: the line number where the error occurred
// column: the column number where the error occurred
// errType: the error type ("error" or "warning")
// message: the error message text
// cause: optional underlying error to wrap (use nil for validation errors)
func WithPosition(filePath string, line int, column int, errType string, message string, cause error) error {
	compilerErrorLog.Printf("Formatting compiler error: file=%s, line=%d, column=%d, type=%s, message=%s", filePath, line, column, errType, message)
	formattedErr := console.FormatErrorStderr(console.CompilerError{
		Position: console.ErrorPosition{
			File:   filePath,
			Line:   line,
			Column: column,
		},
		Type:    errType,
		Message: message,
	})

	// Always return a *FormattedError so isFormattedCompilerError can detect it.
	// cause may be nil for validation errors that have no underlying cause.
	return &FormattedError{formatted: formattedErr, cause: cause}
}

// WithContext creates a formatted compiler error with specific
// line/column position and source-code context lines for Rust-style rendering.
// Use this when source context is available; otherwise use WithPosition.
//
// filePath: the file path to include in the error
// line: the line number where the error occurred
// column: the column number where the error occurred
// errType: the error type ("error" or "warning")
// message: the error message text
// cause: optional underlying error to wrap (use nil for validation errors)
// context: source code lines around the error for Rust-like snippet rendering
func WithContext(filePath string, line int, column int, errType string, message string, cause error, context []string) error {
	compilerErrorLog.Printf("Formatting compiler error with context: file=%s, line=%d, column=%d, type=%s, context=%d lines", filePath, line, column, errType, len(context))
	formattedErr := console.FormatErrorStderr(console.CompilerError{
		Position: console.ErrorPosition{
			File:   filePath,
			Line:   line,
			Column: column,
		},
		Type:    errType,
		Message: message,
		Context: context,
	})

	return &FormattedError{formatted: formattedErr, cause: cause}
}

// Message creates a formatted compiler message string (for warnings printed to stderr)
// filePath: the file path to include in the message (typically markdownPath or lockFile)
// msgType: the message type ("error" or "warning")
// message: the message text
func Message(filePath string, msgType string, message string) string {
	return console.FormatErrorStderr(console.CompilerError{
		Position: console.ErrorPosition{
			File:   filePath,
			Line:   0,
			Column: 0,
		},
		Type:    msgType,
		Message: message,
	})
}
