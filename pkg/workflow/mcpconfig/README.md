# Custom MCP server settings

Keep both readers here so contributors can test server settings without importing
the workflow compiler, assembled model or workflow features. They serve different consumers:

- Use `ReadDeclaration` for discovery and inspection, or `DecodeInventory` for
  a resolved server map. Preserve extensions and authored commands, even for
  servers named after built-in tools. A URL alone leaves the declared type unset.
- Use `DecodeConnection` for startup, environment preparation and runtime checks.
  It checks supported properties, infers HTTP from a URL and turns `npx` into a
  container entrypoint with the original arguments. Never write this result back
  into the declaration.

`model.MCPServerConfig` and `workflow.MCPServerConfig` remain aliases, so callers
need no conversions. Go reflection now reports `types.MCPServerConfig` from
`github.com/github/gh-aw/pkg/types` instead of `model.MCPServerConfig` from
`github.com/github/gh-aw/pkg/workflow/model`.

## Validation

Use `ValidateServerNames` on merged keys before extracting tool timeouts.
Call `ValidateServer` on each custom server's authored settings, not the
normalized connection. It checks properties and connection requirements
(including mounts) before schema validation, then returns expression warnings.
This keeps a misplaced HTTP mount from becoming a generic schema error.

The compiler owns import precedence, built-in tool checks, counted warnings,
network policy, engine and gateway compatibility, grants, image pinning and
rendering. Built-ins only pass their argument and mount fields to expression
diagnostics.

## Expression handling

Run `ExpressionDiagnostics` on authored fields before transforming the connection.
It uses the same replacements as gateway preparation. Headers and environment
values can keep named references, while certificate paths recognize only the
workspace and runner temporary directory. Shell computations stay literal.

`ExpressionBindings` maps runner variable names to Actions expressions, not
their values. The compiler writes the bindings and renders the configuration.
At startup, runner references are substituted after JSON parsing. Escaped
gateway references stay deferred and cannot share a value with runner bindings.

`ReplaceExpressions` returns transformed text and its bindings, using
`ExpressionEnvPrefix` for generated names. `ReplaceTemplateExpressionsWithEnvVars`
provides legacy substitutions. `ShellReferences` finds shell references,
`NormalizeShellReferences` prepares them for transport, and `CertificatePath`
replaces supported workspace and runner-temp expressions.

`MapToolConfig` provides typed accessors for declaration fields;
`WellKnownContainer` describes an image and entrypoint for a known command.
`ValidationError` identifies an invalid authored field.
