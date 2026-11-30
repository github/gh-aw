# ADR-82465: Make Cursor and Kiro Vendor Egress Opt-In

**Date:** 2026-11-30
**Status:** Draft
**Deciders:** pelikhan (PR author; review pending)
**Pull Request:** [#82465](https://github.com/github/gh-aw/pull/82465)
**Related issue:** [#82454](https://github.com/github/gh-aw/issues/82454) (audit finding)

## Context

The native Cursor and Kiro behavior-defined engines declared their direct vendor hosts in `network.defaults` (`.github/workflows/shared/cursor.md`, `.github/workflows/shared/kiro.md`). Those defaults reached the AWF agent allow-list even when a workflow left `network.allowed` empty. Before this change:

- Cursor defaults included `api2.cursor.sh`, `agentn.global.api5.cursor.sh`, and the download host `downloads.cursor.com`. Its `provider-domains` added `api2.cursor.sh`.
- Kiro defaults included `runtime.us-east-1.kiro.dev` (via `provider-domains`), `management.us-east-1.kiro.dev`, `codewhisperer.us-east-1.amazonaws.com`, `cognito-identity.us-east-1.amazonaws.com`, `q.us-east-1.amazonaws.com`, and the download host `prod.download.cli.kiro.dev`.
- The harness downloaded and checksum-verified each pinned CLI archive from inside the agent sandbox, so the agent needed the download host in its allow-list.
- Gateway-backed engines (copilot, claude, codex, gemini) keep vendor access behind explicit `*-vendor` opt-ins. Cursor and Kiro did not follow that pattern.

Forces:

- Least privilege: an empty `network.allowed` should not silently grant vendor API, authentication, or download access.
- Compatibility: existing Cursor and Kiro workflows need a documented migration path.
- The GitHub/AWF transport baseline must stay intact.
- Issue #82454 asks for a gateway route where possible. Proxy support for these native engines has not been established, so direct access must remain as an explicit opt-in for now.

Unknowns: the roles of the Kiro `management`, `codewhisperer`, and `q` hosts have not been documented per host (issue #82454). This ADR moves them into `kiro-vendor` without per-host justification.

Related decision: [ADR-73534](docs/adr/73534-guard-behavior-defined-engine-network-defaults.md) (Draft) decided to keep Kiro's concrete API, authentication, and CLI-download hosts in engine defaults, and it rejected requiring them on every import. This ADR reverses that part for Kiro. The conflict is not yet reconciled (see Consequences).

## Decision

1. **Vendor sets.** Add `cursor-vendor` and `kiro-vendor` to `pkg/workflow/data/ecosystem_domains.json`, and move every vendor API, authentication, and inference host out of engine defaults into these sets:
   - `cursor-vendor`: `agentn.global.api5.cursor.sh`, `api2.cursor.sh`
   - `kiro-vendor`: `cognito-identity.us-east-1.amazonaws.com`, `codewhisperer.us-east-1.amazonaws.com`, `management.us-east-1.kiro.dev`, `q.us-east-1.amazonaws.com`, `runtime.us-east-1.kiro.dev`
2. **Shared transport baseline.** Add a `gh-aw-native-engine` set (`api.github.com`, `github.com`, `host.docker.internal`, `objects.githubusercontent.com`, `raw.githubusercontent.com`). Cursor and Kiro engine defaults now reference only this set.
3. **Set expansion.** `resolveEngineNetworkDomains` in `pkg/workflow/domains.go` expands ecosystem-set names found in `network.defaults`. Literal hosts pass through unchanged.
4. **Trusted CLI staging.** Each engine's CLI archive is downloaded and SHA-256-verified in a trusted `pre-agent-steps` step, staged under `$GITHUB_WORKSPACE/.gh-aw-engine-cache/<engine>/`. The harness verifies the staged archive instead of downloading it. Download hosts (`downloads.cursor.com`, `prod.download.cli.kiro.dev`) are no longer granted to the agent.
5. **Explicit opt-in.** Cursor and Kiro smoke and conformance workflows add `network.allowed: [cursor-vendor]` or `[kiro-vendor]`. Other importers opt in as needed.

## Alternatives Considered

### Alternative 1: Keep vendor hosts in engine defaults and document them

This keeps the current behavior with no migration. It was rejected because it leaves vendor access granted by default, and the audit in issue #82454 treats that as the problem to fix.

### Alternative 2: Route Cursor and Kiro through a gateway proxy now

Routing inference and authentication through a gateway, as copilot and claude do, would remove direct vendor egress entirely. It was not chosen for this change because proxy support for these native engines is unverified (issue #82454 lists it as an open investigation). It remains the long-term direction.

### Alternative 3: Remove all engine-specific network defaults

This would make every host an importer decision and maximize least privilege. It was rejected because every importer would then have to list the GitHub transport hosts too. The shared `gh-aw-native-engine` set keeps that baseline in one auditable definition.

### Alternative 4: Keep the download inside the sandbox and allow the download host

This keeps the existing harness flow but leaves a direct download grant in the agent allow-list. It was rejected because staging the archive in a trusted pre-agent step lets the agent run without that grant while the checksum check still applies.

## Consequences

### Positive

- An empty `network.allowed` no longer grants Cursor or Kiro vendor API, authentication, or download hosts to the agent.
- CLI archives are pinned and SHA-256-verified before the agent starts, and the download hosts sit outside the agent allow-list.
- Cursor and Kiro vendor access follows the same explicit `*-vendor` opt-in pattern as copilot, codex, and gemini.

### Negative

- Existing Cursor and Kiro importers that relied on default vendor access will fail until they add `cursor-vendor` or `kiro-vendor`. This is a breaking change for those importers.
- The generated allow-list for the four changed workflows drops the `defaults` set's CRL, OCSP, and Ubuntu archive hosts (visible in the lock-file diffs), because `network.allowed` is now set. Whether importers need `defaults` added explicitly is not yet confirmed.
- The pre-agent download step and staging path add maintenance. Version strings and checksums must stay in sync across the shared file and the generated harness.
- This decision conflicts with the Draft ADR-73534 for Kiro. Either ADR-73534 must be marked superseded by this ADR, or this decision must be revised to keep Kiro's concrete hosts in defaults.
- Four lock files are regenerated and must be reviewed alongside the source changes.
