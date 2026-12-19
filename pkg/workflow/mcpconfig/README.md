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
