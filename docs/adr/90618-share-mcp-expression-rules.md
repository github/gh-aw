# Share MCP expression rules between validation and gateway preparation

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90618](https://github.com/github/gh-aw/pull/90618)
- **Issue:** [#90607](https://github.com/github/gh-aw/issues/90607)

## Context

Authored MCP server fields (`url`, `args`, `entrypointArgs`, `mounts`, `headers`, `env`, `auth`, `ca-cert-file`, and others) can contain three kinds of text:

- GitHub Actions expressions (`${{ ... }}`) that the runner resolves.
- Shell-style references (`$VAR`, `${VAR}`, and escaped `\${VAR}`) that are resolved at runtime or deferred to the gateway.
- Literal shell computations such as `$(...)` or backticks, which must stay literal.

Before this change, the interpretation rules were split across `pkg/workflow/mcp_expression_diagnostics.go`, `pkg/workflow/mcp_expression_transport.go`, and the expression helpers in `pkg/workflow/secret_extraction.go`. Compile-time validation and gateway preparation had to agree on these rules, but the only practical way to check agreement was to compile a workflow.

Forces:

- A header or environment value can refer to a secret without writing its value into the workflow.
- A value that mixes a runner expression with a gateway-only reference must fail, naming the affected field.
- Issue #90607 asks for package-level tests and identical references, warning text, warning order, and errors from both paths.
- Non-goals from the issue: do not change the expression language, evaluate secrets, move shell rendering, or change the gateway protocol.

The earlier ADR for [#90584](docs/adr/90584-separate-custom-mcp-declarations-from-connections.md) already placed connection decoding in `pkg/workflow/mcpconfig`.

## Decision

Make `pkg/workflow/mcpconfig` the single owner of MCP expression interpretation:

- `ExpressionDiagnostics(configPath, config)` reports unsupported expressions and runner/gateway mixes by field path, and returns shell-computation warnings.
- `ReplaceExpressions`, `NormalizeShellReferences`, `ShellReferences`, `CertificatePath`, and `ReplaceTemplateExpressionsWithEnvVars` implement the substitution used by gateway preparation.
- `ExpressionBindings` and `ExpressionEnvPrefix` map runner variable names (`GH_AW_MCP_EXPR_<SHA256>`) to Actions expressions, not to values.

Generic Actions-expression helpers (visiting expression spans, extracting `secrets.*` and `env.*` references, and replacing them with shell prefixes) move to `pkg/workflow/conditions/value_expressions.go`. `pkg/workflow/secret_extraction.go` delegates to them.

Compiler call sites (`mcp_config_custom.go`, `mcp_config_validation.go`, `mcp_environment.go`, `mcp_renderer_github.go`, `mcp_setup_gateway.go`) call the shared functions. The expression-rule tests move to `pkg/workflow/mcpconfig/expressions_test.go`, with their expected results unchanged in the diff.

Field exceptions are preserved: `headers` and `env` keep legacy `${{ secrets.* }}` handling, `ca-cert-file` maps only the workspace and runner temporary directories, and shell computations stay literal with a setup-step warning.

## Alternatives Considered

1. **Keep the rules in `pkg/workflow` and test them through compilation.** Rejected. This is the current behavior the issue describes. It keeps tests dependent on the compiler and leaves gateway preparation free to diverge.
2. **Duplicate the rules in a gateway-side package.** Rejected. Two copies of the same grammar drift, and warning order or error text can change silently.
3. **Move all MCP rules into `pkg/workflow/conditions`.** Rejected. `conditions` holds general expression helpers. Transport placeholders, certificate paths, and runner-binding names are MCP concerns and belong with `mcpconfig`. Only the generic visitors moved to `conditions`.

## Consequences

Positive:

- Expression rules can be tested in `mcpconfig` without compiling a workflow.
- Validation and gateway preparation use one function set, so warnings and errors name the same `mcp-servers.<name>.<field>` paths.
- The `pkg/workflow` MCP files and `secret_extraction.go` contain fewer duplicated expression helpers.

Negative:

- `mcpconfig` exports more names (`ExpressionDiagnostics`, `ReplaceExpressions`, `NormalizeShellReferences`, `ShellReferences`, `CertificatePath`, `ExpressionBindings`, `ExpressionEnvPrefix`, `ReplaceTemplateExpressionsWithEnvVars`). Changing any of them is a cross-package API change.
- The rules are split between `conditions` (generic expression helpers) and `mcpconfig` (MCP transport rules). Contributors must know which package owns a given rule.
- Thin wrappers remain in `pkg/workflow/secret_extraction.go` for existing callers, so the same behavior has two names until those callers migrate.
- The issue asks for the contributor guide to document the boundary. The PR file list does not include a contributor-guide file; the boundary is documented in `pkg/workflow/mcpconfig/README.md`. A follow-up is needed if the guide must also change.
