# ADR-89342: Document external UAS producers and grade cache-inclusive input

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: pelikhan (PR author)

---

### Context

Recorders outside the gh-aw conclusion job can write Unified Agent Session (UAS) v1 files, but the specification did not say which provenance fields, usage records, and tool-call records the built-in graders require. The graders filter on `provenance.phase` and `provenance.component`, and `tool-result-coverage` needs a source `path`. Those requirements were only discoverable by reading the code.

Two token-based graders, `context-growth` and `working-set-rebuild-factor`, summed raw `inputTokens` and ignored `inputTokensIncludeCache` and the cache counters. Anthropic-style usage reports uncached input only. The linked issue [#89265](https://github.com/github/gh-aw/issues/89265) reports a typical request with 3 uncached input tokens, 25,589 cache reads, and 689 cache writes, so both grades tracked a handful of tokens per request instead of the context actually processed.

Sessions with no tool calls also scored `tool-success-rate` and `trajectory-efficiency` as perfect (`1`), even though neither ratio has a denominator.

### Decision

1. **External producer contract.** The UAS specification (Section 1.4) documents what a producer outside gh-aw must write: `session.format` header, `agent` component and phase on main-agent records, a relative source `path`, a dense zero-based `index`, `usage.report` with input, output, and duration, and paired `tool.execution_start` and `tool.execution_complete` records sharing a `toolCallId`. It also lists gh-aw-only records (`firewall.*`, `harness.*`, `routing.observation`, `session.collection`) that a producer must not infer. A validator-compatible fixture, `actions/setup/js/fixtures/uas-external-producer.jsonl`, is graded in tests.

2. **Cache-inclusive input.** Input accounting is computed by one rule in each implementation (JavaScript `input_token_accounting.cjs`, Go `nativeInclusiveInputTokens`, Lean `inclusiveInput`):
   - An explicit `inputTokensIncludeCache: true` uses `inputTokens` as recorded.
   - An explicit `false` adds cache-read and cache-write counts.
   - With no flag, legacy provider accounting applies: Anthropic reports uncached input, while OpenAI, Azure OpenAI, GitHub Copilot, and unspecified providers are treated as already including cache reads.
   - If a required count is missing, overflowed, or invalid, the value is `unavailable`.

   `context-growth` and `working-set-rebuild-factor` use this cache-inclusive input. For the PR's Anthropic example, the total is 3 + 25,589 + 689 = 26,281.

3. **Tool-free sessions.** When no tool calls are recorded, `tool-success-rate` and `trajectory-efficiency` return `unavailable` with the message `no tool calls recorded`. `tool-failure-count` and `loops` remain `0`.

4. **Versioning.** The `gh-aw/graders` implementation version moves from 2 to 3. The result schema remains version 2.

### Alternatives Considered

- **Keep raw `inputTokens` and document it as uncached input.** This keeps the old numbers but leaves `context-growth` and `working-set-rebuild-factor` measuring a fraction of the context. Rejected.
- **Treat every provider as cache-inclusive.** This is simpler, but Anthropic-style records would undercount input and the Anthropic example would give 25,589 instead of 26,281. Rejected.
- **Require an explicit `inputTokensIncludeCache` flag on every usage record.** This is unambiguous, but it makes every existing legacy session unavailable for the two token ratios. Rejected for now; the legacy provider convention is kept and documented.
- **Keep the score of `1` for tool-free sessions and add a note.** A perfect score still ranks a session with no evidence as successful. Rejected.
- **Bump the result schema to version 3.** The result shape does not change, so only the implementation version moves. Rejected as unnecessary.

### Consequences

**Positive:**
- Context-growth and working-set figures reflect the input the model actually processed, and the three implementations (JavaScript, Go, Lean) share one documented rule, with cross-implementation tests.
- Tool-free sessions no longer look perfect. Their ratios are `unavailable`, with a stated reason.
- External recorders have a written contract and a passing fixture, so they can produce gradeable files without reading the source code.

**Negative:**
- Version 3 values are not comparable with version 2 values for the two token ratios and the two tool ratios in tool-free sessions. Dashboards and comparisons must segment by implementation version.
- Legacy provider accounting is a heuristic. A session from an unlisted provider that does not set `inputTokensIncludeCache` may be graded wrongly or become `unavailable`.
- The rule is duplicated in three languages and must be kept in sync by hand, as the Go comment notes. The new `input_token_accounting.cjs` is also added to the grader digest sources in `pkg/cli/graders_run.go`.

---

*Draft generated by the Design Decision Gate for PR #89342 from PR evidence; pending author review.*
