# ADR-88726: Stage ARC/DinD Safe-Output Patches and Bundles on a Shared Runner Path

**Date:** 2026-12-14
**Status:** Accepted
**Deciders:** @rabeckett (PR author)
**PR:** [#88726](https://github.com/github/gh-aw/pull/88726)
**Related issue:** [#87286](https://github.com/github/gh-aw/issues/87286)

## Context

On `runner.topology: arc-dind`, the safe-outputs MCP container writes PR patches (`aw-*.patch`) and bundles (`aw-*.bundle`) to `/tmp/gh-aw`. The MCP gateway starts that container from gh-aw's compiled MCP config, and the mount `DefaultTmpGhAwMount` (`/tmp/gh-aw:/tmp/gh-aw:rw`) resolves on the Docker-in-Docker daemon, not on the runner. The runner's `/tmp/gh-aw` stays empty, so the Ingest step reports `has_patch=false`. Threat detection then does not see the patch, and `create_pull_request` fails with `No patch file found`.

Per #87286, the runner and the daemon share only `/home/runner/_work`. The AWF mount change referenced from #50217 covers agent-container mounts only, so it does not reach the safe-outputs container. Other topologies keep their existing mounts and are not affected by this decision.

## Decision

When the topology is `arc-dind` and safe outputs are configured:

1. Retain the safe-outputs `/tmp/gh-aw` mount and additionally bind `${RUNNER_TEMP}/gh-aw-safeoutputs-exchange` outside the consolidated `gh-aw` artifact upload tree. Direct generated PR transports and the safe-outputs server log to that exchange.
2. Add that exchange directory as a `rw` root in `MCP_GATEWAY_ALLOWED_MOUNT_ROOTS`, and create it with mode 700 during gateway bootstrap.
3. Before redaction and ingestion, copy PR patches, bundles and the server log into the runner's `/tmp/gh-aw` through `safe_copy.sh`. Accept only root-level transports and those under a valid claim directory. Skip symlinked sources and unrelated files. If a destination is refused, finish the remaining copies and attempt cleanup before reporting failure.
4. Keep the existing mounts for all other topologies.

Evidence: `pkg/workflow/mcp_renderer_builtin.go` (`safeOutputsMCPMounts`), `pkg/workflow/mcp_gateway_config.go` (`ensureDefaultMCPGatewayConfig`), `pkg/workflow/mcp_setup_gateway.go` (`writeGatewayBootstrap`), `pkg/workflow/arc_dind_artifacts.go` (`writeArcDindSafeOutputsHandoff`), and `pkg/workflow/compiler_yaml_ai_execution.go`. The regression test `pkg/workflow/arc_dind_safe_outputs_test.go` covers standard, patch, and bundle cases with separate shared and runner-private directories.

## Alternatives Considered

1. **Copy patches back from the daemon in a post-step.** This is the workaround in #87286. It runs `docker run` with a pinned helper image to read the daemon's `/tmp/gh-aw`, and it runs after Ingest, so `has_patch` stays `false` and the threat-detection path is not fixed. It was rejected because it depends on an extra container and an image digest, and it does not fix ingestion.

2. **Change only the AWF agent-container mounts.** This is the approach in gh-aw-firewall#6959, linked from #50217. The safe-outputs container is started by the MCP gateway from gh-aw's compiled MCP config, so this change does not reach it. It was rejected because it leaves the reported symptom in place.

## Consequences

**Positive**

- Patches and bundles written by the safe-outputs server reach the runner, so Ingest can set `has_patch=true` and `create_pull_request` and `push_to_pull_request_branch` can apply them.
- Unredacted transports stay outside the artifact upload tree until the handoff copies them into the normal redaction and ingestion path.
- Regression coverage checks the standard, patch, and bundle cases, including claim-scoped transports and symlink skipping.

**Negative**

- The gateway allowlist gains one additional `rw` mount root, but only for ARC/DinD workflows with safe outputs.
- Gateway mount policy is shared across backends, not restricted to safe outputs. Exchange cleanup can fail if daemon-created files have incompatible ownership.
- Correct behavior depends on `RUNNER_TEMP` being on the volume shared with the daemon (`/home/runner/_work`). The unit test uses one shared filesystem, so it does not exercise cross-container visibility. Live ARC validation is not shown in this PR.
- The agent job gains an extra always-run copy step, and ARC/DinD and other topologies now differ in their safe-outputs mount configuration.

Reviewed by the PR author.
