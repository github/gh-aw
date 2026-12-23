# ADR-92168: Quote unquoted run-step expression bindings

**Date**: 2026-12-23
**Status**: Draft
**PR**: #92168

## Context

The run-step sanitizer (`pkg/workflow/run_step_sanitizer.go`) moves `${{ expr }}` out of `run:` scripts and into environment variables. Before this change it replaced each expression with a bare `$GH_AW_VAR`.

When the expression sits in an unquoted Bash word, such as `tar -xf ${{ github.event.x }}`, Bash word-splits and globs the expanded value. Whitespace or glob characters in attacker-controlled data then become extra command arguments. Code scanning alert 1304 (CWE-88, argument injection, high severity) reports this.

Forces:
- The existing transform was string-based and only knew about quoted and unquoted regions, not about heredocs, comments, or arithmetic.
- Existing workflows already contain many expressions that are quoted or in heredocs. Their generated output should stay stable.
- PowerShell `run:` steps use different quoting rules.

Not inferable from PR evidence: the exact set of workflows in the wild that contain unquoted expressions, so the blast radius of regenerated lock files is unknown.

## Decision

Quote the env-var reference only where Bash would expand it unquoted, and decide that position with the Bash parser.

- `shelltext.UnquotedExpressionStarts` parses the script with the Bash syntax parser. It returns the offsets of expressions that appear inside an unquoted `syntax.Word`. It skips heredoc bodies and arithmetic contexts.
- `shelltext.TransformOutsideQuotedAt` is the existing transform, extended to pass each segment's byte offset.
- The sanitizer emits `"$GH_AW_VAR"` for expressions at those offsets. Quoted, heredoc, comment, and arithmetic occurrences keep the previous output (`$GH_AW_VAR` or `${GH_AW_VAR}`).
- PowerShell is unchanged.
- `TestSanitizeRunStepExpressionsQuotesUnquotedWords` runs the rewritten script in Bash with a value containing spaces and `*`, and checks that the output is one argument per word.

## Alternatives Considered

1. **Quote every occurrence unconditionally.** Rejected. Inside single quotes or heredocs, the added quotes change the meaning. Inside double quotes, it produces `""$VAR""`. It also changes the output of many existing workflows that are already safe.
2. **Extend the string-based context scanner.** Rejected. The scanner can't reliably tell heredocs, comments, and arithmetic apart from words. The parser can.
3. **Reject unquoted expressions at compile time.** Rejected for now. It would break existing workflows and force authors to rewrite scripts, when the sanitizer can fix them automatically.

## Consequences

Positive:
- Expressions in unquoted words are no longer split or globbed, which closes the CWE-88 pattern for `run:` steps.
- Quoted, heredoc, and comment occurrences keep their previous output, so most existing output is unchanged.
- A real Bash regression test checks the runtime behavior, not only the emitted string.

Negative:
- If a script does not parse, `UnquotedExpressionStarts` returns nothing. Unparsable scripts keep bare references, so this fails open.
- Lock files for workflows with unquoted expressions will change when recompiled.
- Unquoted occurrences in arithmetic or other non-word contexts are left as they were.
- PowerShell `run:` steps get no change.
