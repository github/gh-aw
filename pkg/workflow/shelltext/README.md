# Bash text boundaries

The compiler and CLI share the interpretation of one script, not a rewrite
policy. Actions expressions are masked byte for byte for Bash parsing, keeping
line breaks and source offsets. Quoted heredocs stay literal even inside an
expanding heredoc.

The CLI uses `TransformExecutable` to leave comments and literal bodies alone.
The compiler scans comments and expanding bodies because Actions interpolates
them before Bash runs. It validates expressions in the original script,
including quoted bodies, even when rewriting was skipped.

`Expressions` extracts Actions expressions, including incomplete trailing
wrappers. `UsesCodeEvaluation` detects shell evaluation and conservatively
returns true when parsing fails. `QuotedHeredocs` returns literal bodies and
their closing delimiters; `WithoutQuotedHeredocs` removes those bodies while
retaining comments. Both report whether boundaries were proven.
`TransformOutsideQuoted` transforms outside quoted heredocs and leaves the
original content unchanged when boundaries are uncertain.
`TransformOutsideQuotedAt` also supplies source offsets to the transformation.
`UnquotedExpressionStarts` returns byte offsets of expressions in unquoted
words, excluding quoted text, heredoc bodies, comments and arithmetic. It
returns no offsets if parsing fails.

The package uses `pkg/workflow/gradershell` for Bash AST parsing.

Uncertain boundaries prevent edits. The CLI gets a value-free error; the
compiler decides which expressions to reject. Workflow settings, allowlists,
environment names, diagnostics and step generation stay outside this package.
