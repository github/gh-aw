# ADR-92587: Build Agent Job Engine and Prompt Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92587, issue #92564, ADR-92511

## Context

The agent job is the largest generated job. Its prompt-writing, engine-run and result-collection steps have been produced by text builders that write YAML indentation and quoting by hand, then join the fragments into the job. Features that add steps (author steps before or after the agent, sample replay, log redaction, summary steps) find their insertion points by searching text, so the final step order is implicit.

Issue #92564 asks for these steps to be built from named fields. Its acceptance criteria require:

- author steps keep their documented positions;
- sample, dry-run and self-hosted Kubernetes workflows behave the same;
- lock files stay byte-for-byte unchanged and warnings are unchanged;
- step and scope exceptions in the linters are removed.

Runtime and tool server setup, step order, prompt content and agent access are out of scope.

Evidence from the PR (43 files changed):

- `pkg/workflow/compiler_yaml_ai_execution.go` (392 lines changed) replaces generators such as `generateDetectAgentErrorsStep`, `generateTokenUsageSummary` and `generateAgentOutputPlaceholderStep` with functions that return `actions.ActionStep` or `actions.RunStep`.
- `pkg/workflow/compiler_activation_job.go` stops appending rewritten prompt strings and places prompt steps by slot.
- `pkg/linters/stepyaml/stepyaml.go` allows the new renderer owner (`renderGeneratedStep`) and `jobsteps/actions.go:Authored`. The PR deletes 93 lines from `pkg/linters/stepyaml/steps.txt` and 43 lines from `pkg/linters/broadparam/exceptions.txt`.
- `pkg/workflow/actions/step_render.go` changes scalar rendering for values that begin with a newline.

## Decision

Build the agent job's prompt, engine and result-collection steps as typed values (`actions.ActionStep`, `actions.RunStep`, `jobsteps.List`) with explicit fields for name, ID, environment, inputs and script. Place each finished step into a named slot, such as before or after the agent, instead of locating it by searching rendered text.

One renderer produces the YAML, so quoting and indentation are decided in one place. Secret redaction and recovery validation use the same helpers. Code that builds a step takes only the settings and workflow sections it uses. The linter exceptions for the moved functions are removed.

## Alternatives Considered

- **Keep the text builders and extend the linter allowlists.** This needs no new types, but each builder keeps its own indentation and quoting, and the allowlists keep growing. The issue asks for the exceptions to be removed, so this option was not chosen.
- **Keep text builders and add a position marker per feature.** Positions would be explicit, but the markers would still be written into text and later searched for, so the text-search dependency remains.
- **Convert runtime and tool server setup in the same change.** This would give broader consistency, but it enlarges the change and the issue lists runtime setup as a non-goal. Deferred.

These alternatives are inferred from the PR body, the linked issue and the diff. No separate design discussion was found.

## Consequences

### Positive

- Step order and author step positions are explicit in code and easier to review.
- One renderer handles quoting and indentation, which reduces hand-written YAML defects.
- Linter exceptions are removed (93 step lines and 43 broad-parameter lines).
- Several tests now assert on typed values (for example `actions.Literal(...)`) instead of rendered text.

### Negative

- The change is large (43 files, about 150 KB of diff), so review surface and regression risk in the agent job are high.
- Some rendered environment values change quoting from single to double quotes (for example `GH_AW_SECRET_NAMES`, `GH_AW_PROTECTED_SESSION_CAPTURE`). The issue requires lock files to stay byte-for-byte unchanged, so this must be confirmed by recompiling. **Not verified in this gate run.**
- Test helper shims in `compiler_test_helpers_test.go` keep older method names alive for tests until those tests are migrated.
