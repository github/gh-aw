---
"gh-aw": patch
---

Bump the default `gh-aw-firewall` version from `v0.29.28` to `v0.29.29`. Primary agents and enclaves must now use matching runtimes. For HTTP server enclaves, set `server.runtime: docker` with a Docker primary or use `sandbox.agent.runtime: cloud-hypervisor` to run the primary and server in separate microVMs.
