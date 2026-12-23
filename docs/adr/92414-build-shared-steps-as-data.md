# ADR-92414: Build Shared Token, Telemetry and Runtime Steps as Data

**Date**: 2026-12-23\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92414, issue #92385, PR #92406 (prerequisite), ADR-91974 (return app token records with jobs), ADR-92320 (read structured steps wherever job steps are read)

## Context

Several shared step builders assembled GitHub Actions YAML as text, one line at a time. This covered GitHub App token minting (`apptoken`, `renderAppTokenMint`), the token broker steps (`token_broker.go`), OTLP identity exchange and masking steps (`feature_observability.go`), Node.js and npm installer steps (`nodejs.go`), and language runtime setup steps (`runtime_step_generator.go`).

Many jobs reuse these steps, and some handle credentials. Other code had to search the generated text to find which token a job uses and what its permissions, scope, and expiry are. The lint exception lists `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt` recorded exceptions for these text helpers.

Issue #92385 asks for these steps to be built from named fields. Its non-goals are setup, artifact, Git, prompt, and secret redaction steps, and steps that belong to a single job. It also requires that lock files and warnings stay unchanged.

PR #92406 owns the double-quote policy and lock regeneration. This conversion must preserve the output of that formatter.

## Decision

Build these shared steps as structured `actions.Step` values, and render them to text only at the output boundary.

- **App tokens**: `apptoken.Build` replaces `apptoken.Render` and returns `[]actions.Step`. `jobActionRefs.mint` returns those steps and records the credential origin for the job.
- **Token broker, telemetry, runtime, and Node**: the broker steps, OTLP identity and masking steps, runtime installers (`runtime_step_generator.go`), and Node and npm setup (`nodejs.go`) build structured steps. npm installers keep version expressions in `env` rather than in the shell command.
- **Text output**: jobs keep generated steps in ordered slots alongside legacy text. Engine APIs and standalone workflow generators use the shared renderer. `actions.RenderStep` renders a boolean `continue-on-error` literal as a YAML boolean.
- **Exceptions**: the entries for these helpers are removed from `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.
- **Docs**: `DEVGUIDE.md` lists the builders contributors should reuse, including `jobRefs().mint`.

## Alternatives Considered

- **Keep text assembly and convert only the App token helper.** This would fix token identification, but telemetry, runtime, and Node steps would stay as text. The stepyaml and broadparam exception lists would keep their entries for those helpers.
- **Convert every shared step, including setup, artifact, Git, prompt, and redaction steps, in one change.** Issue #92385 lists these as non-goals. Converting them would widen the rendered-output diff and increase lock-file churn risk.
- **Keep structured steps in a parallel list and merge them only at render time.** Token binding and secret redaction would then need two sources of truth, the same drift risk ADR-92320 addresses.

## Consequences

**Positive**

- Token scope and permission fields remain available to job validation without reparsing generated YAML.
- Author-supplied values are written by the shared renderer rather than by string concatenation, which reduces quoting errors.
- The stepyaml and broadparam exception lists shrink, so new step builders are checked by default.

**Negative**

- Tests that inspect an unfinished job must assemble its generated steps before checking the output.
- Engines and generated workflows, such as maintenance, still need adapters for their text interfaces.
- Structured builders and the renderer must stay in sync. Changes to either can alter rendered YAML.

Drafted by the Design Decision Gate and reviewed by the PR author.
