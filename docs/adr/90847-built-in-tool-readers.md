# Read individual built-in tool settings outside the compiler

Status: Proposed

## Context

Engines, manifests and setup steps sometimes inspect just one tool. Depending on
the full compiler or the safe-output handler catalog for this makes it hard to
verify that a single declaration means the same thing in every path.

## Decision

Use `pkg/workflow/toolconfig` for GitHub, Bash and Playwright declarations,
returning the existing `model` types. Share permissive list decoding through
`slicedecode`, leaving scalar shorthand to the fields that support it. Use
`githubapp` for app settings and the model's MCP detection for name collisions.

## Alternatives Considered

- **Keep the readers in `pkg/workflow` and export them.** The previous code lived in
  `tools_parser.go` (`parseGitHubTool`, `parseBashTool`, `parsePlaywrightTool`) and
  decoded lists through `safeoutputs`. Exporting them keeps single-tool reads tied to
  the compiler and the safe-output catalog, which issue #90847 asks to avoid.
- **Move defaults, import ordering and installation into the new package.** Those
  steps need compiler context and engine or install behavior, which issue #90847 lists
  as non-goals.
- **Let each caller parse its own declaration.** The diff points `claude_tools.go`,
  `copilot_engine_tools.go`, `mcp_manifest.go`, `mcp_setup_generator.go` and
  `mcp_github_config.go` at one shared reader, so callers cannot disagree about the
  same setting.

## Consequences

Readers can be tested without compiler initialization. For example, a custom
server called `playwright` does not select the built-in browser installer.
The compiler still owns import ordering, defaults, validation context and
installation. Toolset permission data stays in place.
