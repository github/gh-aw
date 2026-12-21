# Bash text boundaries

The compiler and CLI share the interpretation of one script, not a rewrite
policy. Actions expressions are masked byte for byte for Bash parsing, keeping
line breaks and source offsets. Quoted heredocs stay literal even inside an
expanding heredoc.

The CLI uses `TransformExecutable` to leave comments and literal bodies alone.
The compiler scans comments and expanding bodies because Actions interpolates
them before Bash runs. It validates expressions in the original script,
including quoted bodies, even when rewriting was skipped.

Uncertain boundaries prevent edits. The CLI gets a value-free error; the
compiler decides which expressions to reject. Workflow settings, allowlists,
environment names, diagnostics and step generation stay outside this package.
