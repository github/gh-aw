# Share Bash text interpretation between the compiler and CLI

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-21
- **PR:** [#90948](https://github.com/github/gh-aw/pull/90948)
- **Issue:** [#90946](https://github.com/github/gh-aw/issues/90946)

## Context

The compiler and the CLI both need to know where executable Bash text, comments, and quoted heredoc bodies begin and end. Before this PR, the heredoc and comment logic lived in `pkg/workflow` (`template_injection_utils.go`), and the CLI reached it through `workflow.TransformExecutableShellContent` in `pkg/cli/codemod_steps_run_secrets_env.go`.

Two forces matter here:

- Boundary tests were only reachable by compiling a workflow. Issue #90946 requires that expression positions and shell boundaries be verifiable without compiling one.
- The two callers apply different policy. The CLI must leave comments and quoted bodies alone. The compiler must still check Actions expressions inside comments and expanding heredocs, because Actions expands them before Bash runs. If a boundary is uncertain, neither caller may rewrite the script.

## Decision

Add a `pkg/workflow/shelltext` package that owns only the interpretation of Bash text containing Actions expressions:

- `Expressions` extracts expression spans, including incomplete trailing wrappers so validation can reject them.
- `QuotedHeredocs`, `WithoutQuotedHeredocs`, `TransformOutsideQuoted`, `ExpansionContent`, and `UsesCodeEvaluation` expose boundary results to the compiler.
- `TransformExecutable` gives the CLI a rewrite boundary. It returns the original script and a value-free error when boundaries cannot be proven.

Callers keep their own policy. Workflow settings, allowlists, environment variable names, step generation, and rewrite decisions stay outside the package. The compiler keeps `TransformExecutableShellContent` as a deprecated wrapper for existing callers. The heredoc and delimiter-semantics tests move into `shelltext_test.go` so they run without compiling a workflow.

## Alternatives Considered

- **Keep the logic in `pkg/workflow` and keep the CLI calling it.** Rejected: boundary behavior is still testable only through the workflow package, which is the problem issue #90946 asks to remove.
- **Duplicate the heredoc and comment logic in the CLI.** Rejected: the two copies can drift, and the compiler and CLI could then disagree about where a quoted body ends.
- **Put policy-aware transforms in the shared package.** Rejected: the CLI and compiler apply different rules to comments and expanding bodies, so a shared policy layer would couple them.

## Consequences

**Positive**

- Expression positions and shell boundaries are testable without compiling a workflow, including checks against Bash behavior for delimiter edge cases.
- The CLI and compiler use one boundary implementation, so they agree on where heredocs and comments begin and end.
- Uncertain boundaries fail closed in both callers: the CLI leaves the script unchanged and the compiler still rejects unsafe expressions.

**Negative**

- The package adds a new API surface and a dependency on the expression, Actions-language, and grader-shell helpers, which must be kept in sync.
- The deprecated `TransformExecutableShellContent` wrapper must be maintained until its callers migrate.
- Contributors must understand two policies (CLI leaves comments alone, compiler scans them) even though both now share one interpreter.
