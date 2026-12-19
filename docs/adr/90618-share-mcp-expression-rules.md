# Share MCP expression rules between validation and gateway preparation

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90618](https://github.com/github/gh-aw/pull/90618)
- **Issue:** [#90607](https://github.com/github/gh-aw/issues/90607)

## Context

Authored MCP server fields (`url`, `args`, `entrypointArgs`, `mounts`, `headers`, `env`, `auth`, `ca-cert-file`, and others) can contain three kinds of text:

- GitHub Actions expressions (`${{ ... }}`) that the runner resolves.
- Shell-style references (`$VAR`, `${VAR}`, and escaped `\${VAR}`) that are resolved at runtime or deferred to the gateway.
- Literal shell computations such as `$(...)` or backticks, which must stay literal.

Before this change, testing the interpretation rules required importing the workflow compiler, even when the test only examined a single field.

Forces:

- A header or environment value can refer to a secret without writing its value into the workflow.
- A value that mixes a runner expression with a gateway-only reference must fail, naming the affected field.
- Issue #90607 asks for package-level tests and identical references, warning text, warning order, and errors from both paths.
- Non-goals from the issue: do not change the expression language, evaluate secrets, move shell rendering, or change the gateway protocol.

The earlier ADR for [#90584](./90584-separate-custom-mcp-declarations-from-connections.md) already placed connection decoding in `pkg/workflow/mcpconfig`.

## Decision

Make `pkg/workflow/mcpconfig` the single owner of MCP expression interpretation:

- `ExpressionDiagnostics(configPath, config)` reports unsupported expressions and runner/gateway mixes by field path, and returns shell-computation warnings.
- `ReplaceExpressions`, `NormalizeShellReferences`, `ShellReferences`, `CertificatePath`, and `ReplaceTemplateExpressionsWithEnvVars` implement the substitution used by gateway preparation.
- `ExpressionBindings` and `ExpressionEnvPrefix` map runner variable names (`GH_AW_MCP_EXPR_<SHA256>`) to Actions expressions, not to values.

Generic Actions-expression helpers (visiting expression spans, extracting `secrets.*` and `env.*` references, and replacing them with shell prefixes) move to `pkg/workflow/conditions/value_expressions.go`. `pkg/workflow/secret_extraction.go` delegates to them.

The compiler still renders shell and configuration text. At startup, runner values are substituted after JSON parsing. Gateway references remain deferred.

Field exceptions are preserved: `headers` and `env` keep legacy `${{ secrets.* }}` handling, `ca-cert-file` maps only the workspace and runner temporary directories, and shell computations stay literal with a setup-step warning.

## Alternatives Considered

1. **Keep the rules in `pkg/workflow`.** Rejected. This keeps tests dependent on the compiler.
2. **Duplicate the rules in a gateway-side package.** Rejected. Two copies of the same grammar drift, and warning order or error text can change silently.
3. **Move all MCP rules into `pkg/workflow/conditions`.** Rejected. Transport placeholders, certificate paths, and runner-binding names are MCP concerns, not general expression rules.

## Consequences

Contributors can test references, binding names and diagnostic order without importing the compiler. The tradeoff is a larger cross-package API. Existing public workflow helpers delegate to the shared implementation for compatibility.

Reviewed by the PR author.
