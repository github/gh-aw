---
"gh-aw": patch
---

Update the default firewall to v0.30.0 and MCP gateway to v0.6.0. The firewall now disables provider-hosted web access by default. To enable it for Claude or Codex, configure `network.hosted-web` and recompile. `network.allowed` alone does not grant hosted web access.
