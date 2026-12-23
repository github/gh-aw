# ADR-92113: Reject Compiler Helpers That Take More Inputs Than They Use

- **Date:** 2026-12-23
- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Related:** [PR #92113](https://github.com/github/gh-aw/pull/92113), [issue #92085](https://github.com/github/gh-aw/issues/92085), [ADR-88379](88379-use-narrow-execution-inputs-for-decisions-and-graders.md)

## Context

Compiler helpers in `pkg/workflow` often take a broad input when they use only one part of it. Examples are the whole `Compiler`, the whole `*model.Workflow`, or the `compilation`, `resolver`, and `operation` bundles. A helper that only prints a warning receives the compiler. A helper that only reads tools receives the whole workflow. Issue #92085 reports that this makes the compiler hard to change and that only human review catches it today. ADR-88379 fixed the same pattern for two execution paths, but nothing enforces it across the package.

Forces:

- A rule must catch new violations without forcing edits to every existing caller. Narrowing one helper often makes its callers fail, so a hard rule would require converting the whole call chain in one change.
- Issue #92085 excludes limits on file length or function count, and excludes converting existing code in this change.
- Compiled workflow output must not change.
- The existing `stepyaml` check already uses a recorded baseline of legacy exceptions, which can shrink but not grow.

## Decision

Add a `broadparam` analyzer in `pkg/linters/broadparam` and run it in required CI (`make lint-broadparam`, including the browser-only `GOOS=js GOARCH=wasm` build) and in `make lint`. In `pkg/workflow` and its subpackages, the analyzer flags a function that takes a broad input (`Compiler`, `resolver`, `compilation`, `operation`, or `model.Workflow`) and uses only part of it. It also flags a new type that stores one of these inputs.

- Drop unused broad parameters and receivers.
- Pass the reporter to a helper that only warns, and the tools to a helper that only reads tools.
- Pass settings, action references, engines, and file inputs directly.
- Interface-required methods are exempt.

Existing violations are recorded one per line in `pkg/linters/broadparam/exceptions.txt` (1,774 entries). The list can only shrink. `check-broadparam-exceptions` rejects added lines in the PR diff, a unit test caps the baseline size, stale entries are reported, and `//nolint` has no effect.

## Alternatives Considered

1. **Keep human review as the only control.** Rejected. Issue #92085 identifies review as the only guard today, and it misses these cases.
2. **Limit file length or function count.** Rejected. Issue #92085 excludes this. It does not target the coupling that makes helpers hard to change.
3. **Convert all existing callers in one change.** Rejected. Narrowing one helper forces changes across its call chain, which makes a single change large and risky.
4. **Allow `//nolint` or a growing suppression list.** Rejected. Suppressions would become the default escape hatch. The recorded baseline only shrinks.
5. **Replace the broad types with a shared bundle of settings, services, and reporter.** Not chosen. Issue #92085 states that taking the bundle does not get around the check, so it does not remove the need to narrow inputs.

## Consequences

**Positive**

- New compiler helpers must name their real inputs, which keeps their dependencies and test setups small.
- Existing violations cannot grow. CI rejects new baseline entries.
- Narrowing one helper does not force a chain of edits, because its callers keep their baseline entries until they are changed.
- No compiled workflow output changes.

**Negative**

- The baseline has 1,774 entries to maintain. Progress means removing lines as code is migrated.
- The check runs on both native and wasm builds, which adds a lint step to CI.
- The analysis is conservative. Passing a whole value to another function counts as using all of it, so some broad parameters that could be narrowed are not reported.
- New code cannot suppress a legitimate broad input. It must be restructured, because `//nolint` has no effect and new baseline entries are rejected.
