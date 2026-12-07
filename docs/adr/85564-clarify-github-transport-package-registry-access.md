# ADR-85564: Share the GitHub transport baseline and document the GitHub Packages exception

- **Status:** Draft
- **Date:** 2026-12-07
- **PR:** #85564
- **Related issue:** #85496

## Context

- AWF treats bare allow-list domains as suffix rules. Allowing `github.com` for repository access therefore also permits GitHub Packages hosts such as `npm.pkg.github.com` without an ecosystem opt-in (`.github/aw/network.md`).
- Some behavior-defined engines add `github.com` even when `network.allowed` is empty, and inline Copilot threat detection does the same. Issue #85496 records this as an overlap between the GitHub transport set and package-registry hosts.
- The shared Aider, Crush, DeepSeek Harness, and Goose engine definitions each repeated the same five-host transport set: `host.docker.internal`, `github.com`, `raw.githubusercontent.com`, `api.github.com`, and `objects.githubusercontent.com`.
- The `gh-aw-native-engine` entry in `pkg/workflow/data/ecosystem_domains.json` already defines that same five-host set.
- Repository access and Goose's GitHub-hosted release download both need GitHub transport, so `github.com` cannot be removed from these sets.
- The universal LLM consumer branch of `BehaviorDefinedEngine.allowedDomains` used raw `behavior.Network.Defaults`, so alias entries were not expanded on that path.
- Unknown: whether AWF can enforce exact-host matching for `github.com`. Issue #85496 lists this as an investigation item. This PR does not establish it.

## Decision

1. Replace the duplicated five-host transport list in the Aider, Crush, DeepSeek Harness, and Goose shared engine definitions with the `gh-aw-native-engine` alias. Goose keeps its `release-assets.githubusercontent.com` entry. OpenCode's narrower set is unchanged.
2. Route the universal LLM consumer defaults through `expandAllowedDomains` so the alias resolves on that path.
3. Document the exception. For behavior-defined engines and inline Copilot threat detection, `github.com` permits GitHub Packages through suffix matching. The supported mitigation is `network.blocked: [pkg.github.com]`. It preserves repository access, takes precedence over explicit package-ecosystem opt-ins, and applies only to the agent firewall.
4. Keep `github.com` in the transport baseline. Lock in the exception and the block mitigation with tests in `domains_package_registry_test.go` and `threat_detection_firewall_test.go`.

## Alternatives Considered

1. **Remove `github.com` from the engine baselines.** Rejected. This breaks repository access and Goose's GitHub-hosted release download.
2. **Enforce exact-host matching for `github.com`.** Deferred. This needs AWF gateway or firewall support that this PR does not establish. It is investigation item 1 in #85496.
3. **Keep the duplicated per-engine lists and only document the exception.** Rejected. Four copies of the same transport set can drift independently. The alias keeps one definition.
4. **Chosen: shared alias, alias expansion on the LLM consumer path, documented block mitigation, and tests.**

## Consequences

**Positive**

- One transport definition (`gh-aw-native-engine`) feeds the four shared engine sets, so future edits happen in one place.
- The alias expands to the same five hosts removed from each file, so the effective allow-list for these engines should be unchanged.
- The GitHub Packages exception is documented, and the supported block mitigation is covered by tests.

**Negative**

- Default behavior is unchanged. GitHub Packages remains reachable for affected engines unless a workflow adds the block. The exposure is documented, not removed.
- Tests now assert the exception (`TestGitHubTransportPackageRegistryException`, `TestEngineDefaultDomainsDoNotOverlapEcosystems`). Removing the exception later requires updating those contracts.
- The first recommendation in #85496 (exact-host or narrowly scoped path) is not addressed here. Reviewers should decide whether this PR should close that issue or leave it open for follow-up.
