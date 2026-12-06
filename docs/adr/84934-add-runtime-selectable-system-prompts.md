# ADR-84934: Add Runtime-Selectable System Prompts

**Date:** 2026-12-06\
**Status:** Accepted\
**Pull Request:** [#84934](https://github.com/github/gh-aw/pull/84934)

## Context

The legacy eager path puts all applicable AW operational guidance in the system prompt, even when the task needs only a subset. Deferring that detail may reduce initial context, but it must not defer the cross-prompt injection attack (XPIA) trust boundary or make AW-owned skill registration depend on files the agent can modify. An experiment also needs to compare modes across runs without changing the compiled workflow or migrating workflows that did not opt in.

## Decision

Add [`features.system-prompt`](../src/content/docs/reference/feature-flags.md#system-prompt-mode-featuressystem-prompt) with `eager` and experimental `lazy` modes. Omission retains the legacy eager assembly and leaves existing lock files unchanged. Explicit `eager` and `lazy` use the same JavaScript renderer and packaged Markdown bodies, so the experiment varies when guidance is presented rather than maintaining two sets of instructions.

- Accept a literal mode or a whole GitHub Actions expression, such as `${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}`. Invalid literals fail compilation; an invalid resolved value fails setup rather than falling back silently. The compiler passes a base64-encoded JSON projection of workflow capabilities, not the full execution or credential configuration. The renderer reads explicit runtime inputs and templates under `actions/setup/md/`.
- Keep the XPIA boundary in the lazy system message. Include validated GitHub run and triggering-item identifiers where applicable, plus the configured read and safe-output transports and first-action cues. Register detailed guidance as native skills rather than making the agent read a skill to discover which operation or target applies.
- Admit lazy only for the pinned, managed bare Pi CLI under standard Docker AWF isolation with XPIA enabled. Custom setup, engine extensions, and custom mounts are unsupported. The exact reviewed PR-diff prefetch step may run before protected installation; any change to the step requires renewed review. Setup rejects an unsupported `lazy` mode rather than weakening isolation.
- Pass the SHA-256 manifest digest separately as an activation job output. Trusted setup verifies the prompt and skill bundle and moves it outside the checkout and writable staging. Before launching Pi with explicit `--skill` paths and ambient discovery disabled, the runtime checks the read-only mount and rejects writable aliases or ancestors, then verifies the bundle. Cleanup checks its integrity and inventory again.
- Keep workflow inline skills, including imported inline skills, and individually SHA-pinned skill packages in a separate read-only directory with names outside the reserved `aw-` namespace. Managed inline sub-agents inherit the lazy system prompt and both explicit skill lists without enabling ambient discovery. Eager rollback retains the same workflow skill registrations for workflows that declare pinned packages.

## Alternatives Considered

1. **Keep eager as the only mode.** This has the fewest runtime dependencies and avoids missed skill reads. Keep it as the default, but not the only mode: it cannot test whether task-specific loading offsets the cost of guidance most tasks never use.
2. **Select the mode at compile time only.** Literals make behavior visible in the lock file and eliminate mode-resolution failures at runtime. They require editing and recompiling to change cohorts. Runtime expressions keep the workflow revision fixed for a comparison; the lock records the expression, and setup validates the selected value.
3. **Use ambient Pi skill discovery from the workspace.** This avoids a separate verified handoff but lets checkout or agent-writable files influence discovery. Explicit paths to the verified bundle keep registration independent of those files.

## Consequences

The trusted activation output supplies `workflow.info.data.systemPromptMode` in the Unified Agentic Session (UAS), and the skill inventory records generated identities and digests. These support cohort comparisons and inspection of the registered bundle. Opt-in renderer debug diagnostics expose the mode, aggregate counts and fixed failure categories, not prompt text, runtime values, configured names, paths or fingerprints.

Lazy adds reliance on correct routing and skill reads, restricts eligible configurations, and adds a verified handoff to maintain. The legacy path and opted-in renderer still coexist; default-path migration and full eager parity are not part of this decision. Protected storage controls the source files, not what the agent can transcribe from readable content.

### Evidence and limits

At `2d69e06ae39`, seven offline fixtures estimate 18,832 eager versus 2,592 lazy tokens in aggregate (86.2% less initial AW context). The estimate uses four characters per token and a skill-discovery proxy, not actual Pi serialization or provider counts. It excludes user content, tool schemas and engine defaults. Loading XPIA alone brings the minimal lazy fixture to an estimated 860 tokens, above its 829-token eager baseline.

The four-pair Haiku 5.5 trial at `8cffbaa26c0` scored 16/16 eager and 13/16 lazy; lazy used 10% more whole-session app input and was slower in each pair. A two-task follow-up at `2b17283237f` scored 7/8 for adapted lazy and original eager, versus 6/8 for original lazy. The [later five-model simulations](../src/content/docs/reference/feature-flags.md#local-evaluation) used 21 matched task pairs per model at `dc5c9f12b39`. They are historical snapshots with simulated skill reads, not measurements of the current prompts or live Pi/AWF delivery. The follow-up routing changes at `7c05711a3ed` were not rerun with models.

Acceptance applies to the opt-in experiment only. It does not establish live AWF mount isolation, native Pi skill discovery, production CAO ingestion, reliability, security outcomes or total-session savings. Broader adoption needs measurements on matched deployed cohorts, including skill discovery, XPIA behavior, task and safe-output correctness, provider token use, cost and latency.
