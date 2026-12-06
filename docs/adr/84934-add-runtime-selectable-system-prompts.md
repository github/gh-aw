# ADR-84934: Add Runtime-Selectable System Prompts

**Date:** 2026-12-06\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84934](https://github.com/github/gh-aw/pull/84934)

## Context

Workflows currently assemble the full AW operational guidance into the system prompt through the existing eager path in `actions/setup/js/create_prompt.cjs`. The PR's fixtures estimate eager system prompts at 829 tokens for a minimal configuration and 4,685 tokens for a feature-rich one (four characters per token; estimates, not provider measurements).

The PR proposes a lazy variant. It keeps a compact routing table and the XPIA trust boundary in the system prompt and moves detailed guidance into native skills.

Forces:

- Lazy mode is estimated to cut initial AW instructional context by 80.9% to 93.0%. The estimate excludes tool schemas and engine defaults.
- The XPIA trust boundary must stay in the system message, not in a skill.
- Skill content must not be writable by the agent or injectable through the checkout. Generated bundles need digest verification.
- Workflows that omit the feature must keep the legacy eager path and unchanged `.lock.yml` files.
- Experiments need to switch modes across runs without recompiling each workflow.
- The PR's own evaluation is mixed. Across four paired Claude Haiku 5.5 tasks, eager scored 16/16 and lazy 13/16. Whole-session app input was 10% higher with lazy, and lazy was slower in every pair.

## Decision

Add a `features.system-prompt` setting with values `eager` (default) and `lazy` (experimental).

- The value may be a whole GitHub Actions expression, such as `${{ vars.AW_SYSTEM_PROMPT_MODE || 'eager' }}`, so the mode resolves at run time. Literal values are validated at compile time. An expression that resolves to anything other than `eager` or `lazy` fails setup.
- Lazy mode is supported only for managed bare Pi with the standard Docker AWF sandbox and XPIA enabled. Custom setup, engine extensions, skill or agent imports, and custom mounts are rejected at setup rather than run with unverified isolation.
- The compiler passes a projection of workflow capabilities (`GH_AW_SYSTEM_PROMPT_FEATURES`, base64 JSON), not full execution or credential configuration. The renderer selects packaged `actions/setup/md/aw-*.md` templates and reads only explicit environment variables.
- In lazy mode, the system prompt holds the XPIA boundary, validated GitHub target identifiers, the configured read and write transports, and the routing table. Detailed instructions are staged as native skills.
- Activation passes the SHA-256 manifest digest as a separate job output. Setup verifies the bundle, moves it outside the checkout and agent-writable staging, rejects writable or aliased mounts, and passes explicit `--skill` paths with ambient discovery disabled.
- The resolved mode is recorded in Unified Agentic Session metadata (`systemPromptMode`) so cohorts can be compared.

## Alternatives Considered

1. **Keep eager as the only mode.** Every workflow keeps the full guidance in the system prompt. Rejected because reducing initial context is the PR's stated driver. Eager remains the default, so workflows that omit the feature are unaffected.
2. **Literal compile-time mode only.** The mode would be fixed in the workflow source, requiring an edit and recompile for each change of mode. Rejected because the expression form lets one compiled workflow run in either mode for A/B comparison. The cost is that the lock file contains the expression rather than a fixed mode.
3. **Ambient Pi skill discovery from workspace directories.** Pi would discover AW guidance from a skills directory in the workspace. Rejected because the agent can write to the workspace, and the PR states that model-writable registration data must not be read for AW-owned skills. The chosen design uses a digest-verified bundle outside the checkout with explicit skill paths.

## Consequences

Positive:

- Lazy mode is estimated to reduce initial AW instructional context by 80.9% to 93.0%. One simulated run measured 65% less after reported reads. These are estimates, not provider token measurements.
- Workflows that omit `features.system-prompt` keep the eager path and unchanged `.lock.yml` files.
- The XPIA boundary stays in the system message. The bundle is digest-verified, its skill digests are recorded in the skill inventory, and trusted cleanup verifies it after execution.
- Experimental cohorts can be separated in Unified Agentic Session data by `systemPromptMode`.

Negative:

- Lazy mode is experimental and performed worse in the PR's own evaluation: 13/16 against 16/16, 10% higher whole-session app input, and slower in every pair. Native Pi skill discovery and live AWF mounts have not been verified.
- Support is narrow. Only the pinned bare Pi engine with the standard Docker AWF sandbox qualifies, and many other configurations fail at setup.
- The eager renderer and the new renderer must stay in sync, and the new compiler, setup, and inventory code adds maintenance. Default-path migration and full eager prompt parity are incomplete.
- The generated skill source sits outside Git and artifact collection roots. The agent can still transcribe content it can read, so this does not prevent copying guidance text.
