---
"gh-aw": major
---

Install TypeScript `6.0.3` and TypeScript Language Server `6.1.0` from a bundled npm lockfile.

**Breaking change:** The built-in TypeScript server's `version` field under `tools.lsp.servers.typescript` accepts only the bundled language server version (`6.1.0`). Select `typescript` in `tools.lsp.languages` to use the defaults, or set `tools.lsp.pins.typescript` to override only the language server release by digest. To keep the former TypeScript `5.8.3` and server `4.3.3`, declare a custom entry under `tools.lsp.servers` using a key not used by a built-in server. Install the packages from a checked-in npm project with `npm ci` in `pre-agent-steps`, and point `command` to the installed executable using a workspace-relative path.
