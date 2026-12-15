# ADR-89074: Bind Compile-Time Decisions After Pure Workflow Resolution

**Date**: 2026-12-15
**Status**: Accepted
**Deciders**: rabeckett (PR author)

---

### Context

Workflow feature resolution currently mixes two kinds of values in the same resolved structs:

- **Declaration facts** that come only from workflow source, imports, and language defaults (for example `stop-after: 2d`).
- **Compile-time facts** that depend on the current clock, a prior lock file's preserved stop time, the refresh flag, repository configuration (for example adaptive-routing defaults or work-queue repository policy), or the effective dry-run policy.

Because of this mix, the same declaration can resolve to different values depending on when or where it is compiled. Run gating turns `stop-after` into a concrete timestamp during resolution. Model policy folds in repository defaults and stores deferred errors and warnings. The work queue stores rendered policy JSON, dry-run suppression state, and deferred decode errors. `gh aw init` needs the same work-queue policy to generate maintenance workflows, but it prepares that policy outside normal compilation.

The [linked issue](https://github.com/github/gh-aw/issues/89066) requires these resolved types to stay pure without changing when diagnostics reach parse-only callers or which error takes precedence.

### Decision

Keep resolved feature values limited to authored settings, merged imports, and language defaults. Each binder combines that declaration with explicit compile inputs and returns a value for the current run.

- Run gating preserves a prior lock deadline before parsing the authored value unless refresh is requested. Parse-only validation remains at its original boundary; compilation binds again against current inputs. Dry run preserves admission metadata without granting engine budget overrides.
- Model policy binds repository defaults before generation hashing. Explicit choices win, and ineligible workflows silently skip the default.
- Compilation and `gh aw init` use the same explicit work-queue policy, including repository-specific issue settings.
- Observability binds dry-run telemetry suppression. Enterprise OTLP expressions remain GitHub Actions runtime defaults.
- Deferred diagnostics stay outside resolved feature models. The compiler reports them at their existing validation boundaries and sends warnings through the host diagnostics sink.

Rendering uses copies where it needs to project bound settings. The parsed declaration stays reusable across runs with different inputs.

### Alternatives Considered

1. **Keep clock, prior-lock, repository, and deferred-error fields inside resolved models (status quo).** Rejected. The issue documents this as the cause of compile output depending on when and where it runs. It also makes the work-queue policy hard to share with `gh aw init`.
2. **Compute all effective policy at parse time.** Rejected because reusing a parsed workflow could carry a stale deadline or repository decision into a later run.
3. **Add bound fields next to the resolved fields on `WorkflowData`.** Rejected in favor of a separate compile-state plan. Keeping bound values on the compile run avoids mutating the shared declaration model and makes the two phases easier to test separately.

### Consequences

**Positive**

- Resolved feature types depend only on workflow source, imports, and defaults. They can be unit-tested without a clock, lock file, or repository configuration.
- Workflow compilation and `gh aw init` consume the same bound work-queue policy, so their generated output is less likely to drift.
- Diagnostic timing is preserved because errors are reported at the same validation boundaries. Warnings now flow through one sink.

**Negative**

- The compile run has a separate binding step, and renderers must read effective values from the correct phase.
- Deferred diagnostics must stay at the correct validation boundary. Tests cover their timing and precedence.
- Render output is projected onto a copy of `WorkflowData`. Future changes that read bound values from the wrong place could produce output that differs from what was validated.

Reviewed by the PR author.
