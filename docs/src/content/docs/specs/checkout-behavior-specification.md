---
title: Checkout Behavior Specification
spec: true
description: Formal specification of checkout behavior across activation, agent, and safe_outputs jobs in gh-aw workflows
sidebar:
  order: 1365
---

# Checkout Behavior Specification

**Version**: 1.5.1<br>
**Status**: Working Draft  
**Publication Date**: 2026-12-20<br>
**Editor**: GitHub Agentic Workflows Team  
**This Version**: [checkout-behavior-specification](/gh-aw/specs/checkout-behavior-specification/)  
**Latest Published Version**: This document

---

## Abstract

This specification defines normative checkout behavior in GitHub Agentic Workflows for activation, agent, and `safe_outputs` jobs. It specifies credential and token precedence, `github-token` and `github-app` resolution, trial mode behavior, side-repo targeting, sparse/shallow/fetch semantics, symlink handling during sparse activation checkout, submodule cleanup semantics, and checkout-manifest behavior used by safe output handlers.

## Status of This Document

This is a working draft and may change. It describes behavior mined from the current implementation in `pkg/workflow/` and `actions/setup/js/`.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Checkout Model](#3-checkout-model)
4. [Authentication and Token Resolution](#4-authentication-and-token-resolution)
5. [Sparse, Shallow, Fetch, Symlink, and Submodule Behavior](#5-sparse-shallow-fetch-symlink-and-submodule-behavior)
6. [Trial Mode and Side-Repo Behavior](#6-trial-mode-and-side-repo-behavior)
7. [Compliance Testing](#7-compliance-testing)
8. [References](#8-references)
9. [Change Log](#9-change-log)

---

## 1. Introduction

### 1.1 Purpose

This document defines exactly how checkout is compiled and executed for:

- Activation job sparse checkouts
- Agent job checkouts
- `safe_outputs` job PR/push checkouts

### 1.2 Scope

This specification covers:

- `checkout:` parsing and merge behavior
- `actions/checkout` step generation
- Checkout credential persistence/cleanup behavior
- Token and GitHub App precedence across checkout and `safe_outputs`
- Sparse/shallow/fetch mechanics
- Symlink handling for activation sparse checkout
- Submodule credential cleanup behavior
- Trial mode and side-repo derivation behavior
- Checkout-manifest generation requirements for safe_outputs handler lookup

---

## 2. Conformance

### 2.1 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

### 2.2 Conformance Classes

- **C1 (Compiler conformance)**: emits checkout YAML conforming to Sections 3–6.
- **C2 (Runtime conformance)**: JS/sh handlers honor manifest safety, fetch behavior, and credential boundaries in Sections 4–6.

---

## 3. Checkout Model

### 3.1 Checkout Entry Parsing

`checkout:` MUST accept either a single object or an array of objects.  
Each entry MAY define: `repository` (or `repo`), `multi`, `allowed-repos`, `max-repos`, `allow-private-repos`, `ref`, `path`, `github-token` (or legacy `token`), `github-app` (or deprecated alias `app`), `detection-github-token`, `detection-github-app`, `safe-outputs-github-app`, `fetch-depth`, `fetch`, `sparse-checkout`, `submodules`, `lfs`, `current`, `wiki`, and `force-clean-git-credentials`.

`github-token` and `github-app` MUST be mutually exclusive per entry.

`safe-outputs-github-app` applies only to safe_outputs git auth/token resolution. It MUST NOT change agent/activation checkout authentication behavior.

For unsigned `create-pull-request` and `push_to_pull_request_branch` operations
(`signed-commits: false`), the compiler MUST apply the checkout-scoped
safe-output App optimization only when the checkout can be statically tied to
exactly one destination repository and a known checkout path. A named checkout
repository matching an authorized literal or wildcard pattern qualifies. A
multi checkout qualifies only when `allowed-repos` is a literal list containing
exactly one destination repository. Other runtime-resolved, expression-dependent,
or multiple-repository scopes MUST NOT be elevated. The compiler MUST NOT warn
solely because the repository is selected at runtime.
If a destination has multiple eligible checkout paths, the compiler MUST select
one path and bind its token grant, handler checkout mapping, and credential
preservation to that same path. Other paths for that repository MUST NOT inherit
the grant or preservation exemption.
An earlier checkout whose normalized destination path is overwritten by a later
checkout MUST NOT receive the grant.
The compiler MUST also withhold the grant when a later runtime-dependent path
could overwrite that destination.

The optimization MUST NOT apply when the checkout enables submodules or LFS.
In those cases, the compiler MUST leave the existing permission request
unchanged. Explicit handler `github-token`, fork head-repository/token
handling, signed pushes, agent or detection checkouts, and safe-output API
credential handling are unaffected by this optimization.

#### Runtime Repository Lists

`repo` MUST be accepted as an alias for `repository`; specifying both MUST fail.
`multi` MUST be a literal boolean and MUST default to false. Only `multi: true`
MUST enable repository-list expansion and the multi-repo restrictions in this
subsection. Neither an expression selector nor `allowed-repos` alone MUST
implicitly enable multi mode. Without multi mode, an explicit `repository` or
`repo` MUST resolve to exactly one `owner/repo` slug; empty, malformed, wildcard,
and multiple resolved slugs (including duplicates) MUST fail before checkout.
Literal lists MUST fail compilation. Runtime expression values MUST be validated
as data before `actions/checkout` in both agent and safe-output jobs.
Single-repository expressions MUST NOT require an allowlist, a non-root path
prefix, visibility preflight, private-target opt-in, or explicit App scoping.
Normal single-checkout LFS, submodule, `current`, and `wiki` support MUST remain
available. Multi-only policy fields MUST NOT activate or constrain a single
checkout; their declared types still apply.
`repository` and `repo` MUST select explicit repository names, not wildcard
patterns. Literal repository wildcards MUST fail at compile time, and wildcard
values in expression-resolved lists MUST fail at runtime. Wildcards MUST only
be used in `allowed-repos`; the allowlist MUST NOT discover or select repositories.
An entry with `multi: true` MUST expand its repository value as newline-separated
`owner/repo` slugs at runtime. List expansion MUST require a non-empty allowlist
and a literal, non-root path prefix. Each repository MUST be checked out under
`<prefix>/<owner>/<repo>`. Matching and deduplication MUST be case-insensitive.
Scoped wildcard patterns such as `owner/*` or `*/repo` MAY be used. Unrestricted
patterns such as `*` or `*/*` MUST be rejected at compile time for literal values
and at runtime for expression-resolved values.
An empty selected list MUST NOT select every allowed repository.
`allowed-repos` expressions MUST be standalone references to trusted repository
or organization variables. Caller-controlled inputs, step/job outputs, computed
expressions, and expressions embedded in literal text MUST fail compilation.

`max-repos` MUST be a positive literal integer no greater than 9007199254740991
and MUST require `allowed-repos`. Each runtime entry MUST default to a limit of
10 unique selected slugs after case-insensitive deduplication. Oversized lists
MUST fail in full before metadata requests or checkout action generation, not
truncate. Agent and safe_outputs jobs MUST enforce the same limit. Separate
runtime entries MAY have independent limits.

Before checkout, the runtime MUST verify every selected repository against the
allowlist and GitHub API metadata. Redirected canonical names MUST be checked
again. A disallowed repository MUST fail the checkout job before creating any
selected checkout and MUST be included in the agent failure issue according to
the workflow's failure-reporting settings, including safe-output checkout failures.
Runtime lists MUST reject private/internal targets by default. An entry MAY
explicitly opt in with the literal boolean `allow-private-repos: true`, which
MUST require `allowed-repos`. Expressions and non-boolean values MUST fail
compilation; malformed runtime flag values MUST fail before authenticated reads.
The opt-in MUST permit non-public targets only on private/internal hosts.
If the workflow repository is public, non-public targets MUST be rejected even
when the flag is true, regardless of the checkout credential's access.
Agent and safe_outputs jobs MUST enforce the same policy. Ordinary static
checkout behavior MUST remain unchanged. Missing or unverifiable visibility
MUST fail closed. Runtime lists MUST reject enabled submodules at compilation and
runtime regardless of host visibility, because repository-controlled submodule
URLs can bypass the repository allowlist. Generated dynamic checkout actions
MUST disable submodules. Static checkout submodule support MUST remain unchanged.
Configured follow-up fetches MUST explicitly disable submodule recursion, even
when local Git configuration enables it. Repository `.gitmodules` content MUST
remain unchanged; generated checkout/finalization steps MUST NOT initialize it.
Runtime lists MUST reject `lfs: true` at compilation and runtime regardless of
host visibility, because repository-controlled LFS endpoints can bypass the
repository allowlist. Generated dynamic checkout actions MUST disable LFS.
Existing target directories and symlinked path ancestors MUST be rejected.

Runtime lists MUST NOT support `current: true` or `wiki: true`. GitHub App auth
MUST specify its installation owner and repository scope explicitly. The agent
and safe_outputs jobs MUST use identical expanded checkout paths, and the
checkout manifest MUST record each expanded repository and default branch.
Both jobs MUST build their own manifest after checkout finalization and before
repository-targeting handlers run, independent of bounded workspace discovery.
Runtime safe-output checkouts MUST use the effective PR checkout token,
including global safe-output GitHub App authentication, while preserving
explicit per-entry credential overrides and their configured fallbacks.
Before agent execution, finalization MUST explicitly clean and verify the git
configs of every validated runtime checkout and its submodules, independent of
workspace discovery depth. Missing or unverifiable configs MUST fail closed.
Safe-output jobs MUST retain their intended authenticated-write credentials.

### 3.2 Entry Merge Rules

Entries with the same `(repository, path, wiki, multi)` key MUST merge with these rules.
Single and multi entries MUST remain distinct; an imported multi entry MUST NOT
silently turn a single entry into a repository list:

- `fetch-depth`: deepest wins (`0` wins over all)
- `ref`: first non-empty wins
- auth (`github-token` vs `github-app`): first auth wins
- runtime `allowed-repos`: first entry wins; later entries MUST NOT broaden the allowlist
- runtime `max-repos`: smallest effective limit wins, including the default for omitted values
- runtime `allow-private-repos`: logical AND; every merged entry MUST explicitly set `true`, with omitted values treated as `false`
- safe_outputs auth (`safe-outputs-github-app`): first non-empty wins
- sparse patterns: union
- fetch refs: union
- `lfs`: OR
- `submodules`: first non-empty wins
- `force-clean-git-credentials`: OR

### 3.3 Job-specific Checkout Generation

- **Activation job** MUST use a full, shallow checkout when saving a trusted base configuration snapshot, so symlink targets elsewhere in the repository are available. Otherwise it MUST use sparse checkout for `.github` and `.agents`. Both use `persist-credentials: false`.
- **Agent job** MUST generate default checkout plus additional checkouts from `CheckoutManager`, with `persist-credentials: false` by default.
- **safe_outputs job** MUST reuse the same checkout generators but set keep-credentials mode for push/fetch use and inject a `Configure Git credentials` step.

When dev mode is enabled and a work-queue job builds the gh-aw CLI from
source, activation sparse-checkout generation MUST include
`actions/setup-cli/dev` in addition to `actions/setup`. If the `safe_outputs`
job emits the dev-mode `Restore actions folder` checkout, that sparse checkout
MUST likewise include `actions/setup-cli/dev`. This preserves the local
composite action required by the CLI build post step when a later cone-mode
sparse checkout replaces the workspace sparse set.

For activation checkouts, the compiler MUST select `github.event.pull_request.base.sha` when the active event is `pull_request`, `pull_request_review`, or `pull_request_review_comment`, provided the pull-request payload exists. The expression MUST guard access to the pull-request payload by event name and nullability. Trigger detection MUST match exact names: `pull_request_target` alone MUST NOT enable this pin. On other events, including non-PR events in a mixed-trigger workflow, checkout MUST retain its existing ref (`github.sha` for the standard activation checkout or the resolved callee checkout SHA for `workflow_call`). This checkout occurs before runtime imports and skills are loaded; restoring agent configuration after the PR checkout is not a substitute for pinning activation.

When the workflow sets `on.activation-context: current`, the compiler MUST NOT emit this base-SHA pin. The activation checkout MUST then use the run's own ref: the resolved callee checkout SHA when `workflow_call` requires a callee repository checkout (inlined imports disabled, or the Copilot SDK engine), and otherwise the standard activation checkout of the run's repository at `github.sha`, which GitHub sets to the pull-request merge commit. A non-SDK workflow that declares `workflow_call` with inlined imports uses the standard checkout, so with `current` both the loaded configuration and the saved configuration snapshot come from the caller's repository and commit, not the callee's. `on.activation-context` MUST default to `base`, MUST accept only `base` or `current`, and MUST NOT affect other events. With `current`, the pull-request author controls the loaded instructions and the configuration snapshot saved for agent-job restoration, matching the trust GitHub Actions already gives the workflow file on these events.

For cross-repository `workflow_call`, activation MUST retain the same-repository checkout condition whenever its token can resolve to the repository-scoped `GITHUB_TOKEN`, including the `on.github-app.ignore-if-missing` fallback. A missing optional App credential MUST NOT cause a cross-repository checkout attempt with `GITHUB_TOKEN`.

### 3.4 Checkout Manifest

For non-default cross-repo checkouts, the compiler MUST emit a checkout manifest step.  
Runtime lookup (`find_repo_checkout`) MUST prefer manifest paths and MUST reject manifest paths that are absolute or escape workspace roots (see §7 test T-CHK-014 for compliance test coverage of this requirement).

Checkout-manifest generation MUST include enough per-checkout auth metadata to resolve default branches and safe_outputs repo targeting without relying on implicit defaults.  
The manifest (or manifest-construction env) MUST NOT persist resolved token values to disk.

### 3.5 Workspace Git-Scan Fallback

When no usable manifest entry exists for a requested `owner/repo` target, runtime lookup MAY fall back to scanning `$GITHUB_WORKSPACE` for git repositories and matching them by `remote.origin.url`. This fallback exists because repositories cloned by a `steps:` entry or a manual `actions/checkout` are absent from the manifest.

The fallback is an agent-influenced trust boundary: the agent can write anywhere under `$GITHUB_WORKSPACE`, while the safe-outputs MCP server that performs the lookup holds the GitHub token. Implementations MUST therefore satisfy all of the following:

- **Manifest precedence**: the scan MUST run only after manifest lookup fails to yield an existing, in-workspace path.
- **Scan confinement**: the scan MUST NOT descend outside `$GITHUB_WORKSPACE` and MUST NOT follow symbolic links out of it.
- **Scoped ownership trust**: the safe-outputs MCP server container runs under a uid that differs from the runner user owning workspace clones, so `git config --get` would otherwise fail git's dubious-ownership check and silently report a missing remote. The implementation MUST scope the `safe.directory` override to that single read-only invocation (for example via `GIT_CONFIG_COUNT`/`GIT_CONFIG_KEY_*`/`GIT_CONFIG_VALUE_*` on the child process environment) and MUST NOT mutate the process environment or grant process-wide trust to scanned directories.
- **Read-only discovery**: discovery MUST use only git commands that cannot execute repository-supplied programs (no hooks, pagers, filesystem monitors, or credential helpers).
- **Remote host constraint**: a scanned repository MUST be bound to an `owner/repo` slug only when its `remote.origin.url` host matches the host of `GITHUB_SERVER_URL` or `github.com`; remotes on other hosts MUST be ignored.
- **Deferred durable trust**: durable `safe.directory` trust MUST be granted only to the resolved checkout directory, after cross-repository allowlist validation, at the point where git write operations are performed.
- **Non-disclosing failure**: the not-found error MUST name the requested slug and the supported remediation (`checkout:` entry or workspace clone) without returning scanned filesystem paths to the agent.

See also Threat T7 and requirements RCR1–RCR7 in the [Safe Outputs MCP Gateway Specification](/gh-aw/specs/safe-outputs-specification/).

---

## 4. Authentication and Token Resolution

### 4.0 Compiler Error Message Requirements

When `github-token` and `github-app` are both specified on the same checkout entry, the compiler MUST reject the workflow with an error. The normative error message format is:

```
Checkout entry for '<repository>' specifies both 'github-token' and 'github-app'. These fields are mutually exclusive. Remove one of them.
```

Where `<repository>` is the `repository` field value from the checkout entry (or `"(default)"` when `repository` is unset). The error MUST be emitted as a compiler validation error (not a warning) and MUST halt compilation.

### 4.1 Checkout Entry Auth

For each checkout step, token resolution MUST be:

1. Entry `github-app` minted token (with fallback behavior if `ignore-if-missing: true`)
2. Entry `github-token`
3. Default token fallback when required by context

Top-level `github-app` fallback MUST be applied to checkout entries only when that entry has neither `github-app` nor `github-token`.

### 4.2 Activation Job Token

Activation token precedence MUST be:

1. `on.github-app` minted token; when `ignore-if-missing: true`, this resolves to `steps.activation-app-token.outputs.token || secrets.GITHUB_TOKEN`
2. `on.github-token`
3. `secrets.GITHUB_TOKEN`

### 4.3 safe_outputs PR Checkout Token

`safe-outputs.github-app` and `safe-outputs.github-token` MUST NOT be used as checkout tokens in the safe_outputs job. They govern safe_outputs operations (PR creation, push) only. Using a safe_outputs-scoped app token for checkout is unsafe when that token is scoped to a target organization that differs from the workflow repository's organization.

`resolvePRCheckoutToken` precedence MUST be:

1. Checkout target `safe-outputs-github-app` minted token (with fallback chain when `ignore-if-missing: true`)
2. `${{ secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN }}`

When safe_outputs checkout retention is enabled, checkouts without explicit
entry tokens MUST persist the resolved PR checkout token so local git
credentials match push/fetch token usage.

For unsigned `create-pull-request` and `push_to_pull_request_branch` operations,
when §3.1's static-single-destination conditions are satisfied, the compiler
MUST request `contents: write` for that destination repository, and no other
permission unless the matching unsigned handler explicitly enables
`allow-workflows: true`, which additionally requires `workflows: write`. The minted
`safe-outputs-github-app` token MUST be retained in that checkout so local
credentials match the subsequent push or fetch operation, but MUST NOT be
installed as a workspace-wide credential or as the default handler credential.
An independently configured global App or PAT fallback MUST remain available
for runtime preparation of other allowed repositories, including mixed
signed/unsigned jobs. Missing entries in the checkout mapping MUST NOT disable
this fallback.

Checkout App minting MUST use the PR checkout condition, combined with any
optional-App credential guard. A run with no PR output MUST NOT mint the
elevated checkout token. Optional-App fallback and end-of-job token revocation
MUST remain enabled.

The compiler MUST NOT apply this narrowed permission request to signed pushes,
explicit handler `github-token` configurations, fork head-repository/token
handling, agent or detection checkouts, submodule or LFS checkouts, or
safe-output API credentials. Scopes that do not meet §3.1's isolation conditions
MUST retain the existing permission behavior. The compiler MUST continue to
warn for an ambiguous checkout path, an incompatible scope on an otherwise
eligible multi checkout, or a checkout that shares credentials with submodules
or LFS.

The safe-outputs checkout manifest MUST identify entries from `multi: true`
and entries whose `repository` is an expression. It MUST distinguish explicit
checkout credentials, successful scoped App mints, and LFS-enabled checkouts
without recording credential values. For unsigned same-repository
PR branch pushes from those entries, the handler MUST follow the
[runtime checkout credential requirements](/gh-aw/specs/safe-outputs-specification/#unsigned-pushes-from-runtime-checkouts).

### 4.4 Credential Lifecycle Boundary

- Agent job checkouts MUST remove persisted credentials by default (`persist-credentials: false`).
- safe_outputs PR checkout paths MUST retain credentials
  (`persist-credentials: true`) and run explicit git remote credential
  configuration for root and sub-repo checkouts. When the static
  single-destination optimization in §4.3 applies, credential retention MUST
  remain scoped to the destination checkout and MUST NOT establish a
  workspace-wide or default-handler credential.
- Scoped destination credentials MUST be removed immediately after handler
  processing, including when processing fails. Cleanup MUST target only the
  selected checkout paths and MUST NOT remove unrelated checkout credentials.
- Credential retention MUST still verify both effective fetch and push remote
  identities, including URL rewrites and explicit push URLs.
- Agent guidance MUST state that authenticated `git fetch/pull/push` is unavailable after checkout unless refs were already fetched.

### 4.5 Credential-less Safe-outputs MCP Context

`generate_git_patch` and `generate_git_bundle` in the safe-outputs MCP server context MUST fail softly when required refs are unavailable and private-repo fetch cannot authenticate, with actionable error text directing users to add refs via `checkout.fetch`.

---

### 4.6 Detection Checkout Authentication

Detection MUST replay the recorded checkout repositories and commits. Per-entry
`detection-github-token` and `detection-github-app` are mutually exclusive and
MUST replace authentication only in detection. They MUST NOT change activation,
agent, or safe-output authentication. Omission MUST preserve existing checkout
authentication. Merged entries MUST retain the first explicit detection auth choice.

A detection-specific App MUST default to the recorded repository and
`contents: read`, without inheriting agent API permissions. Explicit App scope and
permission settings take precedence. Runtime repository-list checkouts MUST
require explicit App owner and repositories. Shared checkout credential cleanup
and token revocation behavior MUST remain in effect.

Detection App scope MUST preserve a repository name ending in `.wiki` unless the
checkout explicitly sets `wiki: true`. Declared custom-job dependencies referenced
in replay authentication MUST be resolved for both dotted and bracket notation.

Replay authentication MAY reference declared workflow-level environment values
whose expressions depend only on workflow-level contexts. Job-local variables,
step outputs, `github.job`, and job/matrix/strategy contexts MUST fail compilation unless an
independent replayable detection override replaces that authentication. Detection
MUST evaluate workflow environment declarations independently; agent changes via
`GITHUB_ENV` MUST NOT be transferred. Custom detection steps execute after checkout
and MUST NOT be treated as checkout credential producers.

## 5. Sparse, Shallow, Fetch, Symlink, and Submodule Behavior

### 5.1 Shallow and Additional Fetch

- Default shallow behavior MUST be `fetch-depth: 1` when unset.
- Additional `fetch:` refs MUST emit a follow-up `git fetch` step per checkout entry.
- Static and runtime-selected checkouts MUST check each `fetch:` pattern independently with authenticated `git ls-remote --exit-code` before fetching that pattern separately.
- A discovery exit status of `2` (no matching remote refs), or a successful discovery containing no complete ref names matching the source refspec, MUST skip only that pattern, including literal branch names and glob patterns, and MUST NOT prevent other patterns from being fetched. Suffix-only matches MUST NOT count. An unmatched pattern MUST NOT create a local ref.
- Other discovery failures and all fetch failures, including authentication and network errors, MUST fail the step rather than being treated as unmatched patterns.
- Discovery MUST use the same checkout authentication as the follow-up fetch and MUST stream ref-listing stdout without buffering the complete remote ref list.
- Expression-valued fetch patterns MUST be passed as data. Generated shell steps MUST pass them through environment variables and quoted expansions, never interpolate expression results into shell source.
- Follow-up fetch MUST mirror effective depth (omit `--depth` only when effective depth is `0`).
- Follow-up fetch MUST inject credentials via command-level `http.extraheader` and MUST NOT persist credentials to git config.

### 5.2 Sparse Checkout and Partial-clone Repair

When sparse checkout is configured, compiler-generated checkout steps MUST emit:

- `filter: 'blob:limit=1073741824'`
- a post-checkout step clearing:
  - `remote.origin.promisor`
  - `remote.origin.partialclonefilter`

This avoids blobless partial-clone behavior that would require later authenticated lazy fetches in agent contexts.

When dev mode is enabled and a work-queue job builds the gh-aw CLI from source,
any compiler-generated activation sparse checkout or dev-mode `safe_outputs`
restore checkout that replaces the sparse set MUST retain both
`actions/setup` and `actions/setup-cli/dev`.

### 5.3 Activation Symlink Handling

Activation sparse checkout path expansion MUST detect tracked or non-ignored symlinks under sparse checkout paths in the compile-time tree and include in-repo targets. The runtime ref can differ from the compile-time tree.
Resolved targets escaping repository root MUST be rejected.

### 5.4 Submodules and Credential Cleanup

`submodules` MUST accept string or boolean and compile to string form accepted by `actions/checkout`.  
When `force-clean-git-credentials: true` is set (and keep-credentials-for-push is not enabled), checkout MUST keep credentials long enough for checkout internals and then run cleanup that removes credential sections/headers from:

- `.git/config`
- `.git/modules/**/config`

Cleanup MUST complete and its credential-removal postcondition MUST be verified
before untrusted agent execution starts. Generated checkout-time and final
pre-agent cleanup steps MUST NOT ignore errors. Verification MUST reject
remaining credential helpers, HTTP authentication headers, authenticated
remote/push/rewrite URLs, and invalid or unreadable effective git configurations.
Verification MUST include referenced config files, MUST NOT log token values,
and MUST remove temporary verification snapshots before returning. No git config
files is a valid no-op; cleanup failure is not.

---

## 6. Trial Mode and Side-Repo Behavior

### 6.1 Trial Mode Checkout

In trial mode, default checkout generation MUST:

- Override repository to `trialLogicalRepoSlug` when provided
- Emit token via default GitHub token chain (`getEffectiveGitHubToken("")`)
- Keep additional fetch-step behavior aligned with non-trial mode

For safe-output environment variables, trial mode SHOULD set `GH_AW_TARGET_REPO_SLUG` to the logical trial repo when no explicit target repo is configured.

### 6.2 Side-Repo Target Derivation

Side-repo maintenance target detection MUST use checkout entries marked `current: true` with static repository slugs.  
Expression-based repositories MUST be excluded.  
Auth selection for repeated targets MUST preserve first-seen auth, except that empty auth MAY be upgraded by a later non-empty auth.

Effective side-repo token precedence MUST be:

1. side-repo target checkout `github-token`
2. side-repo target checkout `github-app` minted token reference
3. `${{ secrets.GH_AW_GITHUB_TOKEN }}`

### 6.3 `push_to_pull_request_branch` Side-Repo Checkout Resolution

The `push_to_pull_request_branch` safe-output handler MUST resolve the target checkout directory from one of three sources, evaluated in priority order:

1. `patch_workspace_path` configuration (explicit path; resolved via `resolvePatchWorkspacePath`).
2. `entry.repo` field or `target-repo` workflow config entry — triggers `findRepoCheckout` lookup.
3. `GH_AW_TARGET_REPO_SLUG` environment variable — used as a side-repo checkout hint **only when** its value (case-insensitively) differs from `GITHUB_REPOSITORY`. When the env var is set but matches `GITHUB_REPOSITORY`, it MUST be ignored and the handler MUST log a debug message explaining the passthrough.

When source 2 or 3 triggers a `findRepoCheckout` lookup, all subsequent git operations for that handler invocation (branch detection, patch generation, bundle generation) MUST operate under the resolved checkout directory (`repo_cwd`) rather than the workspace root.

When `GH_AW_TARGET_REPO_SLUG` is used as a side-repo hint (source 3), the implementation SHOULD emit an informational debug log identifying the resolved `owner/repo`.

When `GH_AW_TARGET_REPO_SLUG` is set but equals `GITHUB_REPOSITORY`, the implementation MUST emit a debug log stating that the variable is not being used as a side-repo hint and explaining why.

**Rationale**: `GH_AW_TARGET_REPO_SLUG` may be globally set in side-repo maintenance workflows for cross-repo operations other than `push_to_pull_request_branch`. Using it unconditionally as a checkout hint would misdirect branch and patch detection when the push target is the current (workflow-host) repository.

---

## 7. Compliance Testing

### 7.1 Required Tests

- **T-CHK-023**: Detection auth overrides preserve other jobs, recorded checkout scope, and cleanup ordering; App overrides default to repository contents read; workflow-level env works while unavailable contexts fail; merged and runtime-list entries preserve credential selection and scope requirements

- **T-CHK-001**: `checkout.github-token` and `checkout.github-app` mutual exclusivity validation
- **T-CHK-002**: Merge behavior by `(repository,path,wiki)` key
- **T-CHK-003**: Agent job emits `persist-credentials: false` by default
- **T-CHK-004**: safe_outputs PR checkout paths retain credentials and configure git remotes, while optimized unsigned destination checkouts do not install workspace-wide or default-handler credentials
- **T-CHK-005**: Sparse checkout emits the blob-limit filter and partial-clone reset step; dev-mode work-queue activation and safe_outputs restore checkouts retain `actions/setup-cli/dev` when the CLI is built from source
- **T-CHK-006**: Additional `fetch:` emits depth-mirrored fetch with `http.extraheader`
- **T-CHK-007**: Manifest path resolution rejects absolute/out-of-workspace paths
- **T-CHK-008**: Trial mode repository/token override behavior
- **T-CHK-009**: Side-repo target extraction and auth precedence
- **T-CHK-010**: `force-clean-git-credentials` cleanup covers `.git/modules/**/config`
- **T-CHK-011**: `checkout.safe-outputs-github-app` is the sole supported safe_outputs auth override per checkout entry
- **T-CHK-012**: safe_outputs checkout token MUST NOT use `safe-outputs.github-app` or `safe-outputs.github-token`; only `safe-outputs-github-app` (per entry) or `GITHUB_TOKEN` are permitted
- **T-CHK-013**: Checkout-manifest generation includes safe_outputs auth metadata without persisting resolved tokens; retained checkout credentials remain scoped to the checkout
- **T-CHK-014**: Checkout-manifest path resolution MUST reject paths that are absolute (e.g., `/etc/passwd`) or escape the workspace root (e.g., `../../sensitive`); rejected paths MUST produce an error and MUST NOT be used for checkout or file lookup
- **T-CHK-015**: `push_to_pull_request_branch` uses side-repo checkout from `GH_AW_TARGET_REPO_SLUG` only when it differs from `GITHUB_REPOSITORY`; emits debug log and ignores it when they match
- **T-CHK-016**: Workspace git-scan fallback reads `remote.origin.url` with a per-invocation `safe.directory` override (process environment unchanged), and ignores scanned repositories whose remote host is neither `GITHUB_SERVER_URL`'s host nor `github.com`
- **T-CHK-017**: Activation sparse checkout pins supported pull-request events to the base SHA, retains non-PR and `workflow_call` fallback refs, excludes `pull_request_target`, and preserves the same-repo guard for optional App token fallback, and omits the pin when `on.activation-context: current` is set
- **T-CHK-018**: Checkout-time and final cleanup fail closed on helper failure or residual credentials, including included config files; successful verified cleanup and the no-checkout case remain usable
- **T-CHK-019**: Runtime private/internal targets require literal per-entry opt-in and a non-public host; public hosts reject them even with opt-in, merged entries cannot broaden access, and denials reach agent failure issues
- **T-CHK-020**: Only literal `multi: true` enables lists; omitted/false mode accepts single-repository expressions without multi restrictions, rejects empty/multiple/wildcard resolved slugs before either job's checkout, and remains distinct when imports merge
- **T-CHK-022**: Unsigned `create-pull-request` and `push_to_pull_request_branch` narrow permissions only for statically identified singleton destinations; named, dynamic-singleton, dynamic-multiple, expression-variable, submodule, signed, explicit-token, and fork cases preserve the specified elevation boundary and warnings
- **T-CHK-021**: Static and runtime-selected checkouts skip unmatched literal and glob fetch patterns, including suffix-only discovery matches, without blocking matching patterns; preserve authentication and effective depth; stream discovery stdout with bounded memory; treat expression results as data; and fail on discovery errors other than status `2` or on any fetch error

### 7.2 Compliance Checklist

| Requirement | Test ID | Level | Status |
|---|---|---|---|
| Checkout parse + merge semantics | T-CHK-001, T-CHK-002 | C1 | Required |
| Agent vs safe_outputs credential lifecycle and scoped unsigned destination credentials | T-CHK-003, T-CHK-004 | C1/C2 | Required |
| Sparse/shallow/fetch semantics and dev-mode local-action preservation | T-CHK-005, T-CHK-006 | C1 | Required |
| Independent fetch patterns and unmatched-ref handling | T-CHK-021 | C1/C2 | Required |
| Manifest path safety | T-CHK-007 | C2 | Required |
| Trial and side-repo behavior | T-CHK-008, T-CHK-009 | C1 | Required |
| Submodule cleanup behavior | T-CHK-010 | C1/C2 | Required |
| Checkout-level safe_outputs auth field | T-CHK-011, T-CHK-012 | C1/C2 | Required |
| Checkout-manifest generation and scoped retained credentials | T-CHK-013 | C1/C2 | Required |
| Unsigned singleton-destination permission narrowing and exclusions | T-CHK-022 | C1/C2 | Required |
| Checkout-manifest path-escape rejection | T-CHK-014 | C2 | Required |
| `push_to_pull_request_branch` side-repo cwd resolution | T-CHK-015 | C2 | Required |
| Workspace git-scan fallback trust scoping and host constraint | T-CHK-016 | C2 | Required |
| Activation checkout ref and fallback provenance | T-CHK-017 | C1 | Required |
| Verified fail-closed credential cleanup | T-CHK-018 | C1/C2 | Required |
| Explicit private checkout opt-in and public-host isolation | T-CHK-019 | C1/C2 | Required |
| Explicit multi opt-in and single-repository enforcement | T-CHK-020 | C1/C2 | Required |

### 7.3 Safeguards

The following MUST-level norms govern credential and token safety during checkout and `safe_outputs` operations:

1. **Token write-to-disk prohibition**: `safe-outputs-github-app` minted tokens MUST NOT be written to disk at any point before the `safe_outputs` job begins its push/PR operations. Token values MUST be passed only as environment variables or via GitHub Actions secret interpolation at the step level. Any intermediate file, log entry, or env export that materializes the token value to disk MUST be treated as a security violation.

2. **Scoped permission narrowing**: The unsigned singleton-destination
   optimization MUST request permissions only for the statically identified
   destination repository and MUST NOT broaden or establish workspace-wide
   credentials. The optimization MUST be refused for runtime or
   multiple-repository scope, submodules, LFS, signed pushes, explicit handler
   tokens, fork head-repository/token handling, agent or detection checkouts,
   and safe-output API credentials. Existing permission behavior MUST remain
   in force when the optimization is refused.

3. **Manifest path rejection**: Checkout-manifest paths that are absolute or that escape the workspace root MUST be rejected before any file I/O is performed against them. The rejection MUST produce an actionable error message (see §3.4 and T-CHK-014).

4. **Credential cleanup**: When `force-clean-git-credentials: true` is active and `keep-credentials-for-push` is not, all credential-bearing git config sections MUST be removed from `.git/config` and `.git/modules/**/config` and their absence verified before the untrusted agent starts. Failure MUST block agent execution.

5. **Scan trust scoping**: The workspace git-scan fallback MUST NOT grant process-wide git ownership trust to scanned directories, and MUST NOT bind a scanned directory to an `owner/repo` slug when its remote host is neither the host of `GITHUB_SERVER_URL` nor `github.com` (see §3.5 and T-CHK-016).

---

## 8. References

### Normative References

- [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt)
- `pkg/workflow/checkout_manager.go`
- `pkg/workflow/checkout_config_parser.go`
- `pkg/workflow/checkout_step_generator.go`
- `pkg/workflow/compiler_yaml_main_job.go`
- `pkg/workflow/compiler_safe_outputs_steps.go`
- `pkg/workflow/safe_outputs_app_config.go`
- `pkg/workflow/github_token.go`
- `actions/setup/js/generate_git_patch.cjs`
- `actions/setup/js/generate_git_bundle.cjs`
- `actions/setup/js/find_repo_checkout.cjs`
- `actions/setup/sh/configure_git_credentials.sh`
- `actions/setup/sh/clean_git_credentials.sh`
- `actions/setup/sh/verify_git_credentials.sh`

### Informative References

- [Runtime repository-list checkout model](https://github.com/github/gh-aw/blob/main/specs/workflow-security/RuntimeRepositoryCheckout.tla) — bounded preflight, job-local finalization, manifest ordering, and credential-source selection.
- [Compiled workflow model](https://github.com/github/gh-aw/blob/main/specs/workflow-security/CompiledWorkflow.tla) — bounded checkout and credential-cleanup lifecycle across trusted setup, agent execution, and privileged safe outputs.
- `/gh-aw/reference/checkout/`
- `/gh-aw/reference/safe-outputs-pull-requests/`
- `/gh-aw/docs/sparseness.md`

---

## 9. Change Log

### Version 1.5.1 (Working Draft)

- **Changed**: Clarified that dev-mode work-queue source builds MUST retain
  `actions/setup-cli/dev` in activation and safe_outputs restore sparse
  checkouts; extended T-CHK-005 coverage.

### Version 1.5.0 (Working Draft)

- **Added**: Specified unsigned same-repository pull-request pushes from
  manifest-identified runtime checkouts, including `multi` and
  expression-based repository entries, using the existing pull-request API
  credential only for the push; selected checkout paths and effective fetch
  and push origins MUST be verified, redirects MUST be disabled, and original
  checkout credentials MUST be restored on failure. Static checkout-scoped App
  grants, warnings, and their existing exclusions remain unchanged.

### Version 1.4.1 (Working Draft)

- Added independent detection checkout credentials and workflow-level environment
  replay rules, with repository-scoped App defaults and T-CHK-023 coverage.

### Version 1.4.0 (Working Draft)

- **Added**: Defined scoped permission narrowing for unsigned
  `create-pull-request` and `push_to_pull_request_branch` checkouts that are
  statically tied to exactly one destination repository.
- **Changed**: Required retention of the minted checkout App token while
  prohibiting installation as a workspace-wide or default handler credential.
- **Changed**: Required warnings and unchanged permissions for runtime or
  multiple-repository scope, and prohibited optimization for submodules and
  LFS; added T-CHK-022.

### Version 1.3.5 (Working Draft)

- Added the `on.activation-context: base | current` opt-out of activation base-SHA
  pinning (default `base`), including its `workflow_call` behavior with and without
  a callee repository checkout; extended T-CHK-017.

### Version 1.3.4 (Working Draft)

- Required independent discovery and fetching of additional refs for static and
  runtime-selected checkouts, skipping only unmatched patterns while preserving
  fatal errors, authentication, depth, and bounded discovery output; added T-CHK-021.

### Version 1.3.3 (Working Draft)

- Required explicit `multi: true` for repository lists and scoped all list-only
  restrictions to that mode. Restored ordinary single-repository expressions,
  required runtime cardinality validation in both jobs, and added T-CHK-020.

### Version 1.3.2 (Working Draft)

- Required explicit `allow-private-repos` opt-in for runtime private/internal
  targets, conservative merged policy, and unconditional public-host rejection;
  added T-CHK-019 for both checkout jobs and trusted failure reporting.

### Version 1.3.1 (Working Draft)

- Required verified credential removal before agent execution and fail-closed
  cleanup errors; added T-CHK-018 for cleanup failure and residual credentials.

### Version 1.3.0 (Working Draft)

- Specified activation checkout base-SHA pinning, event and payload guards, and same-repository token fallback; added T-CHK-017.

### Version 1.2.0 (Working Draft)

- Added §3.5: workspace git-scan fallback requirements covering manifest precedence, scan confinement, per-invocation `safe.directory` scoping, read-only discovery, remote host constraint, deferred durable trust, and non-disclosing failure messages.
- Added T-CHK-016 to §7.1 and the §7.2 compliance checklist, and a scan trust-scoping safeguard to §7.3.

### Version 1.1.0 (Working Draft)

- Added §6.3: `push_to_pull_request_branch` side-repo checkout resolution requirements, covering `GH_AW_TARGET_REPO_SLUG` passthrough guard, debug-logging obligation, and `repo_cwd` scoping of all git operations.
- Added T-CHK-015 to §7.1 and §7.2 compliance checklist.

### Version 1.0.0 (Working Draft)

- Initial specification for checkout behavior in activation, agent, and safe_outputs jobs
- Added normative credential precedence and lifecycle requirements
- Added sparse/shallow/fetch, symlink, submodule, trial mode, and side-repo requirements
