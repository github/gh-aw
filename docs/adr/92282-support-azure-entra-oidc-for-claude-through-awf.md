# ADR-92282: Support Azure Entra OIDC for Claude through AWF

**Date**: 2026-12-23
**Status**: Draft
**PR**: [#92282](https://github.com/github/gh-aw/pull/92282)
**Related issue**: #87224 (feature request; not an ADR)

## Context

Claude workflows configured with `engine.auth` of `type: github-oidc` and `provider: azure` still required a static `ANTHROPIC_API_KEY`. The compiler emitted a "Validate ANTHROPIC_API_KEY secret" step and listed the secret as required, so runs failed before the agent started, even when the AWF API proxy could authenticate to an Entra-protected Anthropic Messages gateway.

Forces at play:

- AWF binds cloud OIDC only to an explicitly configured Anthropic target (`engine.env.ANTHROPIC_BASE_URL`, mapped to `apiProxy.targets.anthropic.host`). It does not bind Azure tokens to the default `api.anthropic.com` endpoint.
- The existing keyless logic (`claudeSkipsStaticSecret` and the fallback-model helpers) recognised only Anthropic Workload Identity Federation (WIF) and Databricks OIDC, not Azure.
- AWF routes Claude through the Azure OIDC proxy only in a later AWF version (github/gh-aw-firewall#13074), so the compiler change depends on that runtime version.

Unknown from PR evidence: the author's documented rationale for each alternative. The alternatives below are inferred from the diff and its code comments.

## Decision

Treat Anthropic inference as keyless when all three conditions hold:

1. `engine.auth` is `github-oidc` with `provider: azure`, and tenant and client IDs are set.
2. The AWF firewall is enabled.
3. `engine.env.ANTHROPIC_BASE_URL` names an explicit host.

Implement this as one predicate, `anthropicUsesOIDC`, in `pkg/workflow/azure_oidc.go`. It combines Anthropic WIF, Databricks OIDC, and the new Anthropic Azure OIDC check. Use it in `claudeSkipsStaticSecret` and in the three fallback-model helpers in `pkg/workflow/engine_fallback_models.go`. Threat detection that inherits the engine and same-provider Anthropic fallback models follow the same rule. Other fallback providers keep their credential requirements.

Reject `provider: azure` for the Claude engine with the Anthropic provider and no `ANTHROPIC_BASE_URL` at compile time, in `validateAzureWIFEngineAuth`. Document the configuration in `docs/src/content/docs/reference/auth.mdx`.

## Alternatives Considered

1. **Keep requiring `ANTHROPIC_API_KEY` when Azure OIDC is configured (status quo).** Not chosen. The gateway is Entra-protected, so a static Anthropic key cannot authenticate, and the workflow fails before the agent starts.
2. **Accept Azure OIDC without an explicit `ANTHROPIC_BASE_URL` and bind to the default Anthropic endpoint.** Not chosen. AWF does not bind Azure tokens to the default endpoint, so the token would be unbound at runtime. The diff makes this a compile-time error instead.
3. **Add an Azure-specific condition inline at each call site.** Not chosen. The existing code repeats the WIF and Databricks condition at four call sites. The diff consolidates them into one predicate so the rule stays consistent.

## Consequences

**Positive**

- Claude workflows can run without a static Anthropic key when the gateway is Entra-protected, so no long-lived Anthropic secret is stored in the repository.
- One predicate keeps the agent job, the detection job, and the fallback-model paths consistent.
- A misconfiguration (Azure OIDC without a gateway) fails at compile time, not at runtime with an unbound token.

**Negative**

- Behaviour change: Claude with `provider: azure` and no `ANTHROPIC_BASE_URL` compiled before and now fails compilation. Those configurations could not have used Azure authentication anyway.
- Runtime depends on an AWF version that routes Claude through the Azure OIDC proxy (github/gh-aw-firewall#13074). The compiler change alone is not sufficient.
- Other fallback providers still need their own credentials, so mixed-provider configurations still require secrets.
- The Entra application setup (federated credential, API access) lives outside this repository and adds operator work.
