# ADR-83736: Reject Dynamic Secret Names in Actions and AW Lint

**Date:** 2026-12-03\
**Status:** Accepted\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83736](https://github.com/github/gh-aw/pull/83736)

## Context

`gh-aw` lints both authored AW Markdown and GitHub Actions YAML. The `overprovisioned-secrets` rule (CTR-017) flags whole-context exposure and secret inheritance, but previously treated a computed lookup such as `secrets[inputs.name]` as a reference to one secret and did not report it. The scan also omitted the AW `checkout` block, including `checkout.github-token`.

Selecting one secret at runtime does not make that secret identifiable at review time. An input or repository-variable change can alter the selected credential without changing the reviewed workflow or lock file. The linter must be able to identify individual references from the workflow source without querying live repository configuration. A previous regression test expected a per-repository PAT lookup backed by a repository variable to compile into the lock file, so enforcing this requirement changes previously tested behavior.

## Decision

Require statically named secrets for individual lookups in scanned fields. Treat computed names as errors in strict and non-strict AW lint and in Actions-only lint: the name is just as unknowable in one mode as another.

- `overprovisioned-secrets` rejects any `secrets[...]` index whose key is not a string literal and directs authors to `secrets.NAME` or `secrets['NAME']`. The scan includes the AW `checkout` block.
- Whole-context detection is independent of dynamic-index detection, so an expression can produce one finding of each kind. Whole-context findings and remote `secrets: inherit` keep their existing severity: errors under strict AW policy and warnings otherwise. Local inheritance remains a warning.
- Compilation fails when linting is enabled and the rule finds a computed selector. The regression test now expects the `[overprovisioned-secrets] Dynamic secret names are not allowed` error rather than a lock file. The rule is documented in `specs/compiler-threat-detection-spec.md` and `docs/src/content/docs/reference/workflow-linters.md`.

A literal reference makes the credential name reviewable. It does not authorize disclosure or replace the independent credential-placement, prompt-binding, and secret-leak controls.

## Alternatives Considered

- **Warn without blocking.** This would ease migration but still allow a workflow to pass lint without identifying the credentials it can select.
- **Expand a checked-in mapping at compile time.** This would preserve a compact per-repository configuration while making the names reviewable. The previous regression test put the mapping in a runtime repository variable. Expansion would require a new configuration format and would move mapping changes into workflow source control. Literal references make the names reviewable without that additional compiler feature.
- **Allow an explicit acknowledgement.** AW target-risk warnings already use acknowledgements. Here, acknowledging the lookup would document intent but still leave the credential names unknown.

## Consequences

Reviewers can identify each individual secret reference in the scanned fields, including checkout credentials, without consulting runtime configuration. Whole-context exposure nested in an index still produces a separate finding.

Workflows with reported computed lookups must name their secrets explicitly before lint-enabled recompilation can regenerate their lock files. Fallbacks can still select among explicitly named secrets, at the cost of more verbose expressions. There is no automated migration. The repository's workflow recompilation check passed without lock-file changes; impact on external workflows was not measured.
