# Track compiler-origin provenance for checkout lint exemptions

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88672](https://github.com/github/gh-aw/pull/88672)
- **Issue:** [#88652](https://github.com/github/gh-aw/issues/88652)

## Context

The `artipacked` lint rule warns when `actions/checkout` persists credentials. The compiler emits some checkouts that persist credentials on purpose (the trusted PR checkout in `safe_outputs`, and the agent checkout followed by credential cleanup). Those are exempt from the warning.

Before this change, the exemption was decided by text. The compiler saved rendered checkout YAML (`prCheckoutLintBlock`, `agentCheckoutLintBlocks`). Lint reparsed that YAML and matched it against the final workflow steps with `reflect.DeepEqual`. Ownership was inferred from similarity and was not recorded when the step was generated. A duplicated block was treated as ambiguous, which removed the exemption from every copy.

This is a security-sensitive exemption. Issue #88652 asks that it follow the step the compiler actually generated.

## Decision

Record compiler origin when checkout steps are generated, and carry it through job assembly to final-artifact linting.

- `appendOwnedCheckoutSteps` and `writeOwnedCheckoutSteps` record each generated checkout step as a fragment-relative position in `Job.checkoutStepStarts`.
- `insertLegacySteps` shifts recorded positions when steps are inserted, for example preamble token steps.
- `indexCheckoutOrigins` runs only when linting is enabled. It resolves the positions to step ordinals in the assembled job's YAML.
- `WriteJobsYAML` keeps origins aligned through Windows WSL step rendering (`renderStepForRunnerWithOrigins`) and stores the result in `emittedCheckoutOrigins`.
- `artipackedCheckoutLintPaths` exempts a `persist-credentials: true` checkout only when its recorded origin is nonzero. In the agent job, the next step must also be compiler-owned and must match the verified cleanup step exactly (same name and `run`, and no other fields). Authored copies, including ones with identical text, still warn.
- If the origin list does not align with the emitted steps, lint returns an error rather than applying positional exemptions.
- Removed: `prCheckoutLintBlock`, `agentCheckoutLintBlocks`, saved-YAML reparsing, and graph matching (`matchesPRCheckoutBlock`).
- Unchanged: the cleanup eligibility rules (checkout path depth of at most 13 components, verified cleanup immediately after the checkout), post-emit linting of the final YAML, and emitted YAML and step order.

## Alternatives Considered

1. **Keep text matching and make it stricter, for example by rejecting any duplicate block.** Rejected. Ownership would still be inferred from text. The current rule already withholds exemptions from duplicated blocks; the new design exempts only the compiler's own copy.
2. **Add a marker comment to each generated checkout step.** Rejected. It changes rendered YAML and therefore lock files. The issue's non-goals and the PR body both require that compiled output is unchanged.
3. **Carry origin on typed step values.** Not chosen for this PR. `Job.Steps` holds YAML text fragments, and the generated checkout is one of them. Typed carriage would need a wider migration of the job pipeline than this change.

## Consequences

**Positive**

- Exemptions follow recorded generation, not text. An authored checkout with identical YAML is never exempted. The regression test "identical authored copy after generated" expects one exemption and two warnings.
- YAML reparsing and `reflect.DeepEqual` graph matching are removed from the lint path, along with the two compiler fields that held saved YAML.
- Emitted workflows are unchanged, according to the PR body.

**Negative**

- Origin is now positional. Any code that inserts, reorders, or renders steps after generation must keep `checkoutStepStarts` or `emittedCheckoutOrigins` in step. A missed update fails lint with "checkout origins do not align". It does not fail silently.
- Origin is indexed only when lint is enabled, so the compile path holds extra per-job state that exists only for linting.
- `Job` gains three fields, and the Windows renderer must now propagate origin data.
- Acceptance criteria in issue #88652 also call for an offline differential compatibility gate, Wasm golden tests, and full repository recompilation with zero lock-file changes. Those results are not in this gate's evidence and remain unverified here.
