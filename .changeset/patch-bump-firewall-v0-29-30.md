---
"gh-aw": patch
---

Bump the default `gh-aw-firewall` from `v0.29.29` to `v0.29.30`. Provider-hosted web access is disabled by default. To enable it for Claude or Codex, set `network.hosted-web` with an explicit `allowed` or `blocked` list and recompile. `network.allowed` alone does not enable hosted web.
