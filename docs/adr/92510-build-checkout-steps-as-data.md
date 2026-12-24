# ADR-92510: Build Checkout Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92510, issue #92469, ADR-92414 (build shared steps as data)

## Context

Checkout steps are generated as YAML text. The checkout builders in `pkg/workflow` (`checkout_step_generator.go`, `checkout_input_render.go`, `checkout_dynamic.go`, `checkout_credentials_render.go`, `compiler_yaml_checkout.go`, `pr.go`, `threat_detection_checkout.go`, `checkout_unsigned_push.go`) write YAML line by line with `fmt.Sprintf` and `strings.Builder`.

Checkout takes more author-supplied values than most steps: repository, ref, path, sparse-checkout patterns, submodules, and token expressions. Issue #92469 gives the example of a repository checked out to `libs/a #2`, which must keep that exact path in both the checkout `path` and the step name. With text assembly, this is correct only when each call site quotes its values by hand.

The lint exception lists `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt` record exceptions for these builders.

Issue #92469 requires that default, extra, dynamic, and pull request checkouts behave the same, including when credentials are removed, and that tokens are used by the same steps as before. Lock files and warnings must stay unchanged. Its non-goals are new checkout options, changes to credentials, fetch depth, or checkout order, and moving expressions out of generated scripts. The extra ref fetch and sparse reset scripts stay as they are.

## Decision

Build checkout steps as structured `actions.ActionStep` values, set from named fields, and render them to text only at the output boundary. This follows the same pattern as ADR-92414.

- **Inputs**: default, extra, dynamic, and pull request checkouts set `with` and `env` values through `actions.Literal`, `actions.Number`, and `actions.Boolean`. Sparse-checkout patterns are joined into one literal block.
- **Validation, prepare, and finish steps**: these build with `actions.GitHubScript` and `workflowyaml.RunnerTempScript`. Step names and IDs come from fields rather than formatted text.
- **Narrow inputs**: helpers take only what they use. For example, `resolveCheckoutAppTokenPermissions` takes `*Permissions` instead of `*WorkflowData`.
- **Credential commands**: `checkout_credentials_render.go` produces plain shell lines without YAML indentation. The step renderer applies indentation.
- **Exceptions**: checkout entries are removed from `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.
- **Out of scope**: the extra ref fetch and sparse reset scripts, and moving expressions out of generated scripts.

## Alternatives Considered

The PR body does not record alternatives, so these are inferred from the diff and issue #92469.

- **Keep text assembly and add quoting helpers at each call site.** This fixes values such as `libs/a #2` with a smaller diff. Each call site would still assemble indentation and keys by hand, and the checkout entries would stay in both exception lists.
- **Convert only the path and ref values, and leave the dynamic and credential builders as text.** This limits the diff. However, issue #92469 requires all checkout kinds to behave the same, which needs one checkout model.
- **Also convert the extra ref fetch and sparse reset scripts.** This is the widest change. Issue #92469 places it out of scope, so it would widen review without serving the listed acceptance criteria.

## Consequences

**Positive**

- Author-supplied values (path, ref, repository, sparse patterns, token expressions) are written by the shared renderer rather than by string formatting. `TestCheckoutPathSurvivesJobAssembly` checks `libs/a #2` and `${{ inputs.folder }}/a #2` through job assembly.
- One checkout model serves default, extra, dynamic, and pull request checkouts.
- The `broadparam` and `stepyaml` exception lists lose their checkout entries, so new checkout builders are checked by default.

**Negative**

- Rendered quoting changes. Examples from the updated tests: `ref: "main"` becomes `ref: main`, `filter: 'blob:limit=1073741824'` becomes `filter: blob:limit=1073741824`, and `GH_AW_DYNAMIC_REPOSITORIES: "${{ inputs.repos }}"` becomes `GH_AW_DYNAMIC_REPOSITORIES: ${{ inputs.repos }}`.
- The PR body states that lock files are unchanged, but the local workflow drift check was still running when the PR was written. **This ADR does not verify that claim.** Byte-for-byte lock-file stability is still unconfirmed.
- Signatures change across about 40 files. `generateInitialAndCheckoutSteps` loses one argument, and `generateSingleCheckoutValidationStep` now returns a step value instead of text. Callers and tests must change in the same commit.
- The structured builders and the renderer must stay in sync. A change to either can alter rendered YAML, so the lock-file drift check is the main guard.
