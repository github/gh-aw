# ADR-89179: Make Idle Work-Queue Ticks Explicit

**Date**: 2026-12-15
**Status**: Draft
**Deciders**: Not recorded in PR evidence (PR author: lpcox; pending maintainer review)
**Linked issue**: [#89175](https://github.com/github/gh-aw/issues/89175)

---

### Context

Event-driven controllers use `tools.work-queue` dispatchers, often woken by `on.workflow_run` after a worker or verifier finishes. Some ticks legitimately have no new Work, for example a terminal tick that reconciles a completed Verifier and marks a campaign terminal.

Before this change, the controls step failed any dispatcher that staged no control intents (`Work queue dispatcher produced no control intents`). Authors had to stage a placeholder `work_queue_dispatch_next` to finish cleanly, and that placeholder can launch Work that is not wanted. A denied or unstaged tool produced the same failure, so the step could not tell an intentional idle tick from a broken one.

Three related gaps were observed in the same campaign (issue #89175):

- `work_queue_submit` advertised Work nodes as an opaque object. A rejected node reported only "missing or unknown fields" and did not name the fields.
- A dispatcher that uses the default `GITHUB_TOKEN` to dispatch workers can have downstream `workflow_run` events suppressed by GitHub Actions. Nothing at compile time reported this.
- `github.event.workflow_run.name` was not in the expression allowlist, although `id` and `conclusion` were. A controller watching several workflows could not tell which one completed.

The existing [work-queue protocol ADR](work-queue-protocol-upgrades.md) governs the ledger commit format. It does not cover dispatcher tick completion.

### Decision

1. **Explicit idle completion.** Add a dispatcher-only `work_queue_idle({})` tool. It stages one `idle` control intent with empty parameters. A valid idle tick must be the only intent, with no errors and no Claim handle. It produces no receipts, ledger writes, worker launches, or dispatch budget use. Idle markers from workers, idle markers mixed with other intents, and idle markers with non-empty parameters are blocked as `work_queue_intent_invalid`. The zero-intent failure is kept, so a denied or unstaged tool still fails the tick.
2. **Advertised Work schema.** `work_queue_submit` publishes the supported v6 Work node properties in its `inputSchema`. Validation errors name missing and unknown fields and list the allowed keys. They do not echo field values.
3. **Compile-time token warning.** When `on.workflow_run` triggers `safe-outputs.dispatch-workflow` with the default `GITHUB_TOKEN`, the compiler emits a warning, not an error. The warning recommends `github-app` or a personal access token in `github-token`. It is skipped when a GitHub App or a non-Actions token is configured, globally or on the handler, and when the dispatch handler is staged.
4. **Expression allowlist.** Allow `github.event.workflow_run.name`.

### Alternatives Considered

1. **Treat `safeoutputs.noop` as the idle signal.** The issue lists this as an option. This PR uses a dedicated intent instead. The PR does not state why. The diff suggests the reason: a dedicated marker lets the controls step tell a deliberate idle tick from a denied or unstaged tool, which the zero-intent failure still catches.
2. **Keep the zero-intent failure and require a placeholder `work_queue_dispatch_next`.** Rejected by the issue, because a terminal tick should not need an intent that can launch Work.
3. **Accept zero intents as success.** Not chosen. A denied or unstaged tool would look like a deliberate idle tick. The PR keeps the test `fails a dispatcher that staged no control intents`.
4. **Make the `workflow_run` token case a compile error.** Not chosen. The issue asks for a warning, and the PR implements one that increments the warning count. The PR does not show evidence for blocking compilation.

### Consequences

**Positive**

- Terminal and idle controller ticks finish cleanly, without placeholder intents, worker launches, or dispatch budget use.
- Agents see the Work node shape before they submit, and a rejected node names the fields to fix.
- Authors learn about `GITHUB_TOKEN` event suppression at compile time instead of during a live campaign.

**Negative**

- The v6 intent vocabulary gains a third kind, `idle`. Any consumer that switches on intent kind must handle it. This PR changes only `work_queue_intents.cjs` and `work_queue_dispatch.cjs` on that path.
- Dispatchers gain a fourth agent tool. The manifest, the compiled dispatcher lock files, and the docs must change together. This PR updates six dispatcher lock files.
- The token check is a heuristic. It warns only for the default token and cannot detect other causes of suppressed events. Because it is a warning, it can be ignored.
- Agents now see stricter advertised constraints earlier, such as priority 1 to 5, identifiers up to 256 characters, and a `depends_on` item limit.

**Neutral**

- The ledger format and the intent version (6) are unchanged.
- Reference and specification docs (`docs/src/content/docs/reference/work-queue.md`, `docs/src/content/docs/specs/work-queue-specification.md`) describe the new tool and the idle rule.
