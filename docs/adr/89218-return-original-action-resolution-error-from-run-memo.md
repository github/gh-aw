# ADR-89218: Return the Original Action Resolution Error from the Per-Run Memo

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: rabeckett (PR author)

---

### Context

Compilation resolves action, plugin, and skill references through one shared `ActionResolver`, and `--workers N` can run those lookups in parallel. Before this change, a failed lookup was recorded as a boolean marker (`failedResolutions map[string]struct{}`). Callers that joined an in-flight lookup received the raw error, while callers that arrived after the failure received a synthetic `previously failed to resolve ... in this compilation run` message. Which text a caller saw depended on timing, so warnings and `--json` output could differ between `--workers 1` and `--workers 4`, and between overlapping and sequential lookups ([Issue #89214](https://github.com/github/gh-aw/issues/89214)).

The marker also had no way to tell an interrupted lookup from a real failure. A per-command deadline that killed the `gh` subprocess surfaced as an ordinary exit error, which the memo recorded as permanent, so a later caller with a live context could not retry that reference in the same run.

### Decision

Store the first non-cancellation lookup error per `repo@version` key (`failedResolutions map[string]error`) and return that exact error to every later caller in the run, without a wrapper or synthetic message. The subprocess helpers (`resolveFromGitHub`, `resolveCommitRefSHA`, `peelTagObject`) return `context.Canceled` or `context.DeadlineExceeded` when their own subprocess context has expired. `resolveSHA` already skips memoization for those errors, so a later caller with a live context can retry. Non-cancellation failures are still attempted once per run. Successful resolution caching and offline-mode errors are unchanged.

### Alternatives Considered

1. **Keep the boolean marker and use a fixed message for later callers.** Rejected: callers that shared an in-flight lookup would still receive the raw error, so the two paths would still differ. Making them match requires storing the error anyway, which is the chosen design.
2. **Drop the failure memo and re-run failing lookups for every caller.** Rejected: one failing reference could trigger several remote lookups in a single run, which the issue's acceptance criteria prohibit. It also repeats slow failing `gh` calls.

### Consequences

**Positive**
- Every caller for the same failing reference gets the same error value and text, so `--workers 1` and `--workers 4` produce matching warnings and `--json` output.
- Callers can use `errors.Is` on the stored lookup error; the updated tests assert this.
- Interrupted lookups are not recorded as permanent failures, so a later caller with a live context can still resolve the reference.

**Negative**
- A transient non-cancellation failure, such as a GitHub API error, stays memoized for the rest of the run. This is intentional, but one compilation cannot recover from it.
- The memo keeps error values alive for the run and changes the internal contract: tests and callers that seed the memo must now pass an `error` to `markFailed` rather than set a flag. Several existing tests were updated for this.
