# ADR-89264: Pass deferred prompt values as explicit bindings

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: rabeckett (PR author)

---

### Context

Activation can leave placeholders in the prompt for values that exist only later in the run, such as a release ID produced by a custom job. Two consumers need those values. The agent's substitution step fills them into the agent's copy of the prompt. Threat detection must stage them separately as untrusted evidence, and must never treat them as instructions.

Before this PR, both consumers read the shared compiler field `compileState.deferredPromptExpressions`, which is filled as a side effect of building the prompt. The substitution step and `buildPrepareDetectionFilesStep` therefore produced output that depended on whatever an earlier prompt build had left in that field. A focused check of either step had to recreate that state. Detection also decided whether an activation job existed by reading `activationJobOmitted` in several places. [Issue #89255](https://github.com/github/gh-aw/issues/89255) asks for both the values and the activation flag to be supplied directly. Expression eligibility, the job dependency graph, and the way activation computes bindings are out of scope and do not change.

### Decision

Make the inputs of both steps explicit:

- `generateDeferredPromptSubstitutionStep` takes the `[]*ExpressionMapping` bindings as a parameter. The activation job passes `compileState.deferredPromptExpressions`. The provenance test passes its own bindings.
- Threat detection takes a `detectionPromptInputs{hasActivation, bindings}` value. `buildDetectionJob` builds it once from `!activationJobOmitted` and `deferredPromptExpressions`, and uses it for the job's `needs`, the activation-artifact steps, and step assembly.
- `buildPrepareDetectionFilesStep` becomes a package-level function of `detectionPromptInputs` and no longer reads compiler state. With no activation and no bindings, it emits no `env` block and passes `--no-activation`. Bindings keep their input order and the existing `GH_AW_DEFERRED_*` spelling. The `ACTIVATION_DOWNLOAD_OUTCOME` line is emitted only when `hasActivation` is true.

The compiler still records bindings while it builds the prompt. This change stops the step builders from reading them implicitly.

### Alternatives Considered

- **Keep reading `compileState` inside each step and have tests seed it.** This is the status quo. It keeps the coupling that caused the problem: step output depends on earlier build state, and tests must set private compiler fields.
- **Recompute bindings inside each step from the workflow markdown.** This would duplicate expression eligibility in a second place. The issue forbids changing eligibility, and two copies could drift apart.
- **Derive activation presence from runtime job results.** Rejected. The decision is made at compile time, and the issue asks whether an activation job exists, not whether it succeeded.

### Consequences

Positive:
- Each step can be built and checked on its own with explicit bindings. The empty case is explicit: no bindings means no substitution step.
- The same ordered bindings feed both agent substitution and detection staging, so the two consumers cannot disagree about placeholder names within one compile.

Negative:
- `buildDetectionJobSteps` changed signature, so several test files were updated. A new caller must pass `hasActivation` correctly, because a wrong `false` silently selects the no-activation path.
- Bindings still live on the compiler during prompt construction. The ordering contract therefore spans `generateActivationArtifactAndCommentMemorySteps` and `buildDetectionJob`.

---

*Draft generated from PR #89264 evidence by the Design Decision Gate. Review and complete before merging.*
