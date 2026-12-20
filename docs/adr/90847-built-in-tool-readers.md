# Read individual built-in tool settings outside the compiler

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-20
- **PR:** [#90849](https://github.com/github/gh-aw/pull/90849)
- **Issue:** [#90847](https://github.com/github/gh-aw/issues/90847)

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
- **Let each caller parse its own declaration.** Separate readers could disagree
  about shorthand, command restrictions or custom servers.

## Consequences

Readers can be tested without compiler initialization. For example, a custom
server called `playwright` does not select the built-in browser installer.
The compiler still owns import ordering, defaults, validation context and
installation. Toolset permission data stays in place.

Alternatives added by the Design Decision Gate and reviewed by the PR author.
