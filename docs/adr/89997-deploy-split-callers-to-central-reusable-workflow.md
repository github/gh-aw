# Deploy split callers to a central reusable workflow

- **Status:** Draft
- **Deciders:** pelikhan (PR author)
- **Date:** 2026-12-18
- **PR:** [#89997](https://github.com/github/gh-aw/pull/89997)
- **Issue:** None linked

## Context

Each consumer repository currently receives a complete compiled agentic workflow lock. Compiler, prompt, tool, engine, and safe-output changes therefore reach a consumer only through a pull request to that consumer. A fleet of N repositories needs N consumer PRs for each shared change. Every consumer also carries implementation jobs, scripts, and the central manifest, which makes locks large and hard to review at scale.

The replacement must keep the consumer's own GitHub events as the trigger, because a synthetic re-dispatch would change `github.event` and the trust boundary for events such as issue comments. Consumers grant permissions and forward secrets to the workflow, so any mutable central reference runs with consumer-granted authority. Deployment must also preserve unchanged caller bytes and fail closed when a central change is incompatible with an existing caller.

## Decision

Compile a central reusable lock with `gh aw compile --split`. It contains the full event-aware job graph (access, activation, sandbox, firewall, prompts, engines, tools, threat detection, safe outputs, and conclusion) with imports inlined. Publish it on a protected channel.

Deploy a caller lock per consumer with `gh aw deploy --split`. The caller contains only:

- the workflow name, trigger configuration, concurrency, and run-name for the selected events,
- explicit permission grants and secret forwarding by name,
- the `split_format_version` and `split_signature` inputs and metadata,
- one call to the published lock.

The contract is identified by `split_signature`, a SHA-256 digest of a closed canonical record. The record covers call inputs and secrets, allowed events, dispatch keys, permissions, and the protocol identifier. Compiler version, prompts, comments, and action pins are excluded, so compatible central changes need no consumer PR. The published lock's first activation gate compares both identifiers byte-for-byte and checks the event against the allowed set. On mismatch it fails closed with `SPLIT_CONTRACT_INCOMPATIBLE` before any implementation job runs. Trigger changes and breaking contract changes require redeploying callers.

Version 1 rejects nonportable configurations: local actions, runtime source imports, custom jobs or steps, MCP scripts, nested workflow calls, separate routers, dynamic secret or network inputs, and trial mode.

Deployment compares caller YAML semantically and preserves unchanged bytes. It checks open deployment PRs before opening a new one. Runs and unified sessions record execution evidence (caller ref, `job.workflow_ref`, `job.workflow_sha`, split identifiers, and callee compiler version) rather than resolving a moving ref later.

## Alternatives Considered

1. **Full compiled lock per consumer (status quo).** Each consumer keeps the complete lock and receives every change by PR. Provenance is simple per repository, but a shared change costs one PR per consumer (100 PRs for a 100-repository fleet), and each consumer carries implementation code it does not own.
2. **Caller pinned to an immutable commit SHA.** This gives the strongest provenance: executing code cannot change without consumer action, and rollback is explicit. Every implementation update then needs a consumer PR, which reintroduces the N-PR cost. The specification also forbids silently replacing pins.
3. **Central router that re-dispatches work.** A single central workflow could receive events and start consumer work through `workflow_dispatch` or a separate command router. This keeps logic in one place, but the work no longer runs on the original GitHub event, which changes `github.event` and the trust boundary. Version 1 rejects separate routers and synthetic dispatch.

## Consequences

**Positive**

- Shared central changes reach consumers without consumer PRs. The PR's 100-repository simulation counted 100 initial caller PRs, zero for compatible central or comment changes, one for a single target trigger change, and 100 for a shared breaking change.
- Caller locks are small, stable, and easy to review. Source-less callers are protected from purge.
- Runs record the executing callee's identity and contract (signature, format version, compiler version), so audit does not depend on resolving a moving ref later.

**Negative**

- A mutable ref (branch, tag, or release channel) lets central maintainers change code that receives consumer-granted permissions and secrets. Protected channels, reviewed promotion, and a retained rollback SHA are required operational controls, and the CLI cannot enforce them.
- The signature gate replaces the consumer-side Markdown freshness check. The identifiers are public and do not authenticate callers, so actor authorization and fork protection remain the callee's responsibility.
- Version 1 rejects many configurations, which limits the workflows that can be split.
- A PAT cannot override Actions sharing or target policies. The CLI can reject known denials, but operators must verify any relationships or allowlists it cannot establish.
- The versioned canonicalization protocol must stay stable and needs conformance tests.
- Consumers must configure forwarded secrets themselves.
- Cross-repository deployment has opened a [caller PR](https://github.com/githubnext/gh-aw-test/pull/37329), but that does not establish successful execution. The 100-repository results are simulated.
