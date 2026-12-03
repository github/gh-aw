# ADR-83891: Reject Hardcoded Container Registry Credentials in Actions and AW Lint

**Date:** 2026-12-03\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR opened by `app/github-actions` from the Actions and AW Lint Rule Minter workflow)\
**Pull Request:** [#83891](https://github.com/github/gh-aw/pull/83891)

## Context

`gh-aw` lints both authored AW Markdown and GitHub Actions YAML. Job-level `container` and `services` blocks can carry `credentials` with `username` and `password` fields for a container registry. When those values are literal strings, the registry credentials are stored in workflow source and can be copied into logs, snapshots, or downstream automation.

Before this PR, no lint rule checked the shape of these credential blocks. The PR states that the new rule complements the existing image pinning and secret-leak checks without duplicating them, and that it targets the credential block shape rather than generic secret disclosure. The PR cites a local blog note and credential-cleanup logic as evidence of the gap; those sources are not in this repository and were not independently verified for this ADR.

## Decision

Add a dedicated lint rule, `hardcoded-container-credentials`, with severity `Error`, that targets both the Actions AST and the AW AST. The rule is registered in `Default()` in `pkg/workflow/lint/lint.go`.

- It inspects `container.credentials` on each job (Actions) or execution block (AW), and `credentials` on each entry in `services`.
- It reports a diagnostic when `username` or `password` is a non-empty string with no `$` character. The first matching key produces the diagnostic, with a deterministic path such as `jobs.<id>.container.credentials.username`.
- Values that contain `$` (for example `${{ secrets.REGISTRY_PASSWORD }}`) are accepted. Non-string values and empty strings are ignored.
- A `credentials` value that is not a map returns an error rather than passing silently.
- Contract tests cover an unsafe literal case and a safe secret-reference case. The rule is also listed in the lint README's "Network, tools, images, and sandbox" row.

The rule is limited to the credential block shape. It does not try to infer whether an arbitrary expression is safe.

## Alternatives Considered

- **Extend `SecretLeakRule` or `OverprovisionedSecretsRule`.** These rules already cover secret disclosure, but they reason about secret references and whole-context exposure. Adding container-specific shape checks to them would mix two concerns. The PR states that the new rule was built to avoid duplicating those checks.
- **Report the literal credential as a warning.** A warning keeps lint passing and eases migration, but it leaves hardcoded registry credentials in committed workflow source with no enforced failure. The PR chose `Error`.
- **Require an explicit acknowledgement for literal credentials.** This would document intent, but it would still store the literal value in source. The PR's rationale favors referencing secrets or environment-backed values.

## Consequences

**Positive:**
- Literal registry credentials in container and service blocks are rejected at lint time in both AW and Actions workflows, with a path-specific diagnostic that points to the offending field.
- The rule separates credential-shape checks from generic secret-leak checks, so each rule has a narrower job and clearer failure messages.

**Negative:**
- Workflows that currently store literal registry credentials will fail lint-enabled compilation until they are changed to reference secrets. The PR does not measure how many workflows are affected.
- Detection is heuristic. Any `$` in a value disables the check, so a literal password that contains `$` is not flagged. The PR documents that dynamic values are not inferred.
- The check only reports the first matching key (`username`, then `password`) for each block, so a block with both literal values yields one diagnostic.
