# ADR-86459: Support Routing Learning for the pi Engine

**Date**: 2026-12-09
**Status**: Draft (pending author review)
**Deciders**: rabeckett (PR author)
**Related**: [Issue #86438](https://github.com/github/gh-aw/issues/86438), [PR #86459](https://github.com/github/gh-aw/pull/86459), [ADR-85626](85626-simplify-adaptive-routing-history.md), [ADR-85798](85798-keep-routing-history-across-tier-and-learning-edits.md)

## Context

Routing learning (`model-routing.learning: observe` or `true`) records adaptive-routing history for a workflow. `routingLearningIneligibility` in `pkg/workflow/routing_learning.go` accepted only the Copilot, Claude, and Codex engines. As a result:

- Compiling a routed `pi` workflow with `model-routing.learning` set failed with an unsupported-engine error.
- Setting `model_routing.learning` in `.github/workflows/aw.json` silently skipped `pi` workflows.

Issue #86438 states that `pi` already supports task-level model routing through the AWF firewall, sub-agent model declarations, unified session logging, and evaluation judges. The engine restriction is the blocker.

Forces:

- History is partitioned by engine scope (for example `pi/cost/shared`), so pi evidence can use the existing history format without mixing with other engines.
- Live mode hands a host-only summary-file path to the AWF firewall. That path must not reach the sandboxed agent, and user `engine.env` or `sandbox.agent.env` entries must not shadow or duplicate it.
- Eligibility boundaries (non-routed workflows, non-GitHub providers, work-queue workers, reusable workflows, experiments, missing conclusion job) are not part of this change and must stay as they are.
- Older AWF firewall pins cannot run live learning. They downgrade to observe mode with the existing warning.

## Decision

Add `pi` to the engines eligible for routing learning and keep all other eligibility rules unchanged:

1. `routingLearningIneligibility` accepts `constants.PiEngine` with Copilot, Claude, and Codex. The unsupported-engine message and the `applyRoutingLearning` validation hint list Pi.
2. Pi history is recorded under the engine scope (for example `pi/cost/shared`) with the existing `v: 3` history state, `v: 2` firewall summary and selection receipt, and the existing `gh aw routing status` and `gh aw routing reset` commands. No new state format is added.
3. `buildPiExecutionEnv` uses the shared `applyEngineAndAgentEnv` helper instead of its inline engine and agent env merge. The trusted pre-run summary path is bound after that merge, so user entries (including case-insensitive variants) cannot shadow or duplicate it.
4. The compiled agent step runs `unset GH_AW_ROUTING_SUMMARY_FILE` right after `patch_awf_routing_summary.cjs` writes the host AWF config. This keeps `--env-all` from forwarding the host-only path into the sandbox guest.
5. Reference documentation (`adaptive-routing.md`) lists Pi with Copilot, Claude, and Codex.

## Alternatives Considered

1. **Keep rejecting `pi`.** Routed pi workflows could not learn, and the repository-wide default skipped them silently. Rejected because the routing, logging, and judge pieces this feature needs already exist for pi (issue #86438).
2. **Add a pi-specific history store or a new state version.** This would fully isolate pi evidence. Rejected because the existing engine scope already partitions history. A new store would duplicate the v3 state and the `gh aw routing` tooling with no clear gain.
3. **Leave the summary path in the sandboxed environment.** This avoids the unset step. Rejected because it exposes a host-only path to the agent guest and leaves the binding open to shadowing by user env entries.

## Consequences

Positive:

- Routed `pi` workflows can opt in to `model-routing.learning: observe` and `learning: true`. The repository-wide `model_routing.learning` setting includes them instead of skipping them silently.
- The history format, firewall summary, receipt format, and routing CLI are reused unchanged.
- The trusted summary path stays out of the sandboxed guest and is bound after user env entries are merged.
- Pi env assembly uses the same `applyEngineAndAgentEnv` helper as the Copilot, Claude, Codex, and other engines.

Negative:

- Live pi learning depends on the AWF firewall version. Older pins downgrade to observe mode.
- The unset must stay after the patch command in the same step. Moving it earlier would change what the patch step sees.
- The change adds a one-line `unset` to 26 compiled `.lock.yml` files, so the lock-file diff is large.
- `applyPlaywrightBrowserEnv` moved from the pi env builder into `applyEngineAndAgentEnv`, which runs after the earlier pi env steps. Overlapping keys could now resolve differently. The PR description does not mention this. The author should confirm the ordering is intended.
