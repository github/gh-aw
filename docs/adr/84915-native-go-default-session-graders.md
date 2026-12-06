# ADR-84915: Native Go Implementations for Default Session Graders

**Date**: 2026-12-06
**Status**: Draft
**Deciders**: pelikhan, [TODO: verify additional reviewers]

---

### Context

Default session graders score agentic workflow runs from the unified agent session. Before this change, running them through the CLI (`runSessionGrader` in `pkg/cli/graders_run.go`) always required Node.js: the CLI located `node` and executed the JavaScript built-ins from `trace_graders.cjs`. Replaying graders therefore failed in environments without Node.js, and the CLI test `TestRunGraderFromUnifiedSession` skipped itself when `node` was absent. The ten default built-ins are pure functions of the session (tool success and failure counts, retries, loops, trajectory efficiency, step count, duration, working-set rebuild factor, context growth, and artifact production), so they can be computed in Go without executing JavaScript. Opt-in built-ins and custom `graders.<id>.script` JavaScript still need the Node.js runtime. [TODO: verify whether any other CLI paths besides replay invoke default graders through Node.js.]

### Decision

The ten default built-in graders are implemented natively in Go in `pkg/cli/graders_native.go`. `runSessionGrader` routes a grader to the native implementation when it is a built-in with an ID in `nativeDefaultGraderIDs`, and only falls back to the Node.js path otherwise. Native results use the same JSON shape as the JavaScript output, with `implementation.id` set to `gh-aw/graders` and version `2`.

Native coverage is limited to the defaults. Opt-in built-ins, built-in overrides, and custom JavaScript graders continue to run in JavaScript. Equivalence is enforced by `pkg/cli/graders_native_parity_test.go`, which runs each default grader through the JavaScript oracle (`trace_graders.cjs`) and through the Go implementation over four synthetic unified sessions (empty, measured, incomplete evidence, and scoped calls with explicit failure), then compares the full results. A coverage test asserts that the native set matches `workflow.DefaultGraderIDs`.

### Alternatives Considered

#### Alternative 1: Keep the Node.js-only execution path

The CLI could keep running every built-in through `trace_graders.cjs`, requiring Node.js for replay. This avoids duplicating logic in Go and keeps a single source of truth. We rejected it because replay of the default graders would remain unavailable wherever Node.js is absent, and the existing test skip shows that this dependency is already a source of friction. Node.js remains required for opt-in and custom graders, so this option does not remove the runtime dependency entirely, but it removes it for the common default path.

#### Alternative 2: Port every built-in grader, including opt-in trajectory analyses, to Go

Porting the full `BuiltinGraderRegistry` would remove the Node.js dependency for all built-ins and avoid a split between native and JavaScript results. We rejected it for this change because the opt-in analyses are more expensive and less frequently used, which makes them a larger parity surface with a weaker payoff. The current split keeps the first port small and verifiable against the JavaScript oracle. Porting the opt-in set remains possible as a follow-up that extends `nativeDefaultGraderIDs` and the parity matrix.

### Consequences

#### Positive
- Default graders can be replayed from the CLI without Node.js, and the Node.js skip in `TestRunGraderFromUnifiedSession` is removed.
- The JavaScript implementation remains the oracle, and the parity matrix plus the registry-coverage test flag drift between the two implementations.
- The native path has no subprocess startup cost for the default graders.

#### Negative
- Scoring logic now exists in two languages. Any change to a default grader in `trace_graders.cjs` must be mirrored in `graders_native.go`, or the parity test must be updated.
- Parity is checked over four synthetic sessions. Real-world session shapes (for example, unusual MCP event orders or usage reports with partial fields) may still diverge.
- Node.js remains a runtime dependency for opt-in built-ins and custom graders, so environments without Node.js still cannot run those.

#### Neutral
- Native results report `implementation.id` as `gh-aw/graders` at version 2, so consumers can distinguish them from Node.js results if needed. [TODO: verify whether downstream consumers depend on the implementation identifier.]
- `runNativeBuiltinGrader` returns a `handled` flag, so non-default and non-builtin graders keep their existing behavior without changes to the Node.js path.

---

*ADR drafted by the Design Decision Gate from PR #84915 evidence. Review and finalize before changing status from Draft to Accepted.*
