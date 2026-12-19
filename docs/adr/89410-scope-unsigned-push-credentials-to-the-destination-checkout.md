# ADR-89410: Scope unsigned push credentials to the destination checkout

**Date**: 2026-12-16\
**Status**: Accepted

## Context

Unsigned PR pushes preserve merge commits through Git rather than the signed-commit API. A read-only checkout App token can reject those pushes even when the safe-output API App can write. Promoting a destination token to a shared credential would expose it to unrelated repositories and runtime checkout preparation.

## Decision

For an unsigned handler without an explicit handler token or fork destination, mint a safe-output checkout App token scoped to one authorized destination. Request `contents: write`, adding `workflows: write` only for the matching handler's explicit `allow-workflows` opt-in.

Resolve one eligible checkout path per repository. Use that selection for token minting, handler checkout mapping (including the workflow repository), credential preservation, and cleanup. Duplicate checkouts do not inherit the grant, and later checkouts at the same normalized path supersede earlier candidates. Authorized patterns can match a known destination, but a multi checkout must have a literal singleton allowlist. Ambiguous scopes, runtime-dependent paths, wiki checkouts, submodules, and LFS do not qualify.

Gate checkout minting on PR output and preserve optional-App guards. Keep the destination credential on that checkout only, checking effective fetch and push remote identities. Remove it immediately after handler processing with failure-safe cleanup; leave end-of-job token revocation enabled.

Resolve the shared runtime fallback independently from the destination token. A global App or PAT can still prepare a different allowed repository, including in mixed signed/unsigned jobs. API authentication, signed pushes, agent/detection permissions, and explicit token/fork precedence remain unchanged.

## Alternatives considered

- **Use the global write token everywhere.** Rejected: it broadens checkout access and can target the wrong installation.
- **Preserve credentials by repository slug.** Rejected: duplicate paths can retain different credentials, while handlers select another checkout.
- **Remove all shared fallback credentials.** Rejected: an unmapped allowed repository still needs independent authentication.
- **Elevate an entire runtime allowlist.** Rejected: the grant cannot be isolated to one destination.

## Consequences

Unsigned merge-preserving pushes need no PAT when an eligible destination App has the required installation permissions. Unrelated grants remain unchanged. Non-isolatable runtime scopes and nested authentication receive warnings rather than broader permissions.

Generated-workflow checks cover selection, fallback, optional minting, workflow-file opt-in, warnings, and cleanup. Local Git tests cover authenticated create/update pushes, duplicate checkout credentials, and remote path consistency. These offline checks do not prove live GitHub installation permissions.

## Amendment: Runtime-selected checkouts

For unsigned same-repository PR branch pushes, the safe-outputs handlers
use their existing PR API credential when the checkout manifest identifies a
`multi` checkout or a repository expression without an explicit checkout
credential or a successfully minted scoped write grant. A skipped optional
mint does not establish a grant. They verify the checkout and effective origin URLs before using the
credential, disable redirects, and leave persisted credentials unchanged even
when the push fails. The credential swap rejects LFS-enabled checkouts rather
than bypassing LFS uploads. No checkout permissions are widened and no new token
is minted. Runtime selection alone is no longer a reason for a compiler
warning; the static checkout grant and its other warnings remain unchanged.
