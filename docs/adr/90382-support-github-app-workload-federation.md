# Support GitHub App workload federation in Actions workflows

- **Status:** Draft
- **Deciders:** pelikhan (PR author)
- **Date:** 2026-12-19
- **PR:** [#90382](https://github.com/github/gh-aw/pull/90382)

## Context

Every compiled GitHub App token mint step currently hard-codes a `private-key` input. Safe outputs, safe jobs, activation, daily AIC credits, repo memory, checkout, tools, observability, and connectors all depend on a long-lived private key secret that must be stored and rotated.

GitHub now lets an Actions workflow exchange its OIDC token for a short-lived GitHub App installation token through workload federation, so no private key is needed. The public preview supports only private apps installed in their owning organization.

The forces are:

- Remove stored private keys for workflows that can use federation.
- A missing key secret must never silently switch authentication to OIDC.
- Existing workflows must keep compiling to the same key-based behavior.

Per the PR body, `make fmt`, `make build`, and targeted Go tests pass. No live token exchange has been attempted, so the end-to-end path is unverified.

## Decision

Add an explicit opt-in field, `workload-federation: true`, to GitHub App configuration. It requires `client-id` and forbids `private-key`, `app-id`, and `audience` on installation-token mints. It is accepted wherever a key-based App is accepted (safe outputs, safe jobs, comment memory, checkout, tools, connectors, repo memory, daily AIC credits, and OTLP).

The compiler handles the two modes as follows:

- **Federated mints** omit `private-key` and use the latest pinned `actions/create-github-app-token` (v3.5.0).
- **Key-based mints** keep the v3.4.0 pin, resolved in strict mode, so a missing secret fails closed.
- **Jobs that mint federated tokens** receive `id-token: write`. An explicit `id-token: none` that conflicts with this fails compilation.
- **Ambiguous credentials** (both a key and federation, or neither) fail compilation.

The OTLP-specific `GitHubAppAuth` type is replaced by the shared `githubapp.Config`, so one credential model covers every consumer. An empty OTLP `github-app` block still selects direct OIDC.

## Alternatives Considered

1. **Keep private-key authentication only.** This is simple and already works, but it keeps a long-lived secret that must be stored and rotated. It remains in use for key-based mints.
2. **Move all mints to v3.5.0 and drop `private-key` implicitly.** v3.5 falls back to OIDC when a configured key resolves empty. A missing secret would then silently change the credential type, so this was rejected.
3. **Infer federation whenever `private-key` is absent.** This has the same silent-fallback risk as option 2 and turns a configuration mistake into a different auth mode. An explicit flag with compile-time checks was chosen instead.

## Consequences

**Positive**

- Opted-in workflows need no stored private key, and their tokens are short-lived.
- The flag is opt-in, so existing key-based workflows are unchanged.
- Key-based mints fail closed on a missing secret instead of falling back to OIDC.
- One shared credential model replaces the duplicate OTLP type.

**Negative**

- `id-token: write` applies to every step in a job that mints a federated token, which widens what those steps can request.
- The App needs a federation policy that names the repository, the compiled `.lock.yml` file (not the Markdown source), the branch, and the trigger events. A mismatch surfaces at runtime, not at compile time.
- The public preview limits federation to private apps installed in their owning organization.
- Two pinned versions of the token action must be maintained and kept in the action cache.
- The schema gains conditional `if`/`then`/`else` branches, which adds surface for misconfiguration.
- No live token exchange has been verified yet.
