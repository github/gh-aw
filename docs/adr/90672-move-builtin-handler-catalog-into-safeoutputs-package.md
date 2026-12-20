# Move the built-in handler catalog into the safe-outputs package

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-20
- **PR:** [#90672](https://github.com/github/gh-aw/pull/90672)
- **Issue:** [#90660](https://github.com/github/gh-aw/issues/90660)

## Context

The built-in safe-output rules (the handler catalog, its decoders, settings builders, and tests) currently live in the workflow compiler under `pkg/workflow`. A contributor who wants to check a rule, such as the limit for creating an issue, must read and compile through the compiler to see its accepted inputs, defaults, and permissions.

The PR diff shows the scale of the move. Of 365 changed files, 13,735 added lines are under `pkg/workflow`, including 26 renamed files named `safe_outputs_handler_registry_*.go` and `safe_output_handlers.go`, and 109 newly added files in `pkg/workflow/safeoutputs/`. Total change is +13,775 / -12,578 lines.

Forces at play:

- Each built-in output has rules spread across several places (decoding, defaults, merging, validation, constraints, permissions, handler settings), so a change to one rule can drift from the others.
- The compiler must keep resolving targets, supplying credentials, and creating jobs. Those responsibilities stay with the compiler.
- Generated workflows, error order, prompt order, and credential steps must not change.

Unknown: the PR author states that both compilers produced identical locks for all 382 workflows on the same inputs. This was not independently verified while drafting this ADR.

## Decision

Move the built-in handler catalog, its decoders, settings builders, and tests into `pkg/workflow/safeoutputs`, so each built-in output has one owner.

- The package and its tests do not depend on the compiler.
- Each built-in keeps one registration for decoding, defaults, merging, validation, constraints, permissions, and handler settings.
- Compiler and CLI callers use the package's decisions directly. No second catalog and no compiler-side copy of a moved rule remains.
- Custom and per-target tools stay out of the static handler registry, and execution stays where it is (both non-goals in #90660).

Why: a single registration per built-in lets a rule be checked alongside its inputs and permissions without compiling any jobs, and it matches the earlier package moves for safe-output validation and settings (#90586, #90606).

## Alternatives Considered

1. **Keep the catalog in the compiler (status quo).** Rules stay in `pkg/workflow`, and checks require compiling. This keeps the diff small but leaves rules hard to review in isolation and leaves room for compiler-side copies to drift.
2. **Register custom and per-target tools as static handlers.** This would widen the catalog to dynamic tools. Rejected: the issue lists it as a non-goal, and those tools are not fixed per built-in.
3. **Move execution into the package as well.** This would give the package full ownership of runtime behavior. Rejected: the issue lists it as a non-goal, and it would change runtime behavior, which this refactor must not do.

## Consequences

Positive:

- Each built-in output has one place to read and change its rules, and a rule can be checked without compiling jobs.
- The compiler and CLI share one set of decisions, which removes compiler-side copies of moved rules.

Negative:

- The mechanical diff is large (365 files, 26 renames, about 13.8k added and 12.6k removed lines), which raises review cost and the risk of a missed rule during the move.
- The no-compiler-dependency boundary must be kept by tests and review, or it will erode.
- Contributors adding a built-in must now follow the package's registration path, so the contributor instructions must be updated with the change.
