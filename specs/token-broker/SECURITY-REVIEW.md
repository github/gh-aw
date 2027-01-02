# Token broker security review: TLA+ findings

> [!WARNING]
> **Experimental.** These findings come from the bounded, informative model in
> this directory. See [README.md](README.md).

Checked against the server validation requirements SV-01 to SV-37 in the
[Token Broker Specification](../../docs/src/content/docs/specs/token-broker-specification.md),
Section 5.4. Findings 1 to 3 are closed by mandatory specification controls.
Finding 4 additionally depends on implementing SV-37, a SHOULD rather than a
MUST; conformance alone does not establish its mitigation. Finding 5 is outside
the broker's control and needs repository settings.

| # | Severity | Vector | Breach | Config | Mitigation |
| --- | --- | --- | --- | --- | --- |
| 1 | 🟠 HIGH | The agent poisons a persistent self-hosted runner, and the later safe-output job's OIDC token is stolen there. | `NoCredentialDisclosure` | `DiscoverPersistentRunner` | SV-36, TM-13 |
| 2 | 🟠 HIGH | Another repository calls an approved reusable workflow and receives credentials scoped to this repository. | `RepositoryBound` | `DiscoverReusableCaller` | SV-16, TM-14 |
| 3 | 🟡 MEDIUM | An in-flight exchange records its credential after revocation and survives a 204. | `InvalidationComplete` | `DiscoverInvalidationRace` | SV-28, SV-31, Section 4.5, TM-15 |
| 4 | 🟡 MEDIUM | Cleanup does not run, and the credential stays live until it expires. | `CompletionRevokes` | `DiscoverSkippedCleanup` | SV-37 (SHOULD), unconditional cleanup, short token expiry; TM-5 |
| 5 | ⚪ LOW | A GitHub App writer token makes an agent-authored pull request trigger CI, which exposes repository secrets. | `NoAgentAuthoredCI` | `WitnessAgentAuthoredCI` | SV-16, SV-17, TM-16; require approval for bot-authored PR workflows |

## Mitigations in the proposal

| # | Server (Token Broker Specification) | Client (gh-aw) | Operator |
| --- | --- | --- | --- |
| 1 | SV-36 denies runners the broker has not enrolled. | The compiler warns when a broker-enabled job selects a self-hosted runner. | Use GitHub-hosted or ephemeral runners. |
| 2 | SV-16 requires both the caller and the reusable workflow to be approved. | None needed: the request carries no scope. | Enrol callers explicitly. |
| 3 | SV-31 closes the job before revoking, and SV-28 re-checks closure atomically when recording. | Unconditional cleanup step. | None. |
| 4 | SV-37 SHOULD close and revoke on trusted job-completion evidence even without invalidation; this is recommended, not a MUST. SV-24 requires a bounded lifetime. | Unconditional job-scoped cleanup/invalidation is a MUST (Section 4.5), but may not run on runner loss. | Short token expiry is a SHOULD (Section 6.1), bounding residual exposure if cleanup and SV-37 revocation do not occur. |
| 5 | SV-16 and SV-17 deny exchanges from pull-request runs. | None. | Require approval for bot-authored PR workflows, and protect target branches. |

**Finding 4 decision (2026-12-24): MEDIUM, open residual risk.** Retain
SV-37 as a SHOULD: trusted completion evidence may be unavailable or delayed,
and mandatory revocation on receipt alone would not ensure prompt cleanup.
The SV-24 bounded lifetime limits exposure; operators should use short expiry
and implement completion-triggered revocation when reliable evidence is
available. Neither client cleanup nor the optional server control guarantees
revocation on runner loss. This decision matches SV-37 and TM-5; the modeled
`CompletionRevokes` result below is conditional on enabling `server-close`.

Rollout guidance for operators is in the Enterprise Configuration reference,
under OIDC Token Broker.

## Verification

With all mitigations enabled, including the SV-37 SHOULD (`server-close`),
`Hardened` and `HardenedPersistentRunner` pass
every invariant and `CompletionRevokes`. Ten `Broken*` negative controls each
remove one baseline control and produce the expected breach. Reproduce with
`specs/token-broker/check.sh`.

## Residual risk

- Runner attestation is maintained by the operator.
- Approving a caller workflow approves every reusable workflow it is allowed to call.
- Secrets outside the broker remain reachable from CI triggered by bot-authored pull requests.
- The model is bounded and abstracts cryptography, policy contents, egress, and expiry.
