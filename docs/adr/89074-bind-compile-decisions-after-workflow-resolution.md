# ADR-89074: Bind Compile-Time Decisions After Pure Workflow Resolution

**Date**: 2026-12-15
**Status**: Draft
**Deciders**: PR author (rabeckett); gh-aw maintainers (review pending)

---

### Context

Workflow feature resolution currently mixes two kinds of values in the same resolved structs:

- **Declaration facts** that come only from workflow source, imports, and language defaults (for example `stop-after: 2d`).
- **Compile-time facts** that depend on the current clock, a prior lock file's preserved stop time, the refresh flag, repository configuration (for example adaptive-routing defaults or work-queue repository policy), or the effective dry-run policy.

Because of this mix, the same declaration can resolve to different values depending on when or where it is compiled. Run gating turns `stop-after` into a concrete timestamp during resolution. Model policy folds in repository defaults and stores deferred errors and warnings. The work queue stores rendered policy JSON, dry-run suppression state, and deferred decode errors. `gh aw init` needs the same work-queue policy to generate maintenance workflows, but it prepares that policy outside normal compilation.

The linked issue (#89066) requires these resolved types to stay pure, and it also requires that diagnostic ordering and timing do not change for parse-only callers. The PR body reports that repository recompilation produced no lock-file changes. This is an author-reported result and has not been independently verified in this gate.

### Decision

Keep each feature package's resolved type limited to authored settings, merged imports, defaults, and declaration-only validation. Add pure `Bind` functions in those packages. Each `Bind` combines the resolved declaration with explicit compile inputs (clock, prior lock deadline, refresh flag, repository configuration, and effective dry-run policy) and returns a bound result.

Concretely, in the PR diff:

- `rungating.Bind(cfg, BindInputs{...})` returns a `Bound` value with the concrete stop deadline and admission result. The compiler stores it on `compileState.features`.
- `modelpolicy.Bind(resolved, repoDefault)` returns an `AdaptiveSetting`. Repository defaults apply only when neither the workflow nor its imports set a value.
- `workqueue.Bind(r, issues, repoConfigName)` returns a `Bound` policy. `PrepareWorkQueuePolicy` is shared by workflow compilation and `gh aw init`.
- `observability.Bind(...)` takes the effective dry-run policy as an input.
- Deferred errors and warnings move out of the resolved models into a `Diagnostics` value. They are still reported at the existing validation boundaries, and warnings go through the host diagnostics sink.

Binding happens once per compile run, before generation hashing and job assembly. Render output is projected onto a copy of `WorkflowData` so that a later compilation can use a different host.

### Alternatives Considered

1. **Keep clock, prior-lock, repository, and deferred-error fields inside resolved models (status quo).** Rejected. The issue documents this as the cause of compile output depending on when and where it runs. It also makes the work-queue policy hard to share with `gh aw init`.
2. **Inject the clock and repository configuration at parse time, so resolution is complete before any validation.** Rejected. The issue's non-goals require that parse-only callers do not fail earlier, and that diagnostic ordering and timing stay the same. Resolving at parse time would violate both.
3. **Add bound fields next to the resolved fields on `WorkflowData`.** Rejected in favor of a separate compile-state plan. Keeping bound values on the compile run avoids mutating the shared declaration model and makes the two phases easier to test separately.

### Consequences

**Positive**

- Resolved feature types depend only on workflow source, imports, and defaults. They can be unit-tested without a clock, lock file, or repository configuration.
- Workflow compilation and `gh aw init` consume the same bound work-queue policy, so their generated output is less likely to drift.
- Diagnostic timing is preserved because errors are reported at the same validation boundaries. Warnings now flow through one sink.

**Negative**

- The number of types and the compile-state indirection increase. Each feature now has a resolved type and a bound type, plus a bind step.
- `Diagnostics` must be reported at the correct boundary. A mistake here would silently change error precedence, and the tests have to cover that ordering explicitly.
- Render output is projected onto a copy of `WorkflowData`. Future changes that read bound values from the wrong place could produce output that differs from what was validated.
