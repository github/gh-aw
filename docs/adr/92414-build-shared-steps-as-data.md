# ADR-92414: Build Shared Token, Telemetry and Runtime Steps as Data

**Date**: 2026-12-23\
**Status**: Draft\
**Deciders**: rabeckett (PR author); drafted by the Design Decision Gate, pending author review\
**Related**: PR #92414, issue #92385, PR #92406 (prerequisite), ADR-91974 (return app token records with jobs), ADR-92320 (read structured steps wherever job steps are read)

## Context

Several shared step builders assembled GitHub Actions YAML as text, one line at a time. This covered GitHub App token minting (`apptoken`, `renderAppTokenMint`), the token broker steps (`token_broker.go`), OTLP identity exchange and masking steps (`feature_observability.go`), Node.js and npm installer steps (`nodejs.go`), and language runtime setup steps (`runtime_step_generator.go`).

Many jobs reuse these steps, and some handle credentials. Other code had to search the generated text to find which token a job uses and what its permissions, scope, and expiry are. The lint exception lists `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt` recorded exceptions for these text helpers.

Issue #92385 asks for these steps to be built from named fields. Its non-goals are setup, artifact, Git, prompt, and secret redaction steps, and steps that belong to a single job. It also requires that lock files and warnings stay unchanged.

The PR body states that the change depends on PR #92406 for double-quoted step values. With #92406 applied, all 384 workflows recompile without lock changes. The auto-update quote assertion fails without that prerequisite, so the merge is on hold until #92406 is on `main`.

## Decision

Build these shared steps as structured `actions.Step` values, and render them to text only at the output boundary.

- **App tokens**: `apptoken.Build` replaces `apptoken.Render` and returns `[]actions.Step`. `jobActionRefs.mint` returns those steps and records the credential origin. `buildGitHubAppTokenMintStepForJob` moves onto `jobActionRefs`. `buildAppTokenMintForJob` and `renderAppTokenMint` are removed.
- **Token broker, telemetry, runtime, and Node**: the broker steps, OTLP identity and masking steps, runtime installers (`runtime_step_generator.go`), and Node and npm setup (`nodejs.go`) build structured steps. npm installers keep version expressions in `env` rather than in the shell command.
- **Text output**: jobs and generators that still emit text use `workflowyaml.SharedSteps`, which renders the structured steps through the shared renderer. `actions.RenderStep` now renders a boolean `continue-on-error` literal as a YAML boolean.
- **Exceptions**: the entries for these helpers are removed from `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.
- **Docs**: `DEVGUIDE.md` lists the builders contributors should reuse, including `jobRefs().mint`.

## Alternatives Considered

- **Keep text assembly and convert only the App token helper.** This would fix token identification, but telemetry, runtime, and Node steps would stay as text. The stepyaml and broadparam exception lists would keep their entries for those helpers.
- **Convert every shared step, including setup, artifact, Git, prompt, and redaction steps, in one change.** Issue #92385 lists these as non-goals. Converting them would widen the rendered-output diff and increase lock-file churn risk.
- **Keep structured steps in a parallel list and merge them only at render time.** Token binding and secret redaction would then need two sources of truth, the same drift risk ADR-92320 addresses.

## Consequences

**Positive**

- App token, scope, and expiry values are passed as named fields. Each mint goes through `jobRefs().mint`, which records the credential origin.
- Author-supplied values are written by the shared renderer rather than by string concatenation, which reduces quoting errors.
- The stepyaml and broadparam exception lists shrink, so new step builders are checked by default.

**Negative**

- The merge depends on PR #92406. Without it, the auto-update quote assertion fails.
- Some test expectations change rendered text, such as `version: 'v0.72.1'` becoming `version: v0.72.1` and `if: ${{ ... }}` becoming `if: ...`. Lock-file equality, claimed in the PR body, must be confirmed after recompilation.
- Engines and generated workflows, such as maintenance, use the structured steps through the text renderer until they are converted, so two render paths remain.
- Structured builders and the renderer must stay in sync. Changes to either can alter rendered YAML.

Drafted by the Design Decision Gate from PR #92414 evidence. Pending author review.
