# Custom MCP server settings

Keep both readers here so contributors can test server settings without importing
the workflow compiler. They serve different consumers:

- Use `ReadDeclaration` for discovery and inspection, or `DecodeInventory` for
  a resolved server map. Preserve extensions and authored commands, even for
  servers named after built-in tools. A URL alone leaves the declared type unset.
- Use `DecodeConnection` for startup, environment preparation and runtime checks.
  It checks supported properties, infers HTTP from a URL and turns `npx` into a
  container entrypoint with the original arguments. Never write this result back
  into the declaration.

The compiler still owns import precedence, grants, image pinning and rendering.

## Expression handling

Run `ExpressionDiagnostics` on authored fields before transforming the connection.
It uses the same replacements as gateway preparation. Headers and environment
values can keep named references, while certificate paths recognize only the
workspace and runner temporary directory. Shell computations stay literal.

`ExpressionBindings` maps runner variable names to Actions expressions, not
their values. The compiler writes the bindings and renders the configuration.
At startup, runner references are substituted after JSON parsing. Escaped
gateway references stay deferred and cannot share a value with runner bindings.
