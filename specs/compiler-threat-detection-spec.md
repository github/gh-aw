---
title: GitHub Actions Compiler Threat Detection Specification
description: Normative requirements for compiler rules that prevent unsafe generated workflows
sidebar:
  order: 1001
---

# GitHub Actions Compiler Threat Detection Specification

**Version**: 1.0.141
**Status**: Candidate Recommendation  
**Latest Version**: https://github.com/github/gh-aw/blob/main/specs/compiler-threat-detection-spec.md  
**Editors**: GitHub Next (GitHub, Inc.)

## Abstract

This specification is the source of truth for compiler-side threat detection in GitHub Agentic Workflows (gh-aw). A conforming implementation detects unsafe generated GitHub Actions behavior before runtime and keeps rule definitions, implementations, tests, and daily review evidence synchronized.

## Status

The gh-aw maintainers revise this Candidate Recommendation using security-review and conformance evidence. Requirement keywords use [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119).

## 1. Scope and Conformance

This specification covers `pkg/workflow/`, related `pkg/parser/` and `actions/setup/` validation, compiler-generated safe-output publishing identity, host-side MCP compilation and local workflow installation boundaries in `pkg/cli/`, and the daily optimizer. It excludes runtime detection-job internals, external scanner ecosystems, and non-compiler repositories.

A conforming implementation satisfies every MUST in Sections 2–8. Rules are specification-first, secure by default, mapped bidirectionally to implementation, and auditable through version history.

## 2. Spec-to-Implementation Sync

Each version maps to the minimum compatible binary. A version change MUST update this table and any lock-file compatibility change in the same pull request. Detailed per-version changes are recorded in the [spec change log](compiler-threat-detection-changelog.md#version-history).

| Versions | Minimum gh-aw |
|---|---:|
| `1.0.60`–`1.0.141` | Unreleased |
| `1.0.44`–`1.0.59` | Unreleased |
| `1.0.40`–`1.0.43` | `v0.87.9` |
| `1.0.39` | `v0.87.9` |
| `1.0.29`–`1.0.38` | `v0.87.9` |
| `1.0.26`–`1.0.28` | `v0.87.4` |
| `1.0.23`–`1.0.25` | `v0.87.1` |
| `1.0.22` | `v0.87.0` |
| `1.0.15`–`1.0.21` | `v0.72.1`–`v0.83.6` |
| `1.0.8`–`1.0.14` | `v0.72.1` |

### Current Implementation Synchronization

The following implementation snapshot complements the detailed mapping in Section 7. Each row was verified against the frozen source and test evidence on 2026-12-29.

| Requirement area | Implementation | Test reference | Verified |
|---|---|---|---|
| Active `CTR-*` catalog and test IDs | `pkg/workflow/compiler_threat_detection_compliance_formal_test.go` | `TestFormal_RuleTestIDBijection`, `TestFormal_ActiveRuleCoverageComplete` | 2026-11-04 |
| CTR-005 custom-job detection gates | `pkg/workflow/compiler_custom_job_detection.go`, `pkg/workflow/aw/job_dependencies.go` | `pkg/workflow/compiler_custom_job_detection_test.go`, `pkg/workflow/aw/job_dependencies_test.go` | 2026-11-04 |
| Detection input provenance (Safe Outputs TDP1–TDP7) | `pkg/workflow/threat_detection_job.go`, `pkg/workflow/threat_detection_steps.go`, `actions/setup/sh/prepare_detection_inputs.sh`, `actions/setup/sh/restore_detection_activation_metadata.sh`, `actions/setup/sh/prepare_threat_detection_files.sh` | `pkg/workflow/threat_detection_job_test.go`, `pkg/workflow/threat_detection_steps_test.go`, `actions/setup/sh/prepare_threat_detection_files_test.sh`, `specs/workflow-security/check.py` | 2026-11-30 |
| CTR-006 heredoc and MCP expression boundaries | `pkg/workflow/shelltext/shelltext.go`, `pkg/workflow/mcpconfig/expression_transport.go` | `pkg/workflow/shelltext/shelltext_test.go`, `pkg/workflow/template_injection_heredoc_test.go`, `pkg/workflow/mcp_expression_transport_test.go` | 2026-11-04 |
| CTR-019 cache-memory publication | `pkg/workflow/cache_memory.go`, `pkg/workflow/cache_integrity.go` | `pkg/workflow/cache_memory_threat_detection_test.go`, `pkg/workflow/cache_access_test.go` | 2026-11-04 |
| Host-side MCP compilation | `pkg/cli/mcp_server.go`, `pkg/cli/compile_pipeline.go` | `pkg/cli/mcp_server_compile_test.go`, `pkg/cli/compile_validation_no_emit_test.go` | 2026-11-04 |
| Local workflow include installation | `pkg/cli/packages.go`, `pkg/cli/add_workflow_content.go`, `pkg/cli/add_command_orchestrator.go`, `pkg/cli/file_tracker.go` | `pkg/cli/packages_test.go`, `pkg/cli/add_workflow_dependencies_test.go`, `pkg/cli/file_tracker_test.go` | 2026-12-08 |
| Actions/AW AST lint subsets | `pkg/workflow/lint/` | `pkg/workflow/lint/rule_contract_test.go`, `pkg/workflow/lint/repository_workflows_test.go` | 2026-11-04 |
| Compiler-owned generated-step rendering and source-formatting boundary | `pkg/workflow/jobsteps/actions.go`, `pkg/workflow/jobsteps/list.go`, `pkg/workflow/jobsteps/render.go`, `pkg/workflow/actions_ast.go`, `pkg/workflow/compiler_yaml_step_conversion.go`, `pkg/workflow/compiler_yaml_step_lifecycle.go`, `pkg/workflow/compiler_yaml_runtime_setup.go` | `pkg/workflow/jobsteps/actions_test.go` (`TestSourceStepRejectsCustomWriter`), `pkg/workflow/actions_ast_test.go`, `pkg/workflow/compiler_yaml_main_job_test.go`, and the linter/build fixture coverage | 2026-12-29 |
| Proxy diagnostic privacy | `actions/setup/js/redact_cli_proxy_diagnostics.cjs`, `actions/setup/js/start_mcp_gateway.cjs` | `actions/setup/js/redact_cli_proxy_diagnostics.test.cjs`, `actions/setup/js/start_mcp_gateway.test.cjs` | 2026-11-04 |
| Secret-safe agent step-summary publication | `pkg/workflow/compiler_yaml_ai_execution.go`, `actions/setup/js/redact_secrets.cjs`, `actions/setup/js/append_agent_step_summary.cjs`, `actions/setup/sh/append_agent_step_summary.sh` | `pkg/workflow/redaction_upload_gating_test.go`, `actions/setup/js/redact_secrets.test.cjs`, `actions/setup/js/append_agent_step_summary.test.cjs` | 2026-11-11 |
| Shared runtime secret publication boundary | `actions/setup/js/redact_secrets.cjs`, `actions/setup/js/diagnostic_sanitization.cjs`, `actions/setup/js/session_artifact.cjs`, `actions/setup/js/pi_provider_error.cjs`, `actions/setup/js/pi_session_redaction.cjs` | `actions/setup/js/redact_secrets.test.cjs`, `actions/setup/js/diagnostic_sanitization.test.cjs`, `actions/setup/js/unified_session_payload.test.cjs`, `actions/setup/js/pi_provider_error.test.cjs`, `actions/setup/js/pi_session_redaction.test.cjs` | 2026-12-16 |
| Local-only runtime imports | `pkg/workflow/runtime_import_validation.go`, `actions/setup/js/runtime_import.cjs` | `pkg/workflow/runtime_import_target_policy_test.go`, `actions/setup/js/runtime_import_target_policy.test.cjs` | 2026-11-04 |
| Fork admission and checkout expansion | `pkg/workflow/filters.go`, `pkg/workflow/checkout_manager.go` | `pkg/workflow/filters_forks_test.go`, `pkg/workflow/checkout_multi_test.go` | 2026-11-04 |
| CTR-032 publisher provenance | `pkg/workflow/compiler_safe_outputs_steps.go`, `actions/setup/js/execution_provenance.cjs` | `pkg/workflow/safe_outputs_job_identity_test.go`, `pkg/workflow/maintenance/safe_outputs_job_identity_test.go`, `actions/setup/js/execution_provenance.test.cjs` | 2026-11-04 |
| Compile-time engine release cooldown | `pkg/workflow/engine_release_cooldown.go`, `pkg/workflow/engine_installation_packages.go`, `pkg/cli/compile_development.go`, `pkg/cli/compile_development_report.go` | `pkg/workflow/engine_release_cooldown_test.go`, `pkg/cli/compile_development_test.go` | 2026-12-11 |
| CTR-040 no-follow host copies and safe-output staging | `actions/setup/sh/safe_copy_lib.sh`, `actions/setup/sh/safe_copy.sh`, `actions/setup/js/durable_session.cjs`, `actions/setup/js/durable_files.cjs`, `actions/setup/js/staging_conflicts.cjs` | `pkg/workflow/safe_copy_script_test.go`, `pkg/workflow/copilot_session_copy_test.go`, `actions/setup/js/durable_session.test.cjs`, `actions/setup/js/durable_files.test.cjs`, `actions/setup/js/upload_artifact.test.cjs` | 2026-12-06 |

## 3. Threat Model Overview

Generated workflows run with elevated permissions and consume untrusted content (issues, PRs, comments, external tool output). The catalog in Section 5 groups the threats a conforming compiler MUST detect into five classes: unauthorized privilege or scope expansion, unsafe or bypassed sandboxing, injection (template, shell, or subprocess argument), unsafe output and supply-chain routes (including forged execution attribution), and compile-time drift between manifests, mappings, and the rules that reference them. Each class maps to one or more `CTR-*` rules with a stable trigger and compiler action.

Local workflow installation is a separate host-side boundary. An attacker who
controls a repository can place a workflow deep enough that an `@include`
path reads a file in that repository but, if copied relative to the workflow
destination without containment checks, writes outside it. Running `gh aw add`
on that local workflow can create an attacker-controlled file with the user's
permissions; `--force` can also overwrite an existing file. A later program
may interpret that file as configuration or code. Section 5.2.5 specifies the
local installation control; it is not a generated-workflow `CTR-*` lint rule.

Invocation decision models for `skip-if-decision` run inside the AWF agent
sandbox, not on the Actions host or in activation, detection, evals, or
conclusion. The compiler transports questions as data; the shared harness
resolves runtime files and calls the existing AWF API proxy only after
deterministic eligibility checks. Model recommendations are not authorization
or a replacement for sandbox, credential, retry, budget, or publication
controls. Section 7.11 specifies this compiler/runtime boundary and its
residual semantic-evidence risks.

The agent sandbox does not stop an agent from preparing the filesystem for a
later trusted step. The agent shares host `/tmp` and `HOME` read-write with the
runner, while `${RUNNER_TEMP}/gh-aw` is read-only to the agent but writable by
host steps. An agent can therefore plant a symbolic link where a post-agent
host step will copy its state. A link-following host copy then overwrites a
file the agent cannot write directly, such as a trusted
`${RUNNER_TEMP}/gh-aw/actions/*.cjs` module that a later secret-bearing step
loads. CTR-040 (Section 5.1.5) treats every host write derived from an
agent-writable tree as untrusted path input.

### 3.1 Externally Documented Incidents

An adversary may also intercept network traffic while possessing a formerly trusted intermediate CA private key, as in the [October 2026 eMudhra compromise](https://emudhra.we-have-a-problem.com). Such an adversary can impersonate an allowlisted HTTPS service to an unpatched client and replace both an executable and an unsigned checksum served beside it. CTR-011 authorizes destinations; it does not authenticate their operators or attest client distrust updates. CTR-002 action pins and CTR-016 manifest checks likewise do not establish remote TLS identity.

The [November 2026 Depi Security Codex disclosure](https://depi.security/blog/20261111-backdooring-codex/) chained an anyone-can-trigger issue workflow into release compromise. The steps were: a prompt injection in an issue body, shell execution inside the agent sandbox, and an escape through the runner's CoreCLR debug pipes and diagnostic socket in the host temp directory. The agent then read `ACTIONS_RUNTIME_TOKEN` and `GITHUB_TOKEN` from runner process memory and leaked them through logs. The stolen runtime token was used outside the run to write an Actions cache entry with a predictable key, which a privileged release workflow restored. In gh-aw terms, the entry point is `on.roles: all` with an untrusted trigger. CTR-005's `untrusted-roles-detection` subset (Section 7.4) rejects that combination in strict mode when threat detection is disabled, and recommends the NVX microVM runtime. The remaining steps are runtime and platform boundaries that compilation cannot establish:

- The default AWF container shares host `/tmp` with the agent and runs it under the runner UID.
- `--exclude-env` does not protect credentials held in another process's memory.
- Detection inspects agent output, not side effects that happen during the agent step.
- Cache-memory namespaces and publication gates (Section 5.1.3) do not stop a stolen runtime token from writing cache entries directly.

Workflows that publish packages or hold `id-token: write` SHOULD NOT restore caches that untrusted-trigger workflows on the same repository can write. Agent jobs SHOULD NOT hold `id-token: write`.

The [Alpha-Omega dangerous-trigger guidance](https://alpha-omega.dev/blog/de-fanging-dangerous-triggers-in-github-actions-across-an-organization/) recommends explicit GitHub Actions event allowlists, especially excluding `pull_request_target` and `issue_comment` when unnecessary. Both can be triggered by untrusted contributors in the base repository context; comment interpolation and privileged execution of PR code can expose credentials or compromise releases. CTR-008 retains its independent role and checkout enforcement. CTR-039 adds advisory comment-trigger coverage, including AW command shorthands. GitHub organization/repository event policies are external controls: operators SHOULD evaluate an explicit allowlist before enforcing it. Compilation cannot inspect or attest those policies, and a local warning or its suppression does not authorize execution.

Compiler-controlled bootstrap code uses independently provisioned release digests and HTTPS-only redirects as mapped in [security architecture §6.8](security-architecture-spec.md#68-transport-trust-and-bootstrap-integrity). The trusted setup action authenticates AWF and Copilot checksum manifests before consuming asset digests; threat-detect uses compiler-supplied asset digests, and Docker Compose uses compiler-supplied per-architecture digests. Release builds enforce the actual Go toolchain floor independently of `go.mod`. These are bootstrap/runtime controls, not a new `CTR-*` rejection of workflow network declarations. Broader executable-download enforcement remains a candidate under §5.3 until all engine/package-manager paths have independent authentication and deployment evidence. Compilation cannot attest arbitrary runner, proxy, MCP, or container trust stores; runtime inventory is diagnostic evidence, not conformance proof.

Authors can independently provision manifest digests through literal `engine.checksums-sha256` (Copilot) and `sandbox.agent.checksums-sha256` (AWF) frontmatter paired with explicit versions. The compiler validates these declarations and preserves their version binding through main, detection and eval installer generation; Copilot pins bypass trusted cache selection to ensure downloaded bytes are checked. These values authenticate checksum manifests, not individual executables or live TLS trust stores. Unsupported/custom installers and nonliteral or unbound pins are rejected rather than silently ignored.

Runtime trust boundaries inside the agent workspace are out of scope for this specification. In particular, the safe-outputs repository checkout discovery path (`actions/setup/js/find_repo_checkout.cjs`) resolves an `owner/repo` target from agent-writable workspace state; its normative controls — manifest precedence, workspace confinement, per-invocation `safe.directory` scoping, read-only discovery, remote host constraint, and deferred durable trust — are specified as Threat T7 and requirements RCR1–RCR7 in the Safe Outputs MCP Gateway Specification and as §3.5 of the Checkout Behavior Specification. A conforming compiler is not required to detect this class, because the compiler emits no generated-workflow construct that selects the checkout directory.

Safe-output invocation-context repository authorization is also a runtime control, not a compiler-detectable threat. The context resolver MUST preserve a non-empty parsed `GH_AW_ALLOWED_REPOS` as authoritative; only when it is empty MUST validated per-handler `allowed_repos` entries and exact, valid per-handler `target-repo` slugs supply fallback entries. Wildcard or malformed `target-repo` values MUST NOT widen this fallback. The normative behavior is specified in the Safe Outputs MCP Gateway Specification §3.2; it adds no `CTR-*` rule because the compiler does not generate this runtime authorization.

Secret scrubbing at runtime publication boundaries complements, but does not
replace, compiler secret-flow analysis. The
[shared runtime secret boundary](../docs/src/content/docs/specs/safe-outputs-specification.md#runtime-secret-publication-boundary)
uses common matching for available configured secrets, runtime masks, and
credential patterns. It applies to covered publication paths, not arbitrary
custom code, network traffic, or unknown secret representations. Compilation
does not prove that runtime output is secret-free.

Safe-output URL redaction is a separate runtime content control. An attacker can
place an external URL in an agent-produced Markdown link, image, HTML image
source, or autolink, potentially causing a reader or renderer to contact a
destination carrying sensitive data. Spoofed userinfo, adjacent URLs, encoded
hosts, and bracketed IPv6 spellings can cause a superficial host check to
authorize the wrong destination. The compiler supplies the effective
`GH_AW_ALLOWED_DOMAINS` and URL policy to the relevant sanitization steps;
the runtime MUST apply the [safe-output URL redaction contract](../docs/src/content/docs/specs/safe-outputs-specification.md#url-redaction).
Evidence is in `sanitize_content.test.cjs` and
`sanitize_content_url_boundaries.test.cjs`. This is not a new `CTR-*` rule:
CTR-011 governs firewall configuration, not published content, and neither
control proves an allowed host or a redirect is trustworthy. The
`allowed-or-code-region` exception deliberately permits URLs in code regions;
custom jobs and direct writes do not inherit safe-output sanitization. The
runtime control applies to recognized URL candidates in covered content, not
to arbitrary network traffic or every possible representation of a destination.

PR-branch checkout authorization in `actions/setup/js/checkout_pr_branch.cjs` is also a runtime trust control, not a compiler-detectable threat. The same-repository bot exception covers `pull_request` and `pull_request_target` `opened`, `synchronize`, `ready_for_review`, and `reopened` events with matching bot sender and actor plus equal positive runtime, PR head, and PR base repository IDs. An `edited` event may use the exception only for an explicitly `on.bots`-allow-listed actor and a `changes` object containing only a non-null object-valued `body` field, under the same identity and repository checks. `labeled` events, missing or malformed change metadata, title/base or mixed edits, and all other unsupported actions remain subject to the collaborator permission floor. For native `issue_comment`, `pull_request_review_comment`, and `pull_request_review` events, an explicitly `on.bots`-allow-listed App may bypass the collaborator check only when `sender.type` is `Bot`, the sender and matching comment or review author logins match exactly, the sender is canonically equivalent to the runtime actor (App slug or `[bot]` form), the runtime repository ID is positive, and the fetched PR head and base repository IDs both match it. A centralized `workflow_dispatch` replay may use the same narrowly scoped exception when both runtime actor fields are `github-actions[bot]`, `aw_context.command_name` is present, the propagated event type is one of those three native comment/review types, the comment/review ID is a positive canonical integer, the propagated actor is explicitly allowlisted, the runtime repository ID is positive and equals both fetched PR repository IDs, and the GitHub API verifies that the identified Bot-authored comment or review belongs to that PR and canonically matches the propagated actor. Forks, unlisted bots, unverifiable or mismatched identities, unrelated dispatches, and other actors retain the collaborator-permission check. The normative requirements are in the Security Architecture Specification, RS-05a; this control does not add a `CTR-*` rule.

Pre-activation `on.bots` allowlist admission in `actions/setup/js/check_membership.cjs` and the allowlist write fallback in `actions/setup/js/compute_text.cjs` are runtime trust controls. Allowlist matching treats App slug and `[bot]` spellings as equal, and the installation lookup reports the canonical App slug's status. A login match therefore MUST NOT authorize an actor by itself. The actor MUST be verified as a GitHub account of type `Bot`. When the webhook `sender` login equals the actor, `sender.type` provides the verification. Otherwise, including when `sender` is missing, a users-API lookup of the actor MUST return type `Bot` with the same login. When that lookup fails or does not return the matching `Bot` account, verification MUST fail closed: the actor falls through to the `on.roles` check and never receives `authorized_bot`, `bot_not_active`, or the allowlist write fallback. The installation exceptions, CTR-029 on `repository_dispatch` and the allowlisted Copilot identity on `pull_request` and `pull_request_target`, apply only after this verification. CTR-027 synchronization provenance still matches the allowlist by name and denies Bots and actors whose account type cannot be verified; an actor verified as a `User` account skips that denial and is decided by `on.roles`. The bounded model is [`specs/workflow-security/BotAllowlistAdmission.tla`](workflow-security/BotAllowlistAdmission.tla), with mapping in Section 7.20.

PR revision isolation is part of the same runtime boundary, separate from actor authorization. Checkout validates a full 40-character hexadecimal commit SHA, fetches that immutable commit from the current repository's `origin` using argument-array execution, and verifies the actual checked-out `HEAD` before reporting success or exporting an incremental-patch baseline. By default, ordinary `pull_request` events retain their event-recorded head SHA even after head movement or source-branch deletion. Label and review paths reject detected stale revision evidence; reviews and review comments bind to their `commit_id`, not a later PR head. Explicit literal `checkout.pull-request-floating-head: true` instead selects the current API head and commit count without event/review SHA or comment freshness requirements, with a non-approval warning. It does not bypass actor/fork restrictions, dispatch validation, or checkout-disable policies. Revision-bound and current-head API paths recheck the selected head after fetch. Neither a moving `refs/pull/<number>/head`, an existing local branch, nor the previous base checkout is a valid substitute for the selected commit.

Dispatch propagation in `actions/setup/js/aw_context.cjs` carries event-recorded `pr_head_sha` and the triggering comment creation/edit time; a later API read cannot reconstruct a historical approved revision. Command/label dispatch requires revision evidence unless it explicitly carries issue-comment/current-head semantics. Missing required revision evidence, malformed PR dispatch JSON or item numbers, repository mismatches, API failures, and checked-out commit mismatches fail explicitly. Propagated metadata remains subject to the existing trusted-dispatcher `actions: write` boundary; a matching SHA does not authenticate an arbitrary dispatcher or prove code safe.

Issue comments contain no historical PR head SHA. Comment commands therefore retain **current-head execution**, not approval of a revision: valid comment and PR update timestamps are required, newer PR updates produce a non-approval warning, and the resolved SHA is pinned and checked again after fetch. A timestamp comparison is not approval evidence, because unrelated activity, including the router's own status comment, also updates the PR. Manual dispatch without revision binding likewise selects the current head. Workflows requiring revision approval need a revision-bearing event or independent approval control; a comment command alone is insufficient for privileged execution of PR code.

Successful checkout does not establish that the PR is still open, authorize further effects, or recreate its remote source branch. Existing live-state checks fence obsolete safe-output effects independently, while intentionally closed-event workflows remain supported. Checkout failure stops execution; lifecycle invalidation is recorded only for a missing-ref fetch failure plus a live closure check for an originally open PR. Authentication, permission, network, unknown errors, and unavailable state evidence remain failures. Regression evidence is in `checkout_pr_branch.test.cjs`, `aw_context.test.cjs`, and `TestFormalRS05a_*`; the bounded SMT model remains an authorization abstraction, not a proof of revision freshness or live GitHub behavior. These runtime controls do not change CTR-008's trusted `pull_request_target` checkout policy or CTR-028/030's configuration provenance requirements, and add no compiler rejection or `CTR-*` rule.

Patch/bundle replacement between safe-output validation and Git application is likewise a runtime boundary, not a new compiler threat rule. Safe Outputs [PTI-001–007](../docs/src/content/docs/specs/safe-outputs-specification.md#patch-and-bundle-transport-integrity-requirements) require canonical capture, nonblocking regular-file checks, private snapshot consumption, full byte checks at application/publication boundaries, permanent integrity-error classification, registered local cleanup, and safe diagnostics. The implementation is `actions/setup/js/transport_integrity.cjs`, used by both PR handlers and their publication callbacks; evidence is mapped in the safe-output specification and [`SafeOutputTransport.tla`](workflow-security/SafeOutputTransport.tla). Artifact run/invocation provenance, schema validation, detector gating, and CTR-005 safe-output routing remain independent requirements: none proves that a mutable artifact still contains the bytes validated earlier. This amendment changes no generated workflow construct, GitHub App permission, suppression rule, or `CTR-*` identifier.

Git remote/protocol configuration in an agent-writable checkout is untrusted even when subprocess arguments are passed without shell interpolation. [GHSA-4fwp-8v7m-jhhr](https://github.com/github/gh-aw/security/advisories/GHSA-4fwp-8v7m-jhhr) reports remote-helper execution during safe-output patch generation after deletion of a remote-tracking ref. The supporting runtime contract below is distinct from the compiler threat catalog. Compilation and CTR-022 argument safety cannot authenticate agent-writable Git configuration.

**AGG-001 — Local-only generation**: Patch/bundle generation and its helper-mediated Git inspection MUST deny all transports with `GIT_ALLOW_PROTOCOL=""` and `GIT_NO_LAZY_FETCH=1`, including external helpers, file transports, and partial-clone lazy downloads. Repository configuration, caller environment, and `allow-full-history-fetch` MUST NOT relax this guard. Missing refs/objects MUST NOT trigger network recovery, unshallowing, or sparse-checkout expansion in the agent checkout. Offline object packaging MAY queue separate publisher recovery under AGG-005.

Transport denial alone does not prevent repository-configured program execution. Generation and helper-mediated inspection MUST separately disable external diff/textconv, hooks, fsmonitor, signing, and automatic maintenance. Worktree conversion commands MUST disable configured clean/smudge/process drivers without mutating repository configuration; drivers that cannot be overridden safely MUST fail explicitly. Filter discovery alone MUST NOT authorize conversion-capable staging because configuration can change between discovery and execution. Repo-memory staging MUST write raw blobs with `hash-object --no-filters` and literal index records, preserving file bytes, executable modes, symlinks, and deletions without executing conversion drivers. Configuration probes MUST NOT receive the artifact command's stdin. Filtered artifacts MUST use index-only synthesis from committed objects rather than checkout and patch replay.

Raw staging MUST pin every parent directory through descriptor-relative traversal or use an equivalently isolated snapshot. Checking parent paths before opening the final filename, even with `O_NOFOLLOW`, MUST NOT authorize reading through a concurrently replaced parent. Unsupported secure traversal MUST fail closed; outside-file bytes MUST NOT enter the agent-readable object database.

**AGG-002 — No generation authentication**: Safe-output handlers MUST NOT forward per-handler tokens into patch/bundle generation. Generators MUST NOT use an explicit token or ambient `GITHUB_TOKEN` to inject Git authorization headers. This contract does not assert that the MCP process or every child environment is secret-free; API and privileged publication credentials remain independent.

**AGG-003 — Baseline and failure preservation**: Existing local tracking refs, explicit immutable PR-head baselines, local default-branch fallbacks, and dispatch-SHA fallbacks MUST remain available where applicable, including full-mode bundles in cross-repository checkouts. Private filtered-bundle synthesis MUST preserve the source checkout's shallow boundaries, resolving metadata through `git --git-path` for ordinary and linked worktrees. Missing incremental baselines MUST fail explicitly rather than widen the diff. Failures after resolving the required generation base MUST NOT silently substitute another range or report no changes. Missing required refs/objects MUST produce checkout-provisioning guidance, including pinned generation failures. Filtered bundles MUST render recognized generator-authored `errorCode` values as fixed guidance; raw Git failure text MUST NOT become trusted guidance by resembling an authored message. Failure messages MUST omit raw Git stderr, checkout paths, and caller-supplied ref values while preserving fixed checkout and compilation guidance. Valid filtered artifacts and merge-topology behavior MUST remain unchanged.

If deferred packaging fails without queuing recovery, handlers MUST preserve the original generation error and its checkout-provisioning guidance. Enqueuing errors, including structured operation-limit guidance, MUST propagate rather than be reclassified as packaging failures.

**AGG-004 — Scoped authority and evidence**: Local-only generation MUST NOT disable separately authorized checkout or privileged publication operations. Publication recovery under Safe Outputs BGO-002–003 remains scoped to trusted handler configuration and its authorized repository, never to the agent-writable generator checkout. Generation MUST NOT persist new credentials, edit repository configuration to enforce the guard, or mutate the parent environment. Runtime regression evidence and bounded formal-model results MUST distinguish this boundary from publication, artifact-byte integrity, and release/deployment claims.

**AGG-005 — Deferred object-pack recovery**: Successful offline generation MUST remain the fast path. Eligible non-staged failures MAY export a bounded, non-thin, delta-free pack of selected locally available objects reachable from the pinned tip, without network authority. Available local baseline refs MAY exclude already-reachable objects as size hints only; hints MUST NOT authorize publisher baselines, arbitrary remote object requests, or replacement of missing agent-created bytes. Unrelated branches, tags, and unreachable history SHOULD NOT be exported. The ordinary `.patch` upload MUST carry a deterministic preview of every packed object's bytes; the `.bundle` upload MAY carry the versioned pack envelope. Queuing MUST NOT report publication success. Before any fetch or import, the publisher MUST bound and parse the pack and rederive its preview, rejecting mismatched or redacted bytes even if agent-supplied hashes agree. Checksums are integrity checks, not authorization.

After all redaction steps and before artifact upload, recovery envelopes MUST be checked against their paired previews. Changed, removed, or mismatched previews MUST prevent upload of the corresponding envelope; publisher-side rejection alone does not prevent disclosure from a downloadable artifact. This check MUST NOT weaken ordinary patch redaction or treat uploaded checksums as an authorization source.

Publisher fallback instructions MUST distinguish immutable object-pack envelopes and previews from native Git bundles and mail patches. They MUST provide separately published validated artifacts or reconstruct applicable changes from the original envelope using the publisher-resolved tip and baseline while retaining configured exclusions. Ordinary bundle/patch instructions MUST remain unchanged for the offline fast path.

Recovery MUST fetch only from the publisher-authorized HTTPS repository into a newly initialized bare repository with isolated configuration and no copied hooks, alternates, remotes, or worktree. Fetching MUST precede import of untrusted objects; subsequent inspection and regeneration MUST be offline. Recovery MUST start with the first configured treeless-fetch depth (default one), increase depth only after a successful fetch proves insufficient ancestry, pin subsequent requests to the first resolved baseline revision, and bound depth attempts and total network-operation time. Required tree snapshots MUST derive from independently fetched trusted commit headers and SHOULD NOT include intermediate historical trees. Fetch errors, including authorization failures and unsupported filtering, MUST fail explicitly without an unfiltered fallback. Required blob requests MUST be limited to identities independently read from fetched trusted trees; uploaded graph edges alone MUST NOT authorize them. Unchanged large blobs SHOULD remain unhydrated. Before marking an imported pack as promisor-backed, recovery MUST validate every uploaded commit's tree closure, allowing missing blobs only beneath trusted fetched trees or with independently verified trusted-tree membership. Native object-structure validation and strict fsck MUST remain enforced; promisor treatment MUST NOT turn missing agent-created bytes into trusted promises. Full recovery MUST derive its range from the authorized base, preserving applicable trusted same-repository dispatch baselines. Incremental recovery MUST use the triggering event's exact pre-agent head SHA and independently authorize the live PR and head repository; neither uploaded metadata nor a newer remote head may substitute for that baseline. Unsupported dynamic baselines and missing agent-created bytes MUST fail explicitly. Preview integrity, Claim scoping, exclusions, compilation notices, explicit patch transport, file protection, size limits, and publication-integrity checks MUST remain enforced. Only private captured transport bytes may be transformed; original artifact identities MUST remain checked.

All AGG-005 resource budgets MUST derive from four trusted repository variables: `GH_AW_OBJECT_PACK_MAX_BYTES`, `GH_AW_OBJECT_PACK_MAX_OBJECTS`, `GH_AW_OBJECT_PACK_TIMEOUT_MS`, and `GH_AW_OBJECT_PACK_FETCH_DEPTHS`. The documented [budget ratios](https://github.github.com/gh-aw/reference/checkout/#repository-configured-recovery-limits) MUST govern uncompressed/pack/preview/header bytes, hydration and output buffers, tree/scan entries, fetch batches, and command/network deadlines, preserving their current finite defaults. Empty bindings MUST preserve defaults; invalid, zero, noninteger, overflowing, or platform-unrepresentable settings MUST fail explicitly without value-bearing diagnostics or silent fallback. The compiler MUST forward these bindings through gateway and nested safe-outputs containers. Upload-validation steps and the publisher MUST bind their own repository values rather than trusting upload metadata or agent-written environment files. The default 64 MiB / 100,000-selected-object bound, 80 MiB pack/import bound, 128 MiB preview bound, 4 KiB total envelope-header bound, 65,536-commit maximum depth, one-million-entry tree/scan budgets, 64 MiB post-transfer hydration bound, 60-second command deadlines, 180-second network-operation deadline, 1 MiB diagnostic-output buffer, 100 MiB nested regeneration Git-output buffer, and 256-ID fetch batches remain finite policies, not a network-byte budget. Repository overrides MUST NOT relax object validation, preview completeness, baseline authority, fetch-before-import ordering, or publication policies.

Implementation evidence is `git_helpers.cjs` (`execLocalGitSync`, `stageRawGitFiles`, `hasLocalOriginRemoteTrackingRef`, and offline merge inspection), `generate_git_patch.cjs`, `generate_git_bundle.cjs`, `git_patch_utils.cjs`, and `safe_outputs_handlers.cjs`. `git_artifact_offline.test.cjs` exercises a harmless external-helper control, full/incremental patch/bundle generation, ambient and legacy explicit synthetic tokens, caller guard overrides, filtering, missing refs/partial-clone objects, and configuration/environment preservation. `git_raw_staging.test.cjs` covers filter-configuration changes between probes and staging, raw file/index preservation, and large artifact stdin. Existing Git helper, generator, integration, and handler suites cover valid local artifacts and baselines. [`SafeOutputGeneration.tla`](workflow-security/SafeOutputGeneration.tla) abstracts the generation boundary separately from [`SafeOutputGit.tla`](workflow-security/SafeOutputGit.tla), which models privileged bundle application/recovery. Neither `allow-full-history-fetch` nor publication credentials authorize fetching during agent-workspace generation. The bounded model is not a proof of Git parser behavior, arbitrary repository-config execution mechanisms, implementation refinement, or deployed remediation; no patched release is inferred from advisory metadata. This runtime remediation introduces no new compiler rejection, `CTR-*` identifier, permission grant, or lock-file schema.

`object_pack_transport.cjs` and `object_pack_transport.test.cjs` cover AGG-005 alongside both PR publishers. `object_pack_transport_git.test.cjs` exercises real packaging, fetch/import, regeneration, and application against independent trusted remotes and destination checkouts, including shallow/partial inputs, exact trees, publisher policy rejection, concurrent heads, and cleanup. The local fixture redirects only the authorized HTTPS fetch boundary; it does not verify live GitHub authentication or deployment. [`SafeOutputObjectRecovery.tla`](workflow-security/SafeOutputObjectRecovery.tla) separately abstracts fast-path publication, offline packaging, preview matching, isolated authorized fetch, exact incremental baselines, complete-object import, and ordinary publication policy. Its runner includes negative controls and reachability witnesses; executing the runner tests alone does not establish a TLC result.

The bounded generation/recovery models do not abstract descriptor-relative filesystem traversal or post-redaction artifact removal. These boundaries require implementation-level race and upload regressions; the models do not establish their correctness.

Safe-output staged-file ownership is a separate runtime access boundary. A backend container does not inherit the outer gateway's Docker user: root-owned `0600` assets on a shared mount can be unreadable by the host ZIP reader, with `0700` Claim directories adding a traversal boundary. Relaxing permissions or following agent-controlled paths to repair access can undermine the asset guards. Section 7.9 maps the runner-identity policy and its evidence. Successful staging, ownership agreement, and artifact existence do not establish content trust, detector acceptance, or completed publication. This supporting runtime contract adds no compiler threat rule.

PR merge authorization has a separate evaluation-to-mutation boundary. A head can change after checks or reviews are read, incomplete review data can resemble no objections, and agent-editable labels can be mistaken for human authorization. Section 7.7 maps the experimental `merge-pull-request` controls: workflow-owned evidence requirements, fail-closed review reads, revision-bound execution, and final revalidation. Compilation validates and transports policy but cannot establish live CI success, human intent, credential independence, or atomic freshness of every mutable gate. These controls do not replace CTR-005 routing or authorize merges to default/protected branches.

Runner proxy configuration is another runtime privacy boundary. Proxy URLs can contain credentials, while `NO_PROXY` values can disclose internal hostnames. Forwarding these values to CLI proxy and MCP gateway containers MUST NOT turn startup diagnostics into a disclosure channel. Section 5.2.2 defines the supporting runtime contract; static CTR-017 analysis does not establish its enforcement or prove arbitrary container logs safe.

Sandbox bypass includes the provenance of the agent's own configuration. On pull-request triggers the workspace holds head-branch content that the PR author controls, so agent configuration folders and root instruction files are attacker-controlled inputs until the generated job replaces them with the base-branch snapshot captured before that content was checked out.

Activation also reads workflow imports and skills before the agent job runs. Restoring agent configuration later cannot make instructions already loaded during activation trustworthy; the activation sparse checkout must select a trusted ref independently.

Copilot SDK skill registration is a runtime instruction-loading boundary, not a new compiler threat rule. The built-in driver explicitly registers only the staged workflow skill root, with ambient configuration discovery disabled in both normal and bare sessions, as described in [SDK driver §3.5](../docs/src/content/docs/specs/copilot-sdk-driver-specification.md#35-workflow-skill-registration). An absent root produces an empty explicit directory list; a root that is a file or a symbolic link, including a dangling link, causes a hard failure with `exitCode: 1` and a `session.error` event before SDK session creation. This root check neither recursively validates staged entries nor attests their provenance. CTR-028 and CTR-030 remain independent generated-workflow provenance requirements; restoring or registering a skill does not grant its instructions additional tool permissions.

Runtime shell authorization and denial-budget enforcement are likewise distinct from CTR-023, which checks whether an engine can enforce explicit bash restrictions. Under the SDK workflow allowlist, an allowed command in a chain does not authorize other segments: the permission handler requires an explicitly allowed full command or individually allowed segments. Only rejected permission requests increment the tool-denial counter; a missing skill is not itself a permission denial. Reaching the configured threshold stops inference, as specified in [SDK driver §4.5](../docs/src/content/docs/specs/copilot-sdk-driver-specification.md#45-tool-denials-guardrail-environment-variable). Prompt guidance to read staged files, name permitted alternatives, or report unavailable capabilities is recovery guidance, not authorization or a replacement for the permission handler, denial guard, sandbox, or safe-output routing.

Host-side OTLP exporter configuration is another secret-bearing trust boundary. Passing collector headers and endpoints through AWF's `--env-all` exposes collector credentials to sandboxed processes and can cause an agent CLI to export duplicate telemetry. CTR-017 covers compiler-generated exclusions for the agent, threat-detection, and evals sandboxes.

OTLP span and resource attributes are outbound telemetry sinks: a configured secret expression can disclose its resolved value to the collector even when the exporter credentials remain isolated from the agent sandbox. The Actions/AW linter reports direct secret references in authored OTLP attribute maps and secret-tainted values reaching the generated `GH_AW_OTLP_ATTRIBUTES` or `OTEL_RESOURCE_ATTRIBUTES` environment bindings, including modeled Actions environment flows. This lint subset is not a compiler rejection, cannot identify hard-coded credentials or arbitrary runtime values, and does not establish that an OTLP collector is trusted.

Safe-output body content is untrusted even when supplied to a trusted publisher. A body can contain forged reserved HTML comments, including nested, variant, or unterminated openers, or Markdown anchor markers that imitate execution provenance. Attribution can also be lost when a publisher omits markers from initial WIP bodies or uses HTML comments in PR review comments, where GitHub's API filters them out. CTR-032 requires the compiler to provide the publishing check-run identity and the runtime publisher to remove or neutralize supplied reserved markers before appending trusted execution metadata in a format retained by the destination API; missing or invalid identity fails closed.

Repository-selection expressions are runtime data, not an implicit request for repository-list expansion. Inferring multi mode from an expression or an allowlist changes authentication, visibility, path, and secondary-fetch behavior unexpectedly. CTR-033 requires explicit mode classification and generated single-selector validation. The multi-mode preflight and privileged-consumer boundary are specified by checkout behavior §3.1 and safe outputs RCR8–RCR15 and modeled in `specs/workflow-security/RuntimeRepositoryCheckout.tla`; the model does not prove parser, filesystem, or Git correctness.

An MCP caller can request host-side compilation of untrusted workflow content without being authorized to change compiler-managed files. Actor permissions and server write-tool capability are separate: an actor with repository write access cannot enable writing through a tool call. Errors, external scanner preparation, automatic fixes, update checks, and import-cache population can otherwise turn nominal validation into a write path. Section 5.2.1 specifies this boundary independently of the generated-workflow `CTR-*` catalog; [`MCPCompile.tla`](workflow-security/MCPCompile.tla) models the bounded policy and operation ordering, not a filesystem sandbox or a proof of compiler refinement.

### 3.1 Pwn-Request Coverage Boundaries

The following boundaries are informative scope clarifications, not additional compiler rules or claims that runtime mitigations have shipped. Passing compilation does not prove that every route from untrusted input to privileged execution is safe.

| Surface | Existing compiler coverage and remaining boundary |
|---|---|
| Privileged checkout and custom code | CTR-008 constrains supported `pull_request_target` checkout and role declarations; CTR-006 addresses direct template injection. Custom Git commands, third-party actions, setup/post-steps, custom jobs, and safe-output code remain trusted executable extensions with their effective job permissions, credentials, mounts, and network access. Static diagnostics are not whole-program execution proofs. `acknowledge-risk` is warning acknowledgment, not the separate `actions/checkout` `allow-unsafe-pr-checkout` opt-out. |
| Action pins and deployed locks | CTR-002 establishes immutable action references, not whether a historical pin includes later fixes. Operators retain SHA/digest pinning while updating to reviewed patched releases, recompiling, and reviewing deployed locks and authored overrides. |
| Actor and approval identity | Actor permission and bot-admission checks authorize an actor, not arbitrary dispatch-selected content or the historical PR revision inspected by a reviewer. Environment protection depends on configured reviewers and bypass rules. Revision-specific approval requires independently established approved-SHA evidence, execution of that exact commit, and freshness checks where required; resolving a current head alone does not establish historical comment approval. Runtime checkout authorization remains separate from CTR-008/027/029/030. |
| Upstream artifacts | CTR-021 scopes `workflow_run` selection; repository identity, branch matching, and producer success do not prove that producer code was trusted. Custom cross-run consumers validate producer/run/source identity and expected data schemas, stage downloads away from executable workspaces, and do not execute untrusted scripts, binaries, or install/build hooks with privileged credentials. The current-run structured safe-output handoff is not a general artifact-authenticity guarantee. |
| Hosts and caches | CTR-004 sandbox configuration and CTR-019 cache-memory gating do not attest host cleanliness or general dependency-cache provenance. One-job runner registration does not reset reused hardware, disks, Docker/DinD state, volumes, npm/pip/build/tool caches, or ambient credentials. Clean disposable execution environments, trusted-release/untrusted runner separation, network restrictions, and credential isolation remain operator controls; runner labels are not evidence of ephemerality. Actions service cache restrictions and explicit write overrides are distinct from persistent host caches. |
| External policies and opt-outs | Compiler conformance does not depend on universal platform approval. Fork-contributor approval does not protect `pull_request_target`; the [default public-repository event policy](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target#default-policy-for-pull_request_target) does not cover private/internal repositories, replace an applicable explicitly configured event policy, or provide a blanket block on `workflow_run`. Evaluate mode reports affected runs without blocking them; enforcement blocks covered runs. Check GitHub's current rollout and enforcement guidance and the effective repository/organization policy rather than assuming either mode applies. Non-strict mode, lint suppression, broader actor admission, disabled sandbox/firewall/detection, and custom mounts or credentials change the trust assumptions and require review. |
| Detection outcomes | CTR-005's clean-detection gate for ordinary downstream custom jobs remains unchanged. Built-in safe-output handlers instead follow the configured runtime policy: default `continue-on-error: true` can publish annotated reviewable outputs, convert branch pushes, and abort non-reviewable operations on threats or detector failures; `false` blocks safe outputs on these outcomes. Detector failures or invalid results mean no security verdict. Warning labels and requested changes do not replace configured merge protections. |

Operator procedures and the exact runtime warning behavior are documented in [self-hosted runner isolation](../docs/src/content/docs/reference/self-hosted-runners.md#host-isolation-checklist), [trigger authorization and approval](../docs/src/content/docs/reference/triggers.md), [cross-run artifact trust](../docs/src/content/docs/reference/artifacts.md#cross-run-artifact-trust), and [threat detection error handling](../docs/src/content/docs/reference/threat-detection.md#error-handling). Candidate compiler diagnostics for these surfaces follow Section 5.3; this clarification adds no `CTR-*` identifier or conformance test obligation.

### 3.2 REASONS Summary

#### Requirements

The normative compiler, optimizer, and conformance requirements are in Sections 4–8. This summary does not replace their MUST-level language.

#### Entities

The primary entities are stable `CTR-*` rules, generated workflow jobs and outputs, optimizer findings, implementation mappings, and their `T-CTR-*` conformance tests.

#### Approach

The specification defines security rules first, then maps each rule to compiler behavior, stable diagnostics, and deterministic evidence. Runtime boundaries that compilation cannot establish remain explicitly out of scope.

#### Structure

Section 5 contains the rule catalog and compiler-response requirements; Section 6 defines optimizer behavior; Section 7 maps implementation and evidence; Section 8 defines conformance tests.

#### Operations

`gh aw compile` validates or safely rewrites authored workflows. The daily optimizer reviews coverage and reports either a pull request or an explicit no-op, subject to Section 6 safeguards.

#### Norms

Requirement keywords follow RFC 2119 and RFC 8174. Conformance requires every applicable MUST in Sections 2–8, while a test or bounded model supports only the behavior it actually exercises.

#### Safeguards

The catalog is secure by default, preserves explicit runtime and deployment boundaries, and does not treat successful compilation, a clean lint result, or a bounded model as proof of whole-program safety. See Section 3.1 for uncovered runtime trust boundaries.

#### Summary

Use Sections 5–8 as the normative source and Section 7 as the implementation/evidence index. The current source snapshot and its verification dates are recorded in Section 2.

## 4. Governance and Responsibilities

Maintainers own the rule catalog, its implementation mapping, and its test coverage; the daily optimizer (Section 6) reviews new candidate threats and reports coverage gaps. Every rule addition, deprecation, or mapping change MUST be reviewed against this specification in the same pull request that changes the implementation, per the Spec-to-Implementation Sync table in Section 2.

## 5. Rule Model and Requirements

Each rule has a stable `CTR-*` ID, threat class, trigger, compiler action, diagnostic, implementation mapping, and test.

### 5.1 Core Rule Catalog

- **CTR-001 Privilege Escalation**: Reject unauthorized generated-job write permissions. `id-token: write` MUST be exempt from repository-write rejection because it permits OIDC token issuance, not repository modification. Its audience and cloud-provider trust-policy reminder MUST be informational, MUST NOT increment the compiler warning count, and MUST NOT by itself fail warnings-as-errors validation. Missing required OIDC permissions and invalid `id-token: read` declarations MUST still be rejected.

  Compiler-managed create-token wiring MUST recognize a minting step only when both `id: create-token` and a `uses` reference to the official `actions/create-github-app-token` action are present. Third-party actions and similarly named action references MUST NOT trigger automatic `id-token: write` grants or minted-token rewriting. Explicit job/workflow `id-token: none` and `safe-outputs.id-token: none` opt-outs MUST remain effective.
- **CTR-002 Unpinned Action Integrity**: Reject unpinned action references in strict contexts. The supplementary `impostor-commit` lint MUST warn, not reject, when a github.com containment check identifies a full-SHA action or reusable-workflow pin outside the referenced repository's branches and tags. Unknown results MUST NOT produce findings; this best-effort check does not establish provenance for unchecked pins.
- **CTR-003 Unsafe Tool Scope Expansion**: Reject or warn on policy-violating wildcard or overbroad tool scope.
- **CTR-004 Sandbox Bypass Configuration**: Reject generated configuration that disables required sandboxing.
- **CTR-005 Unsafe Output Route**: Reject direct write paths that bypass safe outputs. When threat detection is enabled, custom jobs MUST run before the agent or after successful, clean detection as specified in Section 5.1.2, except for a contract-validated job with `detection-gate: status-only`; custom jobs MUST NOT consume agent results through a route that bypasses detection.
- **CTR-006 Template Injection**: Prevent user-controlled expressions from remaining directly embedded in executable shell text, including expanding heredoc bodies, through environment-data extraction or validation rejection. Heredoc exemptions and generated MCP configuration MUST satisfy Section 5.1.4.
- **CTR-007 Markdown Content Security**: Detect unsafe external markdown, including obfuscation, scripts, and social engineering.
- **CTR-008 Pull Request Target Safety**: For `pull_request_target`, strict mode MUST warn about elevated permissions and secret access unless `on.pull_request_target.acknowledge-risk` is `true`. This acknowledgment suppresses only that warning; it MUST NOT authorize a checkout or suppress checkout diagnostics. If `on.roles` is `all` or `read`, or a role list contains either value, the compiler MUST reject the workflow in strict mode regardless of checkout configuration, trigger-risk acknowledgment, or feature flags. In non-strict mode, this role combination MUST produce a security warning unless `features.dangerously-allow-roles-read-and-pull-request-target` is explicitly set to boolean `true`. This feature flag suppresses only the role-combination warning; it MUST NOT affect strict-mode rejection or other `pull_request_target` trigger and checkout diagnostics. An explicit `checkout: false` is accepted. Otherwise, every configured checkout MUST independently use either the supported base-repository/base-ref form or an exact, case-sensitive literal repository/ref pair in `on.pull_request_target.allowed-checkouts`. The allowlist path MUST reject expressions, wildcard refs, `refs/pull/...` refs, wiki checkouts, and omitted external refs. Neither the base-checkout nor allowlist path may accept any non-empty `fetch` value. An omitted checkout configuration is not equivalent to explicit `checkout: false`. In strict mode an unsafe checkout MUST be rejected; in non-strict mode it MUST produce a warning.
- **CTR-009 Shell Expansion in Safe-Outputs**: Reject dangerous shell expansion in safe-output scripts.
- **CTR-010 Expression Safety Allowlist**: Reject unauthorized GitHub Actions expressions and expressions containing any JavaScript line terminator (LF, CR, U+2028, or U+2029), including before or after expression content. At compile time, report line-break violations separately and render rejected expressions on one line.
- **CTR-011 Network Firewall Configuration**: Reject missing firewall prerequisites and strict-mode wildcard domains.
- **CTR-012 Safe-Outputs Wildcard Push Scope**: Warn for unconstrained wildcard PR-branch pushes.
- **CTR-013 Argument Injection via Package/Image Names**: Reject hyphen-prefixed package and image names before subprocess use.
- **CTR-014 Supply Chain Attack via Install Scripts**: Warn, or reject in strict mode, when Node install scripts are enabled.
- **CTR-015 Allowed Label Glob Scope**: Reject bare `*` safe-output allowed-label patterns.
- **CTR-016 Compile-Time Manifest Drift**: Reject new restricted secrets or action references absent from an existing manifest.
- **CTR-017 Secret Leakage via Environment Variables and Telemetry**: Warn, or reject in strict mode, for uncontrolled secret-expression placement. The Actions/AW linter MUST report secret-tainted values configured as OTLP span or resource attributes, including modeled Actions environment flows, without reproducing the values in diagnostics. This lint check is advisory and does not prove the absence of hard-coded credentials or arbitrary runtime disclosures. When OTLP is enabled and the effective AWF version supports `--exclude-env`, generated agent, threat-detection, and evals AWF invocations using `--env-all` MUST exclude `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS`, and `GH_AW_OTLP_ENDPOINTS`. These values MUST remain available to host-side exporters. Bundled threat detection and evals execution MUST preserve the exclusions. Workflows without OTLP MUST NOT gain these OTLP-specific exclusions unless independently required by another exclusion policy.
  Compiler-generated universal-consumer Copilot credentials MUST remain provider-scoped; OpenAI-compatible client placeholders MUST follow the startup/sandbox boundary in Section 7.6. This is a generated-configuration requirement, not an additional authored-source lint diagnostic.

  Compiler-generated agent step-summary publication MUST execute only when the workflow's secret-masking success condition succeeds, while retaining `always()` semantics for prior-step outcomes. The redaction implementation MUST fail closed on permission-denied scan errors and summary-symlink unlink failures. The summary publisher MUST use the shared Linux descriptor-relative, no-follow guarded reader; accept only isolated regular files no larger than 10 MiB; preserve missing and empty files as no-ops; and fail closed for unsupported, replaced, symlinked, or non-regular files. These controls MUST NOT weaken existing secret-redaction, publication, or failure-gating obligations.

  The `overprovisioned-secrets` Actions/AW lint rule MUST reject computed secret names such as `secrets[inputs.name]` in Actions-only, strict AW, and non-strict AW lint. Secret references MUST name each secret explicitly, such as `secrets.NAME` or `secrets['NAME']`. Selector expressions MUST still be inspected for whole-context exposure, including selectors reached through `fromJSON(toJSON(secrets))`. AW lint MUST inspect runtime credential fields including `on.github-token`, `tools.github.github-token`, safe-output tokens and environments, MCP server environments and headers, and checkout credentials. It MUST NOT treat frontmatter comments, prompt text, or grader code as executable credential fields. Whole-context expressions such as `toJSON(secrets)` and wildcard projections, and authored remote reusable-workflow `secrets: inherit`, MUST be errors under strict AW policy and warnings for non-strict AW or Actions-only inputs. Authored local reusable-workflow inheritance MUST remain a warning; the compiler-generated call-workflow fallback exception remains unchanged. Accepting a literal reference MUST NOT authorize disclosure or weaken independent credential-placement, prompt-binding, and secret-leak controls.
- **CTR-018 Version Integrity Bypass**: Warn, or reject in strict mode, for `check-for-updates: false`.
- **CTR-019 Cache-Memory Integrity Enforcement**: When detection is enabled, separate agent cache access from cache-memory publication and require successful agent and detection jobs plus explicit detector acceptance before publication, subject to the compatibility boundaries in Section 5.1.3.
- **CTR-020 Conditional Import Security**: Reject `imports` entries containing `if`.
- **CTR-021 Workflow Run Trigger Branch Scope**: Warn, or reject in strict mode, for unscoped `workflow_run`; always reject missing `workflows`.
- **CTR-022 Git Subprocess Argument Injection**: Reject unsafe remote ref/path arguments before invoking Git.
- **CTR-023 Bash Command Allowlist Illusion**: Reject explicit bash restrictions for engines that cannot enforce them.
- **CTR-025 Framework Self-Prompt Misattribution**: Strip only a leading framework `<system>` block before analysis.
- **CTR-026 Generated Job Timeout Expression Injection**: Reject non-positive or expression job timeout values.
- **CTR-027 Allowlisted Bot Synchronization Provenance**: Deny bot-driven PR synchronization when the actor differs from the PR author unless the bot is explicitly allowlisted and active, the PR is from the base repository, the PR author satisfies the configured roles, and the actor is not Dependabot.
- **CTR-028 Agent Configuration Restore Provenance**: For pull-request triggers, emit the base-branch restore of every engine's agent configuration folders and root instruction files after the PR checkout and before any generated step that installs agent content or executes the agent.
- **CTR-029 Repository Dispatch App Authorization**: On `repository_dispatch`, authorize a GitHub App that is explicitly listed in `on.bots` and verified as a `Bot` account when the collaborator lookup conclusively reports it absent; deny non-allowlisted actors, lookup failures, and App actors on every other trigger, except the allowlisted Copilot identity on `pull_request` and `pull_request_target` (Section 7.20).
- **CTR-030 Activation Checkout Provenance**: For `pull_request`, `pull_request_review`, and `pull_request_review_comment` events, emit an activation sparse checkout pinned to `github.event.pull_request.base.sha`, guarded by event name and pull-request payload presence. Match trigger names exactly so `pull_request_target` does not opt into this rule. Workflows that set `on.activation-context: current` opt out and use the run's own ref; the default `base` keeps the pin. The opt-out lets pull-request authors supply activation instructions and is an explicit author decision, not a compiler default. Other events retain their existing checkout ref (including the resolved callee SHA for `workflow_call`); cross-repository `workflow_call` checkout remains same-repository-only when activation authentication can fall back to `GITHUB_TOKEN`.
- **CTR-031 Private-to-Public Flow Opt-Out**: Reject `tools.github.private-to-public-flows` in strict mode in both its blanket and server-list forms; in non-strict mode, emit a security warning because the opt-out can expose private data through public Actions logs or agent-controlled public destinations.
- **CTR-032 Safe-Output Execution Provenance Spoofing**: Generated built-in, custom, maintenance, and activation-time publishers MUST receive `job.check_run_id` only in the publishing step. Before publishing issue, pull request, comment, or discussion bodies, runtime publishers MUST replace supplied `gh-aw-execution` and `gh-aw-agentic-workflow` markers—including nested, variant, and unterminated comment forms and Markdown anchor forms—with trusted versioned execution metadata. Every issue comment, pull request description, and pull request review comment MUST remain traceable to the workflow run ID that created it, using the destination-specific marker contract in Section 5.1.1. Missing or invalid provenance metadata MUST fail closed.
- **CTR-033 Explicit Checkout Expansion**: Only literal `checkout.multi: true` MUST enable repository-list expansion. Non-boolean mode values MUST fail compilation. With multi omitted or false, selectors MUST retain ordinary single-checkout behavior without list-only restrictions; literal lists MUST fail compilation, and generated agent and safe-output checkout steps MUST validate expression values as exactly one `owner/repo` slug before `actions/checkout`. Empty, malformed, wildcard, and multiple values, including duplicate slugs, MUST fail closed. Expressions MUST be passed through environment data, not executable script text. With multi enabled, the compiler MUST require a trusted scoped allowlist and literal non-root prefix and reject LFS, enabled submodules, `current`, `wiki`, and implicitly scoped Apps as specified by checkout behavior §3.1. Entries MUST NOT merge across modes, and neither mode MUST widen safe-output write authorization.
- **CTR-034 Pull Request Fork Admission**: For `pull_request`, the compiler MUST always admit same-repository PRs. If `on.pull_request.forks` is omitted or an empty pattern list, fork PRs MUST be denied. String/list repository patterns MUST admit matching forks, and `*` MUST admit all forks. An `author-association` list MUST admit a fork PR when `github.event.pull_request.author_association` is a member of that explicit list; no association is implicit, and an empty list MUST admit no forks. The compiler MUST validate association values against GitHub's uppercase author-association enum: `OWNER`, `MEMBER`, `COLLABORATOR`, `CONTRIBUTOR`, `FIRST_TIMER`, `FIRST_TIME_CONTRIBUTOR`, `MANNEQUIN`, and `NONE`. The filter MUST NOT change GitHub Actions permissions, secret availability, or other trust controls, and MUST NOT filter non-`pull_request` events.
- **CTR-035 Safe-Output Minted Token Reuse**: Authored `safe-outputs.steps` run after the compiler mints write-scoped GitHub App tokens for safe-output handlers. The Actions/AW linter MUST report any authored step field that references a `steps.<id>-app-token` or `steps['<id>-app-token']` output not declared by an authored safe-output step. Authored steps that need GitHub writes SHOULD mint a dedicated least-privilege token.
- **CTR-036 Safe-Output Environment File Mutation**: Writes from authored safe-output steps to `GITHUB_ENV` or `GITHUB_PATH`, in `run` scripts or via `core.exportVariable`/`core.addPath` in `actions/github-script`, persist into later handler steps that hold write tokens. The Actions/AW linter MUST report them; step-level `env` and `GITHUB_OUTPUT` remain accepted.
- **CTR-037 Safe-Output Credential-Persisting Checkout**: An authored safe-output `actions/checkout` step that omits `persist-credentials: false` replaces the workspace and git credentials prepared for handlers. The Actions/AW linter MUST report it.
- **CTR-038 Safe-Output Handler Input Tampering**: Handlers apply agent output and patch files under `/tmp/gh-aw` (including `GH_AW_AGENT_OUTPUT`, `GH_AW_SAFE_OUTPUTS`, and `RUNNER_TEMP`/`runner.temp` `gh-aw` paths) after threat detection. The Actions/AW linter MUST report authored `run` scripts that redirect into, `tee`, edit in place, remove, truncate, move, or copy onto those paths.
- **CTR-039 Privileged Comment Trigger Exposure**:
  - **Scope**: The default Actions/AW `dangerous-triggers` linter and lint-enabled compiler MUST correlate `issue_comment`, `pull_request_review`, and `pull_request_review_comment`, including AW `slash_command` and `command` shorthands, with actor admission and `tools.github` integrity filtering in strict and non-strict mode. Analysis MUST retain authored centralized command triggers alongside generated `workflow_dispatch` without duplicating inline command expansions.
  - **Actor admission**: AW comment findings MUST require both broadened effective `on.roles` (`all`, `read`, or `triage`) and weak filtering. Omitted roles use the protected `admin`, `maintainer`, and `write` defaults; these defaults and explicit trusted-only roles, including `maintain`, MUST suppress the comment finding. Compiler analysis MUST use resolved tools and effective roles, including imports and dry-run admission overrides (retain only `admin`, `maintainer`, or `maintain`; default to `admin`, `maintainer` if none remain). Standalone AW analysis MUST NOT infer imported policy or repository visibility; standalone Actions MUST NOT inherit gh-aw role defaults without AW policy.
  - **Integrity filtering**: Weak filtering means explicit `min-integrity: none` or `unapproved`, or `lockdown: true` overriding configured guard-policy fields (`allowed-repos`, `min-integrity`, `blocked-users`, `trusted-users`, or `approval-labels`). Standalone lint analysis also recognizes legacy `repos` as an authored guard field; the compiler rejects that unsupported field. Explicit `approved` or `merged` without that override, or `tools.github: false`, MUST suppress the comment finding. Missing thresholds, unresolved imports, absent tool policy, string GitHub shorthand, and bare lockdown without configured guard fields MUST remain unknown, not evidence of weak filtering: public repositories can apply approved filtering automatically. Explicit thresholds MUST be validated before considering lockdown overrides. `integrity-proxy: false` MUST NOT be treated as disabling MCP gateway filtering.
  - **Diagnostics**: Malformed modeled roles and tool policy MUST fail explicitly without reproducing values. Concise diagnostics with structured hints or a rule-reference link MUST cover trusted role admission, approved/merged filtering, data-only comment handling, trusted code execution, and external event-allowlist review. Lockdown remediation MUST require disabling lockdown before approved/merged policy takes effect. AW-backed findings MUST use authored AW origin paths so field-scoped suppressions apply in compilation and companion-lock lint; graph-only findings MUST retain Actions paths.
  - **Independent target warning**: The rule MUST report `pull_request_target` as a CTR-008 advisory warning on standalone Actions and AW inputs, including non-strict AW. Literal AW `on.pull_request_target.acknowledge-risk: true` suppresses only that trigger warning. Compilation MUST deduplicate it only when the equivalent validator warning was actually emitted, not merely because strict mode or an AW document is present. The validator's emission marker MUST reset on entry and be set only after a successful warning write; warning-write errors MUST remain explicit.
  - **Non-changes**: Checkout disablement and target-risk acknowledgment MUST NOT suppress an applicable comment warning. Integrity filtering controls GitHub tool inputs, not event admission, raw scripts, or checkout safety; trusted actor admission does not attest unrelated tool-content integrity. Credential availability depends on event and job configuration, so review triggers MUST NOT be described as unconditionally granting fork PRs write tokens or secrets. These diagnostics MUST NOT change generated triggers, permissions, runtime authorization, or independent rejection controls. Field-scoped suppression and lint disablement remain available; neither proves safety nor changes GitHub event policy.

- **CTR-040 Host Copy Link-Following from Agent-Writable Trees**: Compiler-generated host steps that run after the agent MUST NOT copy, move, or create files through directory entries the agent could have planted. Every such copy whose source or destination is in an agent-writable tree MUST use the no-follow copy helper or an equivalent runtime guard. The trees are `/tmp` (including `/tmp/gh-aw`), the runner `HOME`, and `${RUNNER_TEMP}/gh-aw/safeoutputs`. Section 5.1.5 specifies the contract.

CTR-035 through CTR-038 are lint-only guards against accidental misuse by trusted authored steps; they are not a sandbox. Findings MUST be errors under strict mode and warnings otherwise, and MUST NOT include script values.

### 5.1.1 Creating-Run Marker Contract (CTR-032)

The compiler MUST supply trusted runtime identity to every publisher of issue comments, pull request descriptions, and pull request review comments. The persisted body MUST contain a machine-readable marker with the creating run's positive integer `GITHUB_RUN_ID` as `run_id` and its repository-qualified Actions URL as `run_url`. Cross-repository outputs MUST identify the originating workflow run, not a run in the destination repository. Run identity MUST come from the trusted publishing environment, never from agent-supplied body text.

| Destination | Required marker syntax |
|---|---|
| Issue comment or pull request description | HTML comment: `<!-- gh-aw-execution: <versioned execution metadata JSON> -->` |
| Pull request review comment, including a reply | Markdown anchor/reference definition: `[gh-aw-execution]: # "<percent-encoded versioned execution metadata JSON>"` |

In the table, angle-bracketed text denotes the serialized metadata payload, not literal marker content. The Markdown marker MUST encode the same versioned metadata as the HTML marker. It MUST occupy its own line, and its payload MUST be percent-encoded so quotes, newlines, or delimiters cannot alter the reference definition. Consumers MUST decode and validate the payload before using it. Publishers MUST NOT rely on HTML comments for review-comment provenance because GitHub's API filters them out.

Markers MUST be present on the first API publication, including activation-time WIP resources, fallback issue comments, individually created or buffered review comments, and review-comment replies. A marker on an enclosing review body does not satisfy the requirement for each individual review comment. Custom, disabled, or empty visible footers MUST NOT suppress the marker. Publishers MUST remove or neutralize forged reserved markers in both HTML and Markdown forms before appending trusted metadata; a visible generated-by link alone is not a substitute.

Conformance tests MUST simulate destination API filtering and inspect the stored or returned body, not only the outgoing request. Each covered item MUST retain a decodable marker whose `run_id` and `run_url` match the creating run, including cross-repository, footer-disabled, initial-WIP, reply, buffered-review, and forged-marker cases.

### 5.1.2 Custom-Job Detection Gates (CTR-005)

When a detection job exists, the compiler MUST inspect the final dependency graph after built-in augmentation and typed output-derived dependency lowering. Every authored custom job MUST either be a transitive prerequisite of `agent` or depend transitively on `agent` or `detection`. Unordered jobs and custom jobs between `agent` and `detection` MUST be rejected. Transitive paths through other custom jobs or compiler-owned post-agent jobs MUST NOT bypass this policy.

For each downstream custom job, including reusable workflow calls, the compiler MUST add a direct `detection` dependency and an outer condition requiring both `needs.detection.result == 'success'` and `needs.detection.outputs.detection_success == 'true'`. Any authored condition MUST remain conjunctive with this gate; `always()`, `failure()`, `cancelled()`, and alternative `||` branches MUST NOT bypass it. Invalid or interpolated conditions that cannot be safely wrapped as one Actions expression MUST be rejected. Failed, cancelled, skipped, or missing detection results and warn-mode findings MUST block the custom job, even when the detection job itself succeeds. Upstream custom conditions MUST remain unchanged.

An authored downstream custom job MAY set `detection-gate: status-only`. The compiler MUST validate that it has no `actions/download-artifact` step or opaque reusable-workflow call; no expression reference to outputs of `agent`, `detection`, any custom job, or any other job not itself gated on detection; and no `GH_AW_AGENT_OUTPUT` or agent/safe-output file path in job/step `env` or `run`. `needs.<job>.result` references are allowed, as are outputs from compiler-owned jobs that are themselves gated on detection, including `safe_outputs`. If validation succeeds, the compiler MUST retain the authored `if` unchanged while adding a direct `detection` dependency, without adding the outer clean-detection condition. A job using this option MUST NOT have dependent custom jobs. The `custom-job-detection` linter MUST report contract violations and MUST NOT diagnose a valid `always()` condition on such a job as a detection bypass. When detection is disabled and no detection job is generated, these additional ordering and gating requirements do not apply.

The detection job's own inputs are a separate boundary. Safe Outputs [§10.7 TDP1–TDP7](../docs/src/content/docs/specs/safe-outputs-specification.md#107-threat-detection-input-provenance) require the compiler to take workflow intent and metadata only from the activation artifact, stage deferred runtime values as untrusted inputs, fail closed when staged intent does not match the activation prompt, gate the detector and default-condition custom detection steps on successful preparation, and leave intent unavailable when no activation job is emitted. The detector MUST NOT read intent from the agent artifact. [`CompiledWorkflow.tla`](workflow-security/CompiledWorkflow.tla) checks this as `DetectionIntentProvenance`, with the `agent-intent` negative control.

[`StatusOnlyJob.tla`](workflow-security/StatusOnlyJob.tla) models detection completion, the status-only continuation, and the abstract no-agent-data contract. It is bounded policy evidence and does not prove the completeness of Actions expression parsing or artifact/access validation.

The compiler MUST reject creation of an authored custom job under a reserved built-in name when that built-in job does not exist; supported customization of an existing compiler-generated job remains available. An authored job using a maintenance-job name MUST NOT gain a compiler exemption solely from that name.

The Actions/AW `custom-job-detection` linter MUST check transitive ordering, require a direct detection dependency for downstream custom jobs, and prove detection job success on every runnable branch when status functions override implicit success. The linter checks the supplied graph and conditions; the compiler independently enforces the stronger clean-output gate. AW-only analysis MUST NOT claim resolved-import coverage. Actions analysis MUST require both `agent` and `detection` jobs, so ordinary CI detection jobs do not activate this policy. Without companion source, standalone Actions analysis uses the shared compiler-owned name policy, including generated state-push and memory-maintenance jobs; this classification is not proof of job provenance. Source-backed analysis MUST distinguish authored jobs from compiler-generated maintenance jobs.

### 5.1.3 Cache Access and Publication (CTR-019)

When detection is enabled and GHES compatibility mode is disabled, the compiler MUST emit `cache-mode: read` on the agent job unless parsed, nonempty frontmatter dependency-cache entries require the platform's trigger-scoped default token. An empty list (`cache: []`) MUST NOT activate this exception. Publisher and dependency-save guards MUST allow only `push`, `workflow_dispatch`, `repository_dispatch`, `delete`, `registry_package`, `page_build`, `schedule`, and merge-ref-isolated `pull_request`. Every other event, including `issues`, `discussion`, `discussion_comment`, missing events, and unknown future events, MUST fail closed. Dependency caches MUST select restore-only actions outside this allowlist and combined restore/save actions inside it. This MUST work in mixed-trigger workflows, reusable workflows using the original caller's runtime event, and expression-controlled detection. `workflow_call` itself MUST NOT grant cache writes. Allowed dependency-cache saves are intentionally not detection-gated; the agent retains direct cache-write capability on those events. Selecting a restore-only action alone does not restrict the job's scoped cache token.

Writable cache-memory entries MUST use a separate publisher requiring `needs.agent.result == 'success'`, `needs.detection.result == 'success'`, and `needs.detection.outputs.detection_success == 'true'` before configured memory validation and saving. The publisher MUST additionally require an allowlisted runtime event so accepted low-trust output cannot populate a cache lineage later restored by trusted runs. Failed, cancelled, skipped, or missing detection results, missing acceptance outputs, and warning-mode rejection MUST block publication even if the detection job reports success. Cache-memory and drive-memory publishers and ordinary downstream custom-job guards MUST share the explicit detection-acceptance condition. The detector's internal no-output short-circuit still reports acceptance; this MUST NOT be described as proof that every cached file was scanned or as authorization for events outside the write allowlist.

Outside GHES compatibility mode, the publisher MUST use `cache-mode: write-only`; its runtime event guard MUST prevent that explicit capability from overriding the low-trust defaults on an executing job. The compiler MUST NOT impose a workflow-wide read cap that prevents intended trusted publication during ordinary execution. This capability boundary MUST NOT be described as artifact authenticity, provenance, or attestation. Dry-run MUST omit the publisher and MUST NOT acquire write capability through a job-level override. Dry-run MUST use restore-only compiler-managed cache actions and, outside GHES compatibility mode, workflow-level and agent-job `cache-mode: read`. Entries marked `restore-only: true` MUST NOT be published.

The existing `gh aw compile --ghes` flag and `.github/workflows/aw.json` setting `"ghes": true` MUST omit compiler-generated workflow and job `cache-mode` fields, including dry-run fields. GitHub.com availability does not establish support in a deployed GHES release; compatibility mode MUST NOT claim scoped-token enforcement there. It retains cache-memory restore-only agent actions, publisher event/validation gates, and event-conditioned dependency-cache actions, without assuming the deployed server enforces GitHub.com's token defaults. This compatibility switch also selects GHES artifact-action pins; it is not an independent cache-service capability negotiation.

Without detection, existing same-job cache-memory behavior MUST remain unchanged, except for independent dry-run restrictions. Custom jobs retain their own cache-access boundary. The Actions/AW `cache-poisoning` linter MUST warn about effective explicit `write` or `write-only` overrides for known events outside the write allowlist, including issue/discussion events, workflow-level inheritance, and reusable callers whose effective runtime event is unknown; a job-level `read` or `none` overrides inherited write access. Job names MUST NOT establish publisher trust. `repository_dispatch` MUST NOT be classified as having the platform's low-trust read-only default.

Authored workflow- and job-level `cache-mode` values MUST be validated independently of trigger classification before unsupported-key actionlint diagnostics are suppressed. Only literal `read`, `write`, `write-only`, and `none` policies are supported; explicit empty or null values MUST NOT be treated as an absent policy. Unsupported scalars MUST NOT pass lint solely because the event is write-eligible or no cache action exists.

These controls do not authenticate unsigned cache contents or uploaded artifacts, prove arbitrary shell/third-party cache writers safe, or cover persistent runner caches. Conformance evidence MUST cover generated YAML for low-trust, trusted, mixed, dispatch, dry-run, GHES, no-detection, empty dependency-cache lists, and legitimate publisher cases, plus detector-result and acceptance-output combinations and trigger-independent invalid-mode diagnostics.

#### Drive-memory persistence is a separate boundary

The detection-separated drive-memory publisher MUST require successful agent and detection jobs and explicit detection acceptance, including rejection in warning mode. It MUST preserve supported admitted issue and slash-command writes rather than apply the Actions cache event allowlist. The pinned GitHub Drives preview action requests repository/ref/drive-name storage; drive persistence MUST NOT be described as Actions cache storage or as constrained by `cache-mode`.

Runs sharing the requested repository, `GITHUB_REF`, and drive name can exchange persistent content across event types. Detection acceptance, local Git bookkeeping, concurrency checks, and configured validation MUST NOT be described as producer authentication or proof that later interpretation is safe. Detector false negatives and its no-output short-circuit remain residual risks. The compiler does not establish server-side namespace enforcement by the preview service. Deployments requiring stronger producer isolation MUST NOT rely on detection acceptance alone.

Dry-run and restore-only drive entries MUST omit compiler-managed publication. Without detection, writable drives retain their existing same-job publication without a detection gate. Conformance evidence in `drive_memory_test.go` and `drive_memory_event_policy_test.go` MUST cover exact acceptance guards, event/result combinations, mixed and reusable triggers, admitted slash commands, expression-controlled detection, GHES, dry-run, restore-only, and no-detection behavior.

#### Cache lifecycle and poisoning boundaries

The detection-separated lifecycle has distinct local, artifact, and cache-service effects:

| Phase | Compiler-managed behavior | Trust boundary |
|---|---|---|
| Restore and prepare | Restore cache-memory with `actions/cache/restore`, then initialize the integrity-branch workspace and configured pre-agent sanitization. | A cache hit is input, not approval of its producer or contents. |
| Agent edits | The agent can modify local memory files. Writable entries receive local Git commits and configured post-agent validation. | Local file writes and Git history are not cache-service publication or provenance. |
| Artifact handoff | Writable entries are uploaded for the downstream publisher, subject to configured validation. These steps can run after agent failure; reusable calls use invocation-specific artifact names. | Artifact existence or a successful upload MUST NOT imply detector acceptance or permission to save a cache. |
| Publication gate | The publisher requires a successful agent, successful detection, explicit acceptance, and an allowlisted runtime event. | A rejected, failed, missing, or runtime-skipped detection result MUST block publication even if an artifact already exists. This is stricter than safe-output paths that may process valid requests after agent failure. |
| Validate and save | The publisher downloads the current invocation's memory artifact, checks for content, requires configured validation to succeed, and saves through `actions/cache/save`. If every entry is restore-only, no publisher is generated. | Validation enforces its configured content policy, not general artifact authenticity. The write-only job does not restore caches. |
| Later restore | Subsequent runs select entries through the integrity/policy namespace and configured restore prefixes, subject to platform cache visibility. | Previously published data remains untrusted input; neither a cache hit nor a prior accepted run proves safe future interpretation. |

Generated cache-memory save and restore keys MUST retain the integrity-level and policy-hash namespace, including when a custom key suffix is configured. The policy hash is a truncated configuration digest, not a signature, producer identity, or collision-resistant authenticity guarantee. Default keys include the workflow identifier and run ID; restore prefixes permit reuse across runs. Repository scope intentionally adds cross-workflow restoration within the namespace. Custom key choices and repository scope MUST NOT be described as universal workflow isolation. These namespaces do not encode event trust, so they MUST NOT replace the runtime publication event gate.

The configured cache-memory `retention-days` is emitted on the intermediate artifact upload; it MUST NOT be described as a cache-service expiry, secure deletion, or revocation policy. GitHub cache visibility, eviction, and already-existing entries remain platform/operator concerns. This hardening does not retroactively authenticate or purge caches created under older policies.

#### Read-only models and evidence limits

| Read-only mechanism | What it restricts | What it does not establish |
|---|---|---|
| Job `cache-mode: read` | The GitHub.com job's scoped cache-service write capability. | Local memory immutability, content authenticity, or a restriction on every credential/custom writer available to the job. Repository `permissions: read-all` alone is not this cache-token boundary. |
| Entry `restore-only: true` | Compiler-managed persistence for that entry: restore instead of combined restore/save, and no post-agent commit, validation/upload, or publisher save for it. | A read-only filesystem or a per-entry token restriction; other configured dependency caches can still require job-wide write capability. |
| Dry-run | Compiler-managed cache actions are restore-only and the cache-memory publisher is omitted; supported platform tokens are capped to read. | General script side-effect freedom or GHES scoped-token enforcement. |
| MCP read-only compilation | Compilation-controlled filesystem/image-store preservation and cached-only import use under `MCP-COMPILE-*`. | Runtime Actions cache-token restrictions or the trustworthiness of cached imported content. Ordinary CLI `--no-emit` is not the stronger MCP read-only mode. |

For the scoped platform cache token, `none` disables both reads and writes, `read` permits restoration without writes, `write` permits reads and writes, and `write-only` permits writes without cache reads. Omitting the policy retains platform defaults and applicable caller restrictions; omission MUST NOT be interpreted as `none` or as proof of read-only access. An explicit low-trust write override is a deliberate capability-boundary change, not automatic authenticity.

Compiler job registration and pre-emission validation MUST reject noncanonical cache-mode strings rather than concatenate unchecked policy text into generated YAML. Empty compiler-internal values mean omission, not permission to accept an explicitly empty authored policy. Native Actions scalar serialization MUST preserve YAML structure; parsing or emitting a scalar alone is not enum validation.

[`CompiledWorkflow.tla`](workflow-security/CompiledWorkflow.tla) models job/artifact/credential ordering, while [`SafeOutputTransport.tla`](workflow-security/SafeOutputTransport.tla) and [`SafeOutputGit.tla`](workflow-security/SafeOutputGit.tla) model safe-output transport and Git lifecycles. None models cache-service entries, eviction, event-scoped token grants, or cache-memory publication as a separate principal. [`MCPCompile.tla`](workflow-security/MCPCompile.tla) models host compilation and import-cache mutation, not runtime cache poisoning. CTR-019 evidence therefore comes from the mapped generated-YAML, lifecycle, namespace, and lint tests; passing these bounded models MUST NOT be presented as a proof of cache non-poisonability or compiler refinement.

### 5.1.4 Heredoc and MCP Expression Boundaries (CTR-006)

GitHub Actions interpolates `${{ ... }}` before Bash parses a `run` script. Parsed-step and raw-YAML validation MUST inspect raw `run:` content and reject prohibited expressions in comments and all heredoc bodies, including quoted bodies. Sanitization MUST remain Bash-aware: it MUST extract executable inline expressions into deterministic step-environment bindings before emission and replace them with shell-variable references, emitting extraction warnings. Generated Bash references MUST preserve adjacent identifier suffixes by using braces where needed. Validation and sanitization intentionally use different boundaries because Actions interpolation precedes Bash parsing.

A sanitizer exemption for a quoted body MUST require a successful Bash parse and verified boundaries. Expression masking for parsing MUST preserve byte offsets. Delimiters MUST match the complete closing token, not a suffix; `<<-` MUST strip only leading tabs. Quotation MUST follow parsed delimiter word parts, including partial quotes and escapes, without treating an unquoted backslash-newline continuation as quotation. The sanitizer MUST reject exemptions when the parser's quoted-body extent disagrees with Bash's first literal closing delimiter. Escaped quoted delimiters whose Bash-decoded closing token is not proven, including ANSI-C escapes and double-quoted dollar escapes, MUST NOT receive a sanitizer exemption merely because a later raw token matches the parser's boundary. Opening commands, commands after the close, and expanding outer bodies MUST remain visible to the sanitizer; nested quoted bodies MUST retain their own exemption. Comment filtering MUST preserve full-script quote context rather than restarting at heredoc boundaries.

On a parse failure or unproven boundary, the sanitizer MUST leave the script unchanged rather than globally rewriting potentially quoted data. Validators MUST continue scanning raw content without heredoc or comment exemptions. Parser-failure diagnostics MUST NOT reproduce parser error text, delimiter contents, or script values.

Quoted heredocs suppress Bash expansion, not Actions interpolation. The sanitizer and source codemod preserve quoted bodies and shell comments, but validation still rejects prohibited expressions in those regions because Actions interpolates them first. Authors MUST remove expressions from comments; for heredoc values, they SHOULD pass the expression through step environment data and use an unquoted heredoc to expand its shell-variable reference. A value can introduce a closing delimiter before shell parsing, so preserving an authored quoted body MUST NOT be represented as safe transport for arbitrary untrusted multiline Actions values. These controls do not establish whole-program safety for trusted custom code or later explicit evaluation of data as code.

Compiler-generated MCP JSON heredocs MUST NOT contain direct authored Actions expressions in URL, argument, entrypoint-argument, supported mount, environment-value, header-value, entrypoint, container/version, registry, proxy-argument, or allowed-tool fields. Unsupported CA-path expressions MUST fail before emission. Mount expression transport MUST apply to every supported JSON engine renderer, not only Copilot, and collect bindings for built-in volume arguments as well as custom servers. Expressions not handled by existing secret/environment passthrough MUST use `GH_AW_MCP_EXPR_<SHA256>` gateway-step bindings with the full uppercase SHA-256 digest of the trimmed expression. Binding values MUST use the same trimmed expression in a canonical `${{ expression }}` wrapper so whitespace-equivalent occurrences cannot introduce map-order-dependent output. Former heredoc escapes on literal dollar computations and backticks MUST be normalized before JSON encoding. JSON strings MUST be encoded before escaping expanding-heredoc metacharacters. Mount allowlist exports MUST protect authored computations and quotes from shell evaluation while retaining simple environment references and matching rendered mount sources. Gateway startup MUST resolve compiler placeholders as parsed data before URL validation, preserve quotes, backslashes and control characters, substitute only once, and fail explicitly when a compiler-owned binding is missing. Inserted values MUST NOT be recursively interpreted as placeholders or shell source.

The pinned gateway performs additional environment expansion on raw JSON and parsed header/environment values. Until that runtime can distinguish literal data from authored placeholders, startup MUST reject a string containing `${NAME}` after any compiler-expression or legacy runner-reference substitution. The check MUST inspect the complete resulting string, including references assembled across substitution boundaries, and its diagnostic MUST NOT disclose the runtime value or referenced credential name. Local single-pass replacement alone MUST NOT be described as end-to-end nonrecursive substitution.

Existing unescaped `$NAME` and `${NAME}` references MUST retain runner-environment expansion through the separate `GH_AW_MCP_ENV_<NAME>` placeholder path, with missing legacy values retaining empty-string behavior, subject to the downstream-reference rejection above. Escaped unbraced `\$NAME` MUST arrive as literal `$NAME` data without its former shell escape. Escaped braced gateway references and existing secret/environment passthrough in strings without transported substitutions MUST remain deferred to their existing gateway path. When an Actions secret/environment expression shares a value with another transported expression or a runner reference, all Actions expressions in that value MUST use parsed-data transport rather than leaving a legacy gateway reference behind. A string mixing transported data with a remaining explicitly authored gateway reference MUST fail closed as well. These compatibility rules MUST NOT be described as authorization of arbitrary MCP endpoints or as additional secret isolation.

Compilation MUST reject statically visible mixtures of transported substitutions and remaining gateway references before lock emission. It MUST emit counted, value-free warnings at configuration paths containing unsupported shell computations or parameter operators, including command substitution, backticks and `${NAME:-default}`. Such constructs remain data rather than executable shell source. Warnings MUST NOT replace runtime checks for references originating in dynamic values or assembled across substitution boundaries. A codemod MUST NOT assume gateway variables exist on the runner.

The run-expression source codemod MUST share the sanitizer's proven Bash heredoc and comment boundaries, including hash-prefixed expanding lines and nested quoted bodies. It MUST preserve adjacent identifier suffixes for both new and reused Bash bindings, preserve quoted bodies and comments, and return a guided manual-fix error without partial workflow writes when heredoc boundaries are unproven. Because validation scans those preserved regions, prohibited expressions there require manual migration. Ordinary single-quoted shell strings retain their documented manual quote-review requirement.

Conformance evidence MUST include unsafe expanding bodies, exact/mismatched delimiters, `<<-`, quoted/custom/continued delimiters, nested bodies, full-script comments, conservative parse failure, and value-free parser logging across sanitizer and validator paths. A harmless Bash command-substitution reproduction MUST distinguish the original executable payload from sanitized environment data. MCP tests MUST cover supported engine compilation, full-digest binding names, legacy references, JSON byte preservation, single-pass runtime substitution, and missing bindings. These are concrete regression checks, not a formal proof of Bash parsing or arbitrary runtime-value safety. Existing locks MUST be recompiled and deployed with the matching gateway startup runtime; regeneration does not repair earlier runs or artifacts.

### 5.1.5 Host Copy Link-Following (CTR-040)

**Attack.** The agent exits before any post-agent host step runs, so it can plant links in advance:

- a destination leaf symlink at the exact path a host copy will write;
- a symlinked directory anywhere along the destination path;
- a source symlink that makes the host read a file the agent cannot.

A path-based `cp`, `mv`, `mkdir -p`, `fs.copyFileSync`, `fs.cpSync`, or `fs.writeFileSync` in a host step follows those links. A link aimed at `${RUNNER_TEMP}/gh-aw/actions/` overwrites a trusted module or script. The next host step that loads it with `require()` or runs it with `bash` executes attacker code on the runner host, with GitHub and engine tokens in its environment. Detection runs on agent output and cannot undo a completed host load.

The read-only mount restricts only the agent, not a host step that writes through a link. Restricting agent tools is defense in depth, not a countermeasure. For example, the `find` predicates `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprintf`, and `-fls` run commands or write files, so `find` MUST NOT be treated as read-only. Still, any workflow that grants a shell or a file-writing tool can create links.

**Requirements.**

1. **No-follow destinations**:
   - Trusted roots are `/tmp`, `RUNNER_TEMP`, `HOME`, and `TMPDIR`, each resolved once with `pwd -P`.
   - Destination parents MUST be created one component at a time below a trusted root.
   - The copy MUST be refused if any parent component is a symlink or a non-directory.
   - An existing leaf that is a symlink or not a regular file MUST be refused.
2. **Regular sources only**: Symlinked and non-regular source entries MUST be skipped. Tree walks MUST NOT follow links (`find -P`).
3. **Atomic replacement**: Content MUST be written to an exclusively created staging file in the validated destination directory. The staging file is then renamed over the leaf (`mv -f -T`), so the write replaces the directory entry rather than following it.
4. **Fail closed**:
   - A refusal MUST leave the destination and every link target unchanged.
   - It MUST exit with a distinct status: `1` for refused, `2` for usage errors.
   - A generated step MAY tolerate the failure (`|| true`) for an optional artifact, but MUST NOT fall back to a link-following copy.
5. **Immutable action code**:
   - Bulk consolidation into `${RUNNER_TEMP}/gh-aw` MUST exclude `actions` and MUST NOT overwrite existing files (`--no-clobber`).
   - Agent artifacts MUST NOT be copied into the directory from which host steps load executable code.
6. **JavaScript runtimes**: Host JavaScript that captures or trims agent state MUST:
   - `lstat` every path component below the trusted root;
   - refuse symlinked directories and leaves;
   - open files with `O_NOFOLLOW`;
   - copy only regular files.
   Safe-output staging copies MUST additionally pin source directories during
   enumeration and reads, verify the opened file against its observed metadata,
   write in bounded chunks to an exclusive temporary file, and publish only
   after the complete copy succeeds. They MUST fail closed when the platform
   lacks the required descriptor-relative no-follow primitives.
7. **Compiler emission**: The compiler MUST emit `safe_copy.sh file` or `safe_copy.sh tree`, never a raw `cp` or `cp -a`, for these sites:
   - the Copilot session state;
   - the safe-outputs JSONL;
   - the work-queue finish intent;
   - ARC DinD artifact consolidation;
   - detection firewall logs and audit files;
   - detection harness retry state;
   - Gemini client error reports.
8. **Privacy-preserving diagnostics**: Copy diagnostics MUST let operators see what was refused or skipped without leaking host data:
   - every refusal MUST be an error annotation with a stable reason code (for example `symlinked-destination` or `symlinked-parent`);
   - tree copies MUST report counts of copied, skipped, and refused entries;
   - per-entry decisions MUST be debug-only (`RUNNER_DEBUG=1`);
   - paths MUST be shown relative to `${RUNNER_TEMP}`, `${TMPDIR}`, `~`, or the copy root;
   - control characters MUST be replaced so agent-chosen names cannot inject workflow commands;
   - logs MUST NOT include file contents or symlink targets.

**Residual risks.**

- The rule covers links planted in advance. A source swapped mid-copy matters only for copies that run while the agent is still running. Such a swap could expose host-readable data in the copied artifact, but it cannot overwrite a file.
- Pre-agent copies are out of scope, as are copies in jobs that do not share the agent's filesystem (such as conclusion). AIC ledger hydration is also out of scope and has not been assessed.
- Compiled locks pin the setup action. Existing workflows adopt these guards only after upgrading gh-aw and recompiling.

### 5.2 Compiler Response Requirements

The compiler MUST produce deterministic, actionable diagnostics and either reject insecure generation or apply a safe rewrite for every active rule in Section 5.1.

### 5.2.1 Host-Side MCP Compilation Boundary

These requirements apply to the MCP `compile` invocation, not arbitrary CLI flag combinations or server-startup bookkeeping.

| Requirement | Required behavior |
|---|---|
| **MCP-COMPILE-001 Startup capability** | Only server startup with `--allow-write-tools` MAY enable writing tools. Tool arguments or actor permissions MUST NOT enable that capability. Without it, `compile` MUST remain available as a read-only tool, advertise `ReadOnlyHint: true`, and bypass write-actor authorization; `add`, `update`, and `fix` MUST remain disabled. With it, those tools and write-enabled `compile` MUST retain configured actor validation and its repository write-permission floor. |
| **MCP-COMPILE-002 Read-only invocation** | Without startup write capability, `compile` MUST automatically select the dedicated read-only compiler mode and pass `--no-emit --no-check-update`. It MUST reject `fix`, `dry_run`, and external scanner options (`zizmor`, `poutine`, `actionlint`, `runner-guard`, `syft`, `grype`, `grant`, `yamllint`) before starting the compile subprocess or scanner preparation. `dry_run` MUST NOT substitute for `--no-emit`, because development compilation emits files. |
| **MCP-COMPILE-003 Filesystem preservation** | Read-only compilation MUST NOT create, modify, or delete compiler-managed files on success or failure. This includes workflow sources, `.lock.yml` outputs, `.invalid.yml` diagnostics, action-pin caches, `.gitattributes`, import-cache entries, and temporary remote-include files outside the repository. It MUST skip writing post-processing and diagnostic emission rather than writing and restoring files, including when outputs already exist. Container validation MUST NOT pull Docker images; it MUST use local inspection and report a missing required local image without modifying the image store. |
| **MCP-COMPILE-004 Cached imports** | Read-only compilation MUST reuse available remote-import cache entries without rewriting them. An uncached remote import MUST produce an actionable error before download, cache insertion, or temporary-file fallback. This MUST cover frontmatter imports, body-level includes, engine-aware and manifest-aware expansion, and nested includes. Shared cache initialization MUST prefer the Git repository root over the process working directory, including when launched from a repository subdirectory; outside Git it MUST retain the working-directory fallback (`.` if that directory cannot be obtained). Import expansion and hashing MUST share that cache. |
| **MCP-COMPILE-005 Validation preservation** | Read-only compilation MUST preserve validation of the newly generated YAML and return compilation errors without emitting diagnostic files; `--no-emit` MUST NOT convert invalid input into a successful result. No-emit validation MUST NOT consume stale on-disk lock YAML as the generated output. Tests MUST cover valid and invalid inputs, existing and absent outputs (including malformed stale locks), explicit-file and directory compilation, and cached imports with a subdirectory launch. |
| **MCP-COMPILE-006 Write-enabled compatibility** | Explicitly write-enabled compilation MUST retain normal output emission after authorization. The stronger MCP read-only mode MUST remain separate from ordinary CLI no-emit compilation, so trusted `validate`, maintenance, and label-discovery callers can populate imports. Read-only admission MUST NOT weaken authorization for write-enabled compilation or the other writing tools. Neither mode grants additional GitHub permissions. |

This contract concerns compilation-controlled filesystem and Docker image-store effects, not arbitrary external programs, concurrent filesystem changes, or all process-level temporary files. In particular, MCP server-startup manifest baselines remain independent bookkeeping. Read-only mode does not prohibit network reads to resolve branch/tag refs. The bounded model abstracts file operations as mutation events; real-binary filesystem snapshots, isolated temporary directories, and fake-Docker tests supply the concrete evidence.

### 5.2.2 Proxy Startup Diagnostic Privacy

Runner `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` values, including lowercase forms, MUST be forwarded by environment-variable name rather than embedded in Docker argument values. CLI proxy and MCP gateway startup diagnostics MUST redact these configured values alongside supplied tokens, configured secrets, and captured `::add-mask::` registrations before console publication. Redaction MUST cover supported raw and JSON-escaped forms, short values, and individual multiline fragments. Mask registrations later in the captured diagnostics MUST protect earlier occurrences. Gateway credential-pattern matches and registered values MUST be located in the original text and overlapping spans coalesced before replacement; one redaction pass MUST NOT fragment a value and expose its remainder.

Raw CLI proxy startup stdout and stderr MUST be captured privately outside the resolved `/tmp/gh-aw` and `$RUNNER_TEMP/gh-aw` artifact roots, including when `TMPDIR` points inside an artifact tree. Capture MUST retain at most 1 MiB plus one overflow-detection byte. Overflow, capture failure, or sanitizer failure MUST withhold the entire captured payload and emit only a fixed, value-free error; partially sanitized or truncated raw output MUST NOT be published. Publication MUST select the last twenty physical lines only after complete-capture redaction. Cleanup failures MUST NOT print raw diagnostic content. Gateway stderr MUST use owner-only temporary capture, and gateway configuration stdout MUST remain withheld from startup diagnostics.

Tests MUST exercise both successful startup and upstream-connectivity failure, including cleanup output, escaped values, late mask registration, and both credential-overlap directions. These guarantees concern the startup publication paths, not arbitrary application logs, every transformation of a credential, or the trustworthiness of an upstream proxy. Proxy forwarding MUST NOT disable TLS verification, network policy, or existing explicit gateway environment overrides. No new `CTR-*` rejection or permission is introduced.

### 5.2.3 Local-Only Runtime Imports and Agent-Side Network Retrieval

Source provenance MUST determine prompt-processing capabilities under CTR-010:

| Source | Capabilities | Prompt-tree `trust` |
|---|---|---|
| Locally assembled system and user prompts | Imports, author directives, and compiler-selected expression bindings | `author` |
| Repository-local runtime-import files | Same author capabilities, including nested imports within permitted folders | `author` |

Compilation MUST validate available nested local imports and select explicit bindings for allowed expressions, including non-secret `env.*` references, bracket access, compound expressions, and conditions. Analysis MUST strip non-executing HTML/XML comments before validation and binding. Missing local runtime files remain subject to runtime validation when loaded. Neither an author source nor a local parent MAY grant remote runtime-import capabilities.

Locally assembled system and user prompts and local author files MUST retain import support and compiler-selected bindings. Evaluated values MUST remain opaque while imports and directives run. Local files MAY nest local imports within permitted folders, subject to cycle detection.

The version-1 prompt import tree MUST record runtime-assigned `trust: author` on its root and every nested or cached local import node as specified above. Remote targets MUST fail before tree insertion. The additive field MUST NOT change the tree version or imply that earlier artifacts contain labels. Imported text MUST NOT select its own label. Labels describe source capabilities, not the trust of interpolated values; missing labels in older artifacts MUST NOT imply author trust. Older `untrusted` labels remain historical metadata, not permission to load remote content. A cached node MUST retain its source label even when its children were already expanded. The main author source is represented in the root's assembled template rather than a separate runtime-import child. Content retrieved later by the agent is not part of this prompt-assembly tree.

Activation-job prompt creation, interpolation, and substitution MUST use pinned `actions/github-script` actions with their default token overridden by a literal non-secret placeholder. Before loading prompt modules, compiler-generated scripts MUST allowlist explicit bindings and required non-secret runner/context variables, removing inherited action inputs, runtime/OIDC credentials, arbitrary inherited variables, and Node startup options. Prompt modules MUST receive `core` and `context`, not an authenticated API client or authentication helper. Compilation MUST reject prompt bindings referencing credential variables or environment values derived from `secrets` or `github.token`, including in non-strict mode. References to the whole `github` context, `github.*`, `github.token`, and `secrets` (including wildcard and computed forms) MUST be classified as credential-bearing, whereas narrower non-token contexts such as `github.event.*`, `vars.*`, and quoted string literals MUST NOT. Step-level environment overrides MUST withhold unselected inherited workflow variables. Existing shell validation and printing steps MUST remain shell steps without `/usr/bin/env` child launchers. Cleanup occurs after action initialization, not before Node startup; it is not process-startup or filesystem isolation, nor proof that author files, inputs, or custom outputs contain no secret values.

The non-secret `no-authentication` placeholder satisfies the action's nonempty-token input requirement; it grants no API authority. Generated scripts MUST retain non-secret output/summary routing required by the action, including `GITHUB_OUTPUT`. These credential controls apply to activation prompt-rendering modules, not every action, trusted shell helper, or independently authenticated step in the workflow.

The runtime evaluator MUST NOT expose `process.env` as an expression context. Local author `env.*` references MUST resolve only through explicit compiler-selected bindings, before conditional-to-placeholder conversion. Unbound environment expressions and direct `secrets.*` or `vars.*` expressions MUST fail, including inside code fences and unmatched conditionals. Every operand of fallback evaluator compound expressions MUST satisfy its allowlist. Raw binding-like text and evaluated values MUST NOT mint additional bindings.

Explicit non-secret environment bindings MAY use `vars.*` configuration values in workflow YAML. This does not authorize direct `vars.*` prompt expressions or credential-bearing values; authors MUST NOT store credentials in configuration variables or select them as prompt bindings.

Work-claim context MUST select validated work-queue assignments rather than append unrelated issue, pull-request, or comment bodies. Assignment data MUST retain its JSON encoding with escaped `<` characters and explicit data-only guidance. The rendered work-claim envelope MUST remain opaque through import, conditional, skill/sub-agent, and deferred-placeholder processing, while authored prompt structure and claim-completion guidance remain intact. Model-facing data-only guidance is not a hard model-enforced boundary or proof against semantic prompt injection. These values do not receive separate prompt-tree nodes or inherit author capabilities from the root's trust label.

Runtime imports MUST load only local files within their existing allowed-folder/symlink boundaries. Compiler and runtime MUST reject every remote target, including literal public HTTPS, HTTP, other URI schemes, and network-path references. Existing repo-root `.github`/`.agents` paths, including repeated forward slashes, MUST remain local file forms. These checks MUST cover direct and nested macros, optional targets, line ranges, and deprecated body-level `{{#import}}` aliases.

Prompt assembly MUST NOT perform DNS resolution or network fetching. URL transports, remote response processing, and URL disk-cache reads/writes MUST NOT be available to the runtime importer. Non-local targets MUST fail before cache or deduplication lookup, even if a caller supplies previously cached remote text. Invalid-target diagnostics MUST NOT echo URL credentials, queries, or fragments. Optional syntax MUST NOT suppress remote-target errors.

Ordinary URL references MUST remain literal prompt data, without automatic fetching, directive interpretation, or rewriting into tool calls. Authors who need external content SHOULD instruct the agent to retrieve it with its tools inside the AWF sandbox, subject to the workflow's existing network policy. Including a URL MUST NOT grant network permissions or designate the response as author-trusted content.

Import expansion and validation precede final conditional rendering. Placing a remote import in a false author branch MUST NOT bypass local-only target checks.

Author-owned and local-file inline skill/sub-agent definitions remain supported. Agent-retrieved external responses are untrusted data and MUST NOT re-enter prompt assembly as author source.

This removes the runner-side runtime-import SSRF surface rather than implementing a second network policy outside AWF. It is not proof against semantic prompt injection and does not change frontmatter compile-time imports, setup/bootstrap networking, independent author-owned steps, or agent tool availability. Operators MUST migrate all remote runtime imports, including static public HTTPS, to permitted local files or agent-side retrieval, deploy matching compiler/setup runtime, and regenerate locks. Regeneration does not repair earlier logs, prompts, or artifacts.

### 5.2.4 Shared Runtime Secret Publication Boundary

The setup runtime MUST use the common secret-redaction implementation in
`actions/setup/js/redact_secrets.cjs` for covered artifact, session, summary,
and diagnostic publication paths, including Pi provider errors. Adapters MAY
supply additional context-specific credentials and representation handling;
they MUST NOT duplicate provider-token matching. Matching MUST coalesce
overlapping recognized credentials and available masks before replacement,
serialization, or truncation can expose a remainder. Both classic and
stateless `ghs_` installation tokens MUST be handled without a fixed length or
JWT introspection. Failed summary redaction MUST withhold the content.

The Safe Outputs [runtime secret boundary](../docs/src/content/docs/specs/safe-outputs-specification.md#runtime-secret-publication-boundary)
defines the publication contract and its limits. Evidence includes
`redact_secrets.test.cjs`, `diagnostic_sanitization.test.cjs`,
`pi_provider_error.test.cjs`, `unified_session_payload.test.cjs`, and
`pi_session_redaction.test.cjs` under `actions/setup/js/`. The Pi session
adapter may preserve the whitespace-trimmed `{{SESSION_DATA}}` template marker
and recognize its redacted form at the installed template path while applying
the shared matcher to the entire HTML; this is
representation handling, not duplicated provider-token matching. This runtime
control introduces no new `CTR-*` rejection, permission, or proof that all
secret encodings and arbitrary output channels are covered.

### 5.2.5 Local Workflow Include Installation

When `gh aw add` installs a local workflow, include paths are untrusted host
filesystem input. Nested `@include` directives MUST resolve relative to their
containing source file; their copy destinations MUST be normalized relative
to the top-level workflow source directory. The complete collected destination
list MUST be validated before copying: an empty, absolute, or escaping target,
or a target resolving outside the workflow destination, MUST cause an error.
Safe normalized paths such as `sub/../shared.md` remain valid.

The workflow destination, including a custom `--dir`, MUST be repository
relative and opened through a repository `os.Root`. Local include directory
creation, destination inspection, reads, and writes, as well as the workflow
file write, MUST use the retained destination root. Final-component symlinks
observed during destination inspection, including dangling links, MUST be
rejected for these writes; `--force` MUST NOT bypass containment. Required
include collection, extraction, and copy errors MUST be returned. Unreadable optional includes MAY be skipped;
if extraction of a readable optional include fails, its file remains eligible
for copying but its nested includes are not collected.

When a file tracker is present, new files MUST be tracked before writing and
original contents of modified files MUST be captured through the destination
root. Rollback of these files MUST use rooted repository operations and report
failures; a replaced parent symlink MUST NOT redirect restoration outside the
repository. Without `--force`, existing include files with different content
are left unchanged. This control does not introduce a `CTR-*` rule, compliance
test identifier, generated-workflow permission, or lock-file schema change.

This boundary covers the local include-copy and workflow-file writes, not all
operations of `gh aw add`, remote dependency fetching, or later compilation
and lock-file writes. Source files are read through ordinary source paths; this
is not a source-read confidentiality boundary. `os.Root` does not prevent
hard-link effects, filesystem mount traversal, or all races involving directory
renames and in-root symlinks. Rollback is confined to the repository, not a
retained destination-directory identity, and a failed rollback can leave
partial changes. Concrete regression evidence is mapped in Section 7.23.

### 5.3 Candidacy and Lifecycle

When a threat is found, maintainers MUST add its mapping and test if covered, or implement detection, tests, and documentation if not. Experimental threats MUST NOT fail production compilation. Candidates need a trigger, action, stable diagnostic, test, deployment evidence, and security-maintainer review before becoming normative.

### 5.4 Deprecation Policy

Removing a rule dependency MUST deprecate—not delete—the catalog and mapping rows in the same change set. The catalog records the version and reason; mapped tests become `[DEPRECATED]`; the mapping implementation cell is cleared; and the changelog records the retirement. `TestFormal_DeprecationPolicy_SpecArtifactsConform` enforces this policy.

### 5.5 Open Questions

The current mappings identify one Section 5 MUST-level test obligation without a direct regression reference:

| Requirement | Owner | Target test ID | Unreferenced test obligation | Follow-up |
|---|---|---|---|---|
| Section 5.1.1, CTR-032 | Safe Outputs maintainers | T-CTR-047 | Tests MUST simulate destination API filtering and inspect the persisted or returned body. Issue-comment and cross-repository PR-description cases are covered by `execution_provenance.test.cjs`; review comments and replies remain outstanding. The standalone review-reply handler does not yet append execution provenance. | Implement the destination-specific review marker and add API-boundary regressions for individual buffered review comments and replies, including the other cases required by §5.1.1; then update the CTR-032 evidence mapping in Section 7.1. |

Other Section 5 requirements have test targets or explicit evidence mappings in Sections 7 and 8. This list records a test-reference gap, not a claim that the current implementation is nonconforming.

## 6. Daily Optimizer Protocol

The daily optimizer MUST review recent compiler changes, related validation paths, open/recent security findings, and this catalog. For each candidate threat, it MUST determine coverage, update the mapping/tests if covered, or implement, test, and document remediation if uncovered. Its output MUST be either a pull request or an explicit noop report.

### 6.1 Suppressions

`threat-detection-suppress` entries MUST provide a rule and non-empty reason; `expires` is optional ISO 8601. Active entries MUST retain rule, reason, and expiry in the lock-file manifest. Expired entries do not suppress a rule.

The optimizer MUST resolve a false-positive suppression affecting a non-strict rejection control within 10 business days. It MUST report suppressions unresolved after that period as `SLA_BREACH` with rule, reason, age, owner, and expiry, and MUST create a follow-up action after 20 business days. In this section, a false-positive suppression is an active `threat-detection-suppress` entry affecting a non-strict rejection control. The mechanically verified norms for suppression handling are cataloged as `T-CTR-024`–`T-CTR-029` in `specs/compiler-threat-detection-compliance/README.md` (Section 6.4 False-Positive Handling Norms); these are test IDs, not `CTR-*` rule identifiers, and there is no cataloged `CTR-024` rule.

### 6.2 Failure Safeguards

| Failure | Required behavior |
|---|---|
| API unavailable | Retry with bounded exponential backoff (10 seconds to 5 minutes, three attempts); then emit `OPTIMIZER_DEGRADED` with endpoint, error, and UTC time. Do not create artifacts from incomplete data. |
| Timeout | Emit `OPTIMIZER_TIMEOUT` with completed step and unevaluated rules; discard partial artifacts. Use an explicit timeout and request same-day retry. |
| Rate limit | Apply `RATE_LIMIT_RETRY_CONFIG`; after exhaustion emit `OPTIMIZER_RATE_LIMITED` with endpoint and retry metadata. Count neither completion nor noop; retry next window. |
| Missed schedule | Emit `OPTIMIZER_MISSED_CRON` with scheduled and detected times and lookback; do not count completion and create a follow-up action. |

The mechanically-verified norms for these safeguards are cataloged as `T-CTR-030`–`T-CTR-038`, `T-CTR-040` in `specs/compiler-threat-detection-compliance/README.md` (Section 6.6 Optimizer Failure Safeguards).

## 7. Implementation Mapping

Every active rule MUST map to implementation and test coverage. References are patterns and MUST be verified against concrete paths whenever changed.

### 7.1 Baseline Rule Mapping

| Rule ID | Primary Implementation Areas | Test Coverage Targets |
|---------|------------------------------|-----------------------|
| CTR-001 Privilege Escalation | `pkg/workflow/*permissions*validation*.go`, `permissions_compiler_validator.go`, `compiler_builtin_job_augmentation.go` | `*permissions*_test.go`, `compiler_custom_jobs_test.go`, `idtoken_write_info_test.go`, `compiler_threat_detection_formal_test.go`, `pkg/cli/compile_development_test.go` |
| CTR-002 Unpinned Action Integrity | `pkg/workflow/*action*.go`, `tools_validation*.go`, strict-mode validation; AST subset: `pkg/workflow/lint/integrity.go` | `*action*_test.go`, `*tools*_test.go`, `pkg/workflow/lint/integrity_test.go` |
| CTR-003 Unsafe Tool Scope Expansion | `pkg/workflow/*action*.go`, `tools_validation*.go`, strict-mode validation, `pkg/workflow/lint/tool_policy.go` | `*action*_test.go`, `*tools*_test.go`, `pkg/workflow/lint/ast_policy_test.go` |
| CTR-004 Sandbox Bypass Configuration | sandbox validation, `enclaves.go`, `enclave_github_proxy.go` | sandbox, enclave, and proxy tests |
| CTR-005 Unsafe Output Route | safe-output compiler/validation; setup safe-output and manifest helpers; `pkg/workflow/compiler_custom_job_detection.go`, `compiler_main_job_helpers.go`, `compiler_yaml.go`, `pkg/workflow/aw/job_dependencies.go`, `pkg/workflow/aw/status_only_job.go`; AST subsets: `pkg/workflow/lint/custom_job_detection.go`, `untrusted_roles_detection.go` | safe-output and setup helper tests; `pkg/workflow/compiler_custom_job_detection_test.go`, `compiler_main_job_helpers_test.go`, `pkg/workflow/aw/job_dependencies_test.go`, `pkg/workflow/lint/custom_job_detection_test.go`, `rule_contract_test.go`; bounded model `specs/workflow-security/StatusOnlyJob.tla` checked by `specs/workflow-security/check.py` |
| CTR-006 Template Injection | `pkg/workflow/shelltext/shelltext.go`, `run_step_sanitizer.go`, `template_injection_validation.go`, `mcpconfig/expression_transport.go`, `mcp_config_custom.go`, `mcp_renderer_section_helpers.go`, `mcp_environment.go`, `mcp_setup_gateway.go`, `mcp_renderer_guard.go`; runtime data resolution: `actions/setup/js/start_mcp_gateway.cjs`; AST subset: `pkg/workflow/lint/template_injection.go` | `pkg/workflow/shelltext/shelltext_test.go`, `pkg/workflow/template_injection_heredoc_test.go`, `compiler_template_injection_both_paths_test.go`, `mcp_expression_transport_test.go`; `actions/setup/js/mcp_expression_transport.test.cjs`, `start_mcp_gateway.test.cjs`; AST subset: `pkg/workflow/lint/template_injection_test.go`. Concrete boundary-to-test mapping: `specs/compiler-threat-detection-compliance/README.md`. |
| CTR-007 Markdown Content Security | `pkg/workflow/contentscan`, `connector_documentation_scan.go`, `pull_request_target_validation.go` | contentscan rule tests, workflow import and formatting tests, CLI rejection and sanitizer tests |
| CTR-008 Pull Request Target Safety | `pkg/workflow/pull_request_target_validation.go`, shared `pkg/workflow/checkoutpolicy/target.go`; AST subsets: `pkg/workflow/lint/pull_request_target_roles.go`, `pull_request_target_checkout.go` | `pkg/workflow/pull_request_target_validation_test.go`, `ast_threat_policy_test.go`, `pkg/workflow/checkoutpolicy/target_test.go`, `pkg/workflow/lint/threat_policy_test.go`, `pull_request_target_checkout_test.go`; `specs/workflow-security/PullRequestTargetCheckout.tla` |
| CTR-009 Shell Expansion in Safe-Outputs | `pkg/workflow/safe_outputs_steps_shell_expansion_validation.go`, shared `pkg/workflow/shellpattern/expansion.go`; AST adapter: `pkg/workflow/lint/safe_output_shell_expansion.go` | `pkg/workflow/safe_outputs_steps_shell_expansion_validation_test.go`, `pkg/workflow/shellpattern/expansion_test.go`, `pkg/workflow/lint/threat_policy_test.go` |
| CTR-010 Expression Safety Allowlist | `pkg/workflow/conditions/expression_safety_validation.go`, `actions/setup/js/runtime_import.cjs`; safe-output shell/push validation, firewall validation; AST prompt-form subset: `pkg/workflow/lint/prompt_expression.go` | `pkg/workflow/conditions/expression_safety_test.go`, `pkg/workflow/runtime_import_validation_test.go`, `actions/setup/js/runtime_import.test.cjs`; `pkg/workflow/lint/prompt_expression_test.go`, `pkg/workflow/ast_threat_policy_test.go` |
| CTR-011 Network Firewall Configuration | safe-output shell/push validation, expression validation, firewall validation; AST subsets: `pkg/workflow/lint/runtime_policy.go`, `firewall_ssl_bump.go` | corresponding workflow tests; `pkg/workflow/lint/source_policy_test.go`, `threat_policy_test.go` |
| CTR-012 Safe-Outputs Wildcard Push Scope | safe-output shell/push validation, expression validation, firewall validation | corresponding workflow tests |
| CTR-013 Argument Injection via Package/Image Names | name, install-script, and allowed-label validation | `argument_injection_test.go`, corresponding validation tests |
| CTR-014 Supply Chain Attack via Install Scripts | name, install-script, and allowed-label validation | `argument_injection_test.go`, corresponding validation tests |
| CTR-015 Allowed Label Glob Scope | name, install-script, and allowed-label validation | `argument_injection_test.go`, corresponding validation tests |
| CTR-016 Compile-Time Manifest Drift | safe-update, strict env/update, cache, and expression builder | corresponding enforcement, secrets, update, and cache tests |
| CTR-017 Secret Leakage via Environment Variables and Telemetry | safe-update, strict env/update, cache, and expression builder; `pkg/workflow/awf_command_builder.go`, `threat_detection_external.go`, `evals_steps.go`; summary publication in `pkg/workflow/compiler_yaml_ai_execution.go`, `actions/setup/js/redact_secrets.cjs`, `actions/setup/js/append_agent_step_summary.cjs`, `actions/setup/sh/append_agent_step_summary.sh`; AST subsets: `pkg/workflow/lint/secrets.go`, `otlp_secret_leak.go`, `pkg/workflow/taint/` | corresponding enforcement, secrets, update, cache, summary-publication, and OTLP leak tests; `pkg/workflow/redaction_upload_gating_test.go`, `actions/setup/js/redact_secrets.test.cjs`, `actions/setup/js/append_agent_step_summary.test.cjs`; `TestOTLPEnvExcludedFromAWFSandboxes` in `awf_env_test.go`, `TestEvalsOTLPEnvExcludedFromSandbox` in `evals_steps_test.go`, `TestCompiledOTLPEnvExcludedFromAgentDetectionAndEvals` in `threat_detection_isolation_test.go`; `pkg/workflow/taint/taint_test.go`, `pkg/workflow/lint/otlp_secret_leak_test.go` |
| CTR-018 Version Integrity Bypass | safe-update, strict env/update, cache, and expression builder | corresponding enforcement, secrets, update, and cache tests |
| CTR-019 Cache-Memory Integrity Enforcement | `pkg/workflow/compiler_main_job.go`, `cache_memory.go`, `cache_integrity.go`, `cache_steps.go`, shared `cachepolicy/events.go`, `compiler_yaml_post_agent.go`, `drive_memory.go`, `expression_builder.go`, `compiler_yaml.go`, `jobs_validation.go`; GHES configuration in `compiler.go`; native policy presence/scalar handling in `actions/parse.go`, `actions/lower.go`; AST subset: `pkg/workflow/lint/cache_poisoning.go`, `cache_write_overrides.go` | `pkg/workflow/cache_access_test.go`, `cache_integrity_test.go`, `cache_memory_threat_detection_test.go`, `cache_memory_restore_only_test.go`, `cache_memory_restore_keys_test.go`, `cache_scope_validation_test.go`, `cache_retention_days_validation_test.go`, `compiler_jobs_memory_test.go`, `compiler_development_test.go`, `jobs_cache_mode_test.go`, `drive_memory_test.go`, `expression_builder_detection_test.go`; `pkg/workflow/actions/parse_test.go`, `pkg/workflow/lint/cache_write_overrides_test.go`, `pkg/cli/lint_cache_mode_test.go` |
| CTR-020 Conditional Import Security | `pkg/parser/import_bfs.go` | `pkg/parser/import_bfs_test.go` |
| CTR-021 Workflow Run Trigger Branch Scope | `agent_validation.go`, `agentic_engine.go`, `pkg/gitutil/gitutil.go`; AST subset: `pkg/workflow/lint/workflow_run_scope.go` | workflow-run, bash-allowlist, gitutil, and download tests; `pkg/workflow/lint/workflow_run_scope_test.go` |
| CTR-022 Git Subprocess Argument Injection | `agent_validation.go`, `agentic_engine.go`, `pkg/gitutil/gitutil.go` | workflow-run, bash-allowlist, gitutil, and download tests |
| CTR-023 Bash Command Allowlist Illusion | `agent_validation.go`, `agentic_engine.go`, `pkg/gitutil/gitutil.go` | workflow-run, bash-allowlist, gitutil, and download tests |
| CTR-025 Framework Self-Prompt Misattribution | `actions/setup/js/threat_artifacts.cjs`, `actions/setup/js/framework_prompt.cjs` | `threat_artifacts.test.cjs`, `framework_prompt.test.cjs` |
| CTR-026 Generated Job Timeout Expression Injection | custom-job properties and timeout resolution; AST subset: `pkg/workflow/lint/integrity.go` | custom-job and timeout tests; `pkg/workflow/lint/integrity_test.go` |
| CTR-027 Allowlisted Bot Synchronization Provenance | `actions/setup/js/check_membership.cjs`, `actions/setup/js/check_permissions_utils.cjs` | `actions/setup/js/check_membership.test.cjs`, `actions/setup/js/check_permissions_utils.test.cjs` |
| CTR-028 Agent Configuration Restore Provenance | `pkg/workflow/pr.go`, `actions/setup/sh/save_base_github_folders.sh`, `actions/setup/sh/restore_base_github_folders.sh` | `pkg/workflow/compiler_pre_agent_steps_test.go`, `actions/setup/sh/restore_base_github_folders_test.sh` |
| CTR-029 Repository Dispatch App Authorization | `actions/setup/js/check_membership.cjs`, `actions/setup/js/check_permissions_utils.cjs` | `actions/setup/js/check_membership.test.cjs` |
| CTR-030 Activation Checkout Provenance | `pkg/workflow/compiler_activation_job.go` | `pkg/workflow/compiler_activation_job_test.go` |
| CTR-031 Private-to-Public Flow Opt-Out | `pkg/workflow/strict_mode_private_to_public_flows_validation.go`, `pkg/workflow/compiler_validators.go` | `pkg/workflow/private_to_public_flows_test.go` |
| CTR-032 Safe-Output Execution Provenance Spoofing | `pkg/workflow/compiler_safe_outputs_steps.go`, custom and maintenance safe-output job builders, `pkg/workflow/compiler_steering_issue.go`, `actions/setup/js/execution_provenance.cjs`, issue/PR publishers, `actions/setup/js/create_pr_review_comment.cjs`, `actions/setup/js/pr_review_buffer.cjs`, `actions/setup/js/reply_to_pr_review_comment.cjs` | `pkg/workflow/safe_outputs_job_identity_test.go`, `pkg/workflow/maintenance/safe_outputs_job_identity_test.go`, `pkg/workflow/compiler_steering_issue_test.go`, `actions/setup/js/execution_provenance.test.cjs` (simulated persisted issue comment and cross-repository PR description), WIP and review-comment handler tests; review-comment/reply destination-filtering coverage and implementation remain required |
| CTR-033 Explicit Checkout Expansion | `pkg/workflow/checkout_config_parser.go`, `pkg/workflow/checkout_manager.go`, `pkg/workflow/checkout_step_generator.go`, `actions/setup/js/checkout_dynamic.cjs` | `pkg/workflow/checkout_multi_test.go`, checkout dynamic/policy/private/safe-output tests, `actions/setup/js/checkout_dynamic.test.cjs`, `specs/workflow-security/RuntimeRepositoryCheckout.tla` |
| CTR-034 Pull Request Fork Admission | `pkg/workflow/filters.go`, `pkg/parser/schemas/main_workflow_schema.json` | `pkg/workflow/filters_forks_test.go`, `pkg/parser/schema_forks_test.go`, `specs/workflow-security/PullRequestForkAdmission.tla` |
| CTR-035 Safe-Output Minted Token Reuse | `pkg/workflow/lint/safe_output_credentials.go` | `pkg/workflow/lint/safe_output_credentials_test.go`, `pkg/workflow/lint/rule_contract_test.go` |
| CTR-036 Safe-Output Environment File Mutation | `pkg/workflow/lint/safe_output_credentials.go` | `pkg/workflow/lint/safe_output_credentials_test.go`, `pkg/workflow/lint/rule_contract_test.go` |
| CTR-037 Safe-Output Credential-Persisting Checkout | `pkg/workflow/lint/safe_output_credentials.go` | `pkg/workflow/lint/safe_output_credentials_test.go`, `pkg/workflow/lint/rule_contract_test.go` |
| CTR-038 Safe-Output Handler Input Tampering | `pkg/workflow/lint/safe_output_credentials.go` | `pkg/workflow/lint/safe_output_credentials_test.go`, `pkg/workflow/lint/rule_contract_test.go` |
| CTR-039 Privileged Comment Trigger Exposure | `pkg/workflow/lint/dangerous_triggers.go`, `pkg/workflow/compiler_lint.go` | `pkg/workflow/lint/dangerous_triggers_test.go`, `pkg/workflow/compiler_lint_test.go`, `pkg/workflow/lint/rule_contract_test.go` |
| CTR-040 Host Copy Link-Following from Agent-Writable Trees | `actions/setup/sh/safe_copy_lib.sh`, `actions/setup/sh/safe_copy.sh`, `actions/setup/sh/copy_copilot_session_state.sh`, `actions/setup/js/durable_session.cjs`; emission in `pkg/workflow/arc_dind_artifact_consolidation.go`, `compiler_yaml_step_lifecycle.go`, `threat_detection_steps.go`, `gemini_engine.go` | `pkg/workflow/safe_copy_script_test.go`, `copilot_session_copy_test.go`, `compiler_artifacts_test.go`, `threat_detection_firewall_test.go`, `gemini_engine_test.go`; `actions/setup/js/durable_session.test.cjs`; mapped in Section 7.19 |

### 7.2 Mapping Audit History

Dated mapping-audit records are maintained in `specs/compiler-threat-detection-changelog.md`. A daily optimizer run MUST append its audit entry to that changelog, not to this specification.

### 7.3 Host-Side MCP Compilation Mapping

The `MCP-COMPILE-*` requirements are separate from the `CTR-*` / `T-CTR-*` generated-workflow catalogs.

| Requirements | Implementation | Concrete evidence and bounded invariants |
|---|---|---|
| MCP-COMPILE-001–002 | `pkg/cli/mcp_server.go`, `mcp_write_tools.go`, `mcp_tools_readonly.go` | `pkg/cli/mcp_write_tools_test.go`; `MCPCompile.tla`: `StartupCapability`, `ActorAuthorization`, `WritingOptionsGated`, `ReadOnlyMode`, `NoExternalScanners`, `DeniedBeforeExecution`. |
| MCP-COMPILE-003, MCP-COMPILE-005 | `pkg/cli/compile_pipeline.go`, `compile_validation.go`, `pkg/workflow/compiler.go`, `docker_validation.go` | `TestMCPServer_ReadOnlyCompilePreservesFiles` in `pkg/cli/mcp_server_compile_test.go` snapshots inventory, file bytes, modes, and modification times; `pkg/cli/compile_validation_no_emit_test.go`, `pkg/workflow/docker_validation_readonly_test.go`, `compiler_template_injection_both_paths_test.go`; model: `ReadOnlyIsolation`, `NoImagePulls`, `ValidationPreserved`, `ReadOnlyAvailability`. |
| MCP-COMPILE-004 | `pkg/parser/import_cache.go`, `remote_workflow_spec.go`, `include_expander.go`, `include_processor.go`, `pkg/workflow/compiler_mutators.go`, `compiler_yaml.go` | `pkg/parser/import_cache_test.go`, `include_readonly_test.go`, `pkg/workflow/compiler_shared_cache_test.go`, `TestCompilerSharedImportCacheRoot` in `pkg/workflow/compiler_mutators_test.go`, cached/uncached and subdirectory-launch cases in the real-binary MCP test; model: `NoRemoteDownloads`, `CacheRootConforms`, `ReadOnlyAvailability`. |
| MCP-COMPILE-006 | `pkg/cli/mcp_write_tools.go`, `mcp_tools_readonly.go`, compiler option and import-cache wiring | `pkg/cli/mcp_write_tools_test.go`, `TestMCPServer_CompileTool` in `pkg/cli/mcp_server_compile_test.go`, `pkg/workflow/compiler_shared_cache_test.go`, `pkg/parser/include_readonly_test.go`; model: `ActorAuthorization`, `WriteEnabledEmission`, `TrustedNoEmitAvailability`. |

`specs/workflow-security/check.py` MUST exhaust the secure MCP configuration and verify each configured synthetic negative control and reachability witness. These checks MUST NOT substitute for the concrete filesystem-preservation tests or be reported as confirmed product vulnerabilities.

### 7.4 Actions AST Lint Coverage

The in-process registry in `pkg/workflow/lint` defines rules only against parsed AW or Actions ASTs, with explicit target metadata. File discovery and parsing are CLI-adapter responsibilities, never rule definitions. `gh aw lint` accepts AW `.md`, native Actions `.yml`/`.yaml`, and compiled `.lock.yml` inputs without compilation. AW-only analysis visits explicit authored execution nodes and reports unavailable generated-flow coverage; it MUST NOT fabricate a compiled Actions graph. These checks do not replace strict-mode validation, safe rewrites, runtime controls, or formal conformance evidence. A clean result MUST NOT be represented as proof of complete `CTR-*` conformance.

Compiler-owned generated-step rendering is a distinct conformance boundary. Lowering MUST NOT accept or propagate caller-supplied step renderers for compiler-generated steps. Compiler-generated steps MUST be rendered through `jobsteps.RenderGeneratedStep`, and `SourceStep` MUST reject custom writers at compile time. Author-provided steps and external/source engine output MUST retain their existing formatting paths through `RenderQuotedStep` and `actions.RenderStep`; those paths MUST NOT be reclassified as compiler-generated rendering. Linter coverage MUST exercise the `jobsteps.Authored`, `AuthoredSection`, `SourceStep`, and `Indexed` boundaries, and build coverage MUST demonstrate rejection of a custom writer. This boundary does not create a new `CTR-*` rule or compliance-test identifier.

The `impostor-commit` verifier MUST trust only embedded pins without a containment check, not workspace lock entries or commits cached during resolution. Compiler injection MUST be disabled for enterprise hosts and authorization-only compilation; standalone lint MUST remain offline. Unknown results MUST stay silent, including unavailable credentials, transport failures, absent commits, and unexpected response shapes. An availability failure MUST stop subsequent network checks in the batch; watch compilation MUST reset both the breaker and memo before the next batch while preserving sharing within a batch. Findings MAY map to authored comment-suppression scopes only for unambiguous full-reference and step-identity matches; ambiguous matches MUST retain Actions ownership. A nil job MUST return an analysis error rather than panic. `TestCommitReachability*`, `TestCompilerLintCommitVerifierHost`, `TestCompilerLintImpostorCommitSuppression`, and the lint rule fixtures listed below provide deterministic, offline evidence; they do not prove the undocumented endpoint's future behavior.

**Informative attribution:** Selected AST checks build on [zizmor's security research and audit definitions](https://docs.zizmor.sh/audits/). Credit for the upstream `artipacked`, `cache-poisoning`, `excessive-permissions`, `obfuscation`, `template-injection`, and `unpinned-uses` audits, their names, and remediation guidance belongs to the [zizmor maintainers and contributors](https://github.com/zizmorcore/zizmor). zizmor is [MIT-licensed](https://github.com/zizmorcore/zizmor/blob/main/LICENSE). gh-aw's Go checks are independent, scoped implementations informed by those audits and repository findings, not embedded zizmor code or a claim of equivalent coverage, severity, suppression behavior, or upstream endorsement. The [Workflow Linters reference](/gh-aw/reference/workflow-linters/#historical-zizmor-regressions) links the original audits and distinguishes them from gh-aw regression evidence.

Rules with a known compiler threat mapping MUST declare its `CTR-*` ID in `Rule.ThreatRuleID`. A rule covering several threats MUST instead list them in `Rule.FindingThreatRuleIDs`, and each finding MUST select one of them. The runner MUST attach the registered reference to findings and coverage warnings, replacing any finding-selected ID not registered for that rule; CLI text, JSON diagnostics (`threat_rule_id`), and rule listings MUST expose it. Unmapped extension rules MAY omit the field, and JSON MUST omit an empty reference. Registry contracts verify the built-in mappings below. The [Workflow Linters reference](/gh-aw/reference/workflow-linters/) documents user-facing checks and analysis boundaries separately from CLI usage.

| Threat rule | AST lint rule | Observable invariant | Implementation and evidence |
|---|---|---|---|
| CTR-001 | `permission-scope` | Explicit declarations avoid blanket `write-all` grants and invalid OIDC `id-token: read`. Scoped writes and OIDC issuance are not automatically violations; authorization remains outside this check. | `pkg/workflow/lint/permission_scope.go`, `permission_scope_test.go` |
| CTR-002 | `action-pin` | Remote actions and reusable workflows use immutable commit references; Docker actions use immutable digests. Local references are not remote supply-chain pins. | `pkg/workflow/lint/integrity.go`, `integrity_test.go` |
| CTR-002 | `impostor-commit` | Full-SHA remote action and reusable-workflow references warn in both strict and non-strict mode when an injected verifier reports an existing commit outside the upstream repository's branches and tags. Existing strict pinning obligations remain unchanged. | `pkg/workflow/lint/impostor_commit.go`, `impostor_commit_test.go` (`TestImpostorCommitRule`, `TestImpostorCommitAuthoredSuppressions`, `TestImpostorCommitNilJob`), `rule_contract_test.go`; `pkg/workflow/action_commit_reachability.go`, `action_commit_reachability_test.go` |
| CTR-003 | `tool-scope` | Authored shell refusal does not contradict CLI/gh proxies; minimum-integrity bypass declares shell intent; cache memory avoids repository-wide scope. Missing prerequisites defer when imports may supply them. Does not infer engine enforcement capabilities or resolved tool permissions. | `pkg/workflow/lint/tool_policy.go`, `ast_policy_test.go` |
| CTR-004 | `sandbox-config` | Authored configuration does not explicitly disable the agent sandbox or enable internal agent/MCP command, environment, argument, image, or version overrides. Does not prove effective sandbox command identity or enforcement. | `pkg/workflow/lint/sandbox_policy.go`, `ast_policy_test.go` |
| CTR-005 | `custom-job-detection` | Custom jobs run before agent or after detection, including transitive paths. Downstream jobs directly need detection, and every runnable branch requires its job success when status functions override implicit success unless a `detection-gate: status-only` job passes the compiler's no-agent-data contract. Compiler-owned names, including generated maintenance jobs, are exempt in standalone Actions analysis; absent agent or detection disables Actions analysis. A companion AW document identifies authored top-level jobs; AW-only analysis does not resolve imports. The compiler separately enforces clean detection output for ordinary jobs, including warn mode. | `pkg/workflow/lint/custom_job_detection.go`, `custom_job_detection_test.go`, `rule_contract_test.go`; shared `pkg/workflow/aw/job_dependencies.go`, `job_dependencies_test.go`, `pkg/workflow/aw/status_only_job.go` |
| CTR-005 | `untrusted-roles-detection` | Authored `on.roles` containing `all`, combined with any trigger other than `schedule`, `workflow_dispatch`, `push`, or `merge_group` (unknown keys count as untrusted triggers), does not run with threat detection disabled by `false`, `enabled: false`, or `engine: false` without steps. A compiled `detection` job counts as enabled; a compiled `safe_outputs` job without `detection` counts as disabled, including when detection is disabled through imports. Strict mode rejects; non-strict mode warns. The diagnostic recommends the NVX microVM runtime when it is not selected, but NVX does not satisfy the policy. Does not infer runtime prompt-injection or sandbox-escape resistance. | `pkg/workflow/lint/untrusted_roles_detection.go`, `untrusted_roles_detection_test.go` |
| CTR-006 | `template-injection` | Known attacker-controlled expression strings are not interpolated directly into executable `run` text. Passing values through environment data is not direct template injection. Actor and user/login metadata (`github.actor`, `github.triggering_actor`, `*.user.login`) MUST be treated as attacker-controlled; numeric IDs and compiler step/job outputs are not sources. | `pkg/workflow/lint/template_injection.go`, `template_injection_test.go` (`TestTemplateInjectionSources`, `TestTemplateInjectionSafeExpressions`) |
| CTR-008 | `pull-request-target-roles` | An authored `pull_request_target` trigger does not combine with explicit `on.roles` containing `read` or `all`. Strict mode rejects regardless of checkout, risk acknowledgment, or feature flags. Non-strict mode warns unless the dangerous feature flag is boolean true. Does not infer checkout safety, imported roles, or generated authorization guards. | `pkg/workflow/lint/pull_request_target_roles.go`, `threat_policy_test.go` |
| CTR-008 | `pull-request-target-checkout` | Authored checkouts use the compiler's supported base-repository/ref forms or exact case-sensitive allowed literal pairs, without additional fetches. The literal allowlist path rejects expressions, wildcard/PR refs, omitted external refs, and wiki expansion. Omission is not explicit disablement. Missing checkout, missing literal pair operands, or an otherwise eligible pair's absent allowlist defers for unresolved imports. Strict mode errors and non-strict mode warns; risk acknowledgment and the role-warning opt-out do not suppress findings. Does not resolve imports or reconstruct generated checkout provenance. | `pkg/workflow/lint/pull_request_target_checkout.go`, `pull_request_target_checkout_test.go`; shared `pkg/workflow/checkoutpolicy/target.go`, `target_test.go`; `pkg/workflow/ast_threat_policy_test.go` |
| CTR-009 | `safe-output-shell-expansion` | Authored `safe-outputs.steps[*].run` scripts avoid the lexical parameter-transformation, indirection, command-substitution, and backtick patterns blocked by the compiler/harness. Arithmetic and ordinary variable expansion remain accepted. Shares the compiler detector, including its quoted/comment-text policy; does not infer safe-output identity from generated job names or inspect external scripts. | `pkg/workflow/lint/safe_output_shell_expansion.go`, `threat_policy_test.go`; `pkg/workflow/shellpattern/expansion.go`, `expansion_test.go` |
| CTR-010 | `prompt-expression` | Authored prompt interpolations are syntactically valid and single-line, with no dot or literal-index access to the shared blocked JavaScript property names. Uses the Actions lexer, so quoted closing delimiters remain expression data. Reports prompt-relative lines without values. Does not implement the full site-specific context allowlist, evaluate computed keys, inspect frontmatter expressions, or load imported prompt content. | `pkg/workflow/lint/prompt_expression.go`, `prompt_expression_test.go`; shared `pkg/workflow/taint/text.go`; `pkg/workflow/ast_threat_policy_test.go` |
| CTR-011 | `network-scope` | Authored `network.allowed` does not contain a bare wildcard, including alongside `defaults`. Does not infer effective firewall behavior, defaults, runtime additions, or missing prerequisites. | `pkg/workflow/lint/runtime_policy.go`, `policy_conversions_test.go`, `source_policy_test.go` |
| CTR-011 | `firewall-ssl-bump` | Nonempty literal `--allow-urls` (separate or equals form) in authored `sandbox.agent.args`, before `--`, requires enabled `--ssl-bump` or `--ssl-bump=true`; the last SSL setting wins, including `--ssl-bump=false`. These internal overrides compile only in non-strict mode. Any legacy `network.firewall` block is schema-invalid and requires migration, even with `ssl-bump: true`. Findings are errors in either mode; imported settings and runtime HTTPS enforcement are not inferred. | `pkg/workflow/lint/firewall_ssl_bump.go`, `threat_policy_test.go`; `pkg/workflow/firewall_lint_source_test.go`, `firewall_args_integration_test.go` |
| CTR-012 | `push-target` | A literal wildcard PR-branch target has authored author, title, or label constraints (`required-author`, `required-title-prefix`/`title-prefix`, `required-labels`/`labels`); a non-string `required-author` value fails explicitly. Defers missing-constraint findings when unresolved imports could supply them; does not infer checkout fetch coverage or repository visibility. | `pkg/workflow/lint/output_policy.go`, `policy_conversions_test.go` |
| CTR-013 | `image-argument` | Explicit job/service and authored MCP container image operands do not start with a hyphen. Does not inspect registries, infer package-manager operands, or resolve dynamic image expressions. | `pkg/workflow/lint/image_policy.go`, `ast_policy_test.go` |
| CTR-014 | `install-scripts` | Authored Node runtime configuration does not explicitly enable dependency install hooks. Does not infer imported runtime configuration or arbitrary package-install commands. | `pkg/workflow/lint/runtime_policy.go`, `policy_conversions_test.go`, `source_policy_test.go` |
| CTR-015 | `allowed-labels` | Authored issue, discussion, discussion-update, and pull-request creation label allowlists do not contain a bare wildcard. Required-label names remain literal; narrower allowed-label patterns are accepted. | `pkg/workflow/lint/output_policy.go`, `policy_conversions_test.go` |
| CTR-017 | `secret-leak` | Symbolic secrets do not reach modeled disclosure sinks through expression, environment, output, shell, file, or explicitly configured JavaScript flows. Coverage warnings identify unmodeled paths; JavaScript analysis requires an explicit native compiler and source configuration. | `pkg/workflow/lint/secrets.go`, `pkg/workflow/taint/`, `pkg/workflow/taint/taint_test.go`, `pkg/workflow/taint/javascript_test.go` |
| CTR-017 | `overprovisioned-secrets` | Computed secret names produce errors in all lint modes, including selectors reached through a JSON round-trip. AW lint inspects runtime credential fields without scanning comments, prompts, or grader code. Whole-context secrets exposure and authored remote `secrets: inherit` produce errors under strict AW policy, otherwise warnings; local inheritance warns. The compiler-generated call-workflow fallback exemption requires its existing provenance and shape checks. Literal references do not imply disclosure is permitted. | `pkg/workflow/lint/overprovisioned_secrets.go`, `overprovisioned_secrets_test.go`: `TestOverprovisionedSecretsSelectors`, `TestOverprovisionedSecretsRoundTripSelectorAlwaysErrors`, `TestOverprovisionedSecretsRuntimeCredentials`, Actions/AW inheritance and severity cases, compiler-fallback provenance, and cancellation; `pkg/workflow/compiler_lint_test.go`: comment-only compilation regression; `rule_contract_test.go` verifies mapping and read-only contracts. |
| CTR-017 | `otlp-secret-leak` | Secret-tainted values do not reach authored OTLP span/resource attribute maps or Actions environment bindings named `GH_AW_OTLP_ATTRIBUTES` and `OTEL_RESOURCE_ATTRIBUTES`. Actions AST analysis follows modeled environment bindings; AW-only analysis checks direct secret references. Diagnostics are value-free. Hard-coded credentials, arbitrary runtime values, and unresolved external inputs are not inferred, and the linter does not prove collector trust or compiler rejection. | `pkg/workflow/lint/otlp_secret_leak.go`, `otlp_secret_leak_test.go`; `pkg/workflow/taint/workflow.go` |
| CTR-018 | `version-check` | An authored AW document does not explicitly disable version integrity checking. | `pkg/workflow/lint/source_policy.go`, `source_policy_test.go` |
| CTR-020 | `conditional-import` | Authored AW configuration import entries do not contain `if`; runtime prompt conditionals are unaffected. | `pkg/workflow/lint/source_policy.go`, `source_policy_test.go` |
| CTR-021 | `workflow-run-scope` | `workflow_run` selects workflows and has branch scope, with strict/non-strict severity policy. | `pkg/workflow/lint/workflow_run_scope.go`, `workflow_run_scope_test.go` |
| CTR-026 | `job-timeout` | A specified job timeout is a positive integer literal, not a runtime expression. Native Actions omission is not an invented requirement to specify a timeout. | `pkg/workflow/lint/integrity.go`, `integrity_test.go` |
| CTR-031 | `private-to-public` | Authored AW GitHub tool configuration does not opt out of private-to-public flow protection, in blanket or server-list form. | `pkg/workflow/lint/source_policy.go`, `source_policy_test.go` |
| CTR-033 | `checkout-mode` | Repository-list expansion requires literal boolean opt-in. Literal lists cannot use single mode; multi mode requires an authored literal non-root prefix and nonempty scoped allowlist and cannot enable LFS, submodules, current identity, or wiki expansion. Missing prerequisites defer for unresolved imports. Does not prove runtime selector trust, repository visibility, App scope, or merged authorization. | `pkg/workflow/lint/checkout_policy.go`, `ast_policy_test.go` |
| CTR-034 | `fork-association` | Explicit fork association admission uses GitHub's uppercase enum; empty lists and repository wildcard patterns are valid. Does not reconstruct generated same-repository/fork admission guards or infer secret availability. | `pkg/workflow/lint/fork_policy.go`, `ast_policy_test.go` |
| CTR-035 | `safe-output-credentials` | Authored safe-output step fields do not reference compiler-minted `*-app-token` step outputs unless an authored step declares that ID. | `pkg/workflow/lint/safe_output_credentials.go`, `safe_output_credentials_test.go` |
| CTR-036 | `safe-output-credentials` | Authored safe-output `run` and `actions/github-script` steps do not write `GITHUB_ENV`/`GITHUB_PATH` or call `core.exportVariable`/`core.addPath`. | `pkg/workflow/lint/safe_output_credentials.go`, `safe_output_credentials_test.go` |
| CTR-037 | `safe-output-credentials` | Authored safe-output `actions/checkout` steps set literal `persist-credentials: false`. | `pkg/workflow/lint/safe_output_credentials.go`, `safe_output_credentials_test.go` |
| CTR-038 | `safe-output-credentials` | Authored safe-output `run` scripts do not modify handler inputs under `/tmp/gh-aw`, `GH_AW_AGENT_OUTPUT`, `GH_AW_SAFE_OUTPUTS`, or the runner-temp `gh-aw` directory. Lexical only; does not follow variables or subprocesses. | `pkg/workflow/lint/safe_output_credentials.go`, `safe_output_credentials_test.go` |
| CTR-008, CTR-039 | `dangerous-triggers` | Advisory target-trigger warnings and comment-trigger warnings correlated with effective actor admission and GitHub integrity filtering, including AW commands, compiler-resolved roles/tools, and AW-origin suppressions. Trusted roles, approved/merged filtering without lockdown override, or explicit GitHub disablement suppress only comment exposure; unknown filtering alone is not a finding. Literal AW target-risk acknowledgment suppresses only CTR-008; compiler deduplication requires actual validator emission. Does not attest tool-content integrity, code safety, or external event-policy enforcement. | `pkg/workflow/lint/dangerous_triggers.go`, `dangerous_triggers_test.go`; `pkg/workflow/compiler_lint.go`, `compiler_lint_test.go` |

`pkg/workflow/lint/repository_workflows_test.go` applies the registered checks to repository lock files and companion AW documents. `pkg/workflow/lint/rule_contract_test.go` requires positive and negative fixtures for every registered rule and supported AST, including strict/non-strict AW severity, read-only inputs, and repeatable diagnostics. `pkg/cli/lint_workflow_test.go` exercises default execution and preserves diagnostics from independent rules even when another rule fails.

Secret-leak coverage diagnostics remain available from the AST runner. The CLI hides these warnings in normal text/JSON output and restores them with `--debug`; it MUST NOT hide error findings, analysis failures, or other rules' warnings. Presentation filtering is not additional analysis coverage or evidence of safety. JavaScript object-rest modeling preserves member provenance rather than tainting every copied member from a credential-bearing sibling.

During compilation only, the compiler MAY suppress warning-level `artipacked` diagnostics for compiler-generated PR checkout steps in `safe_outputs` with literal `persist-credentials: true`. Trusted safe-output handlers require these retained credentials for later authenticated Git operations. Both checkout exceptions in this section MUST use exact step origins recorded in the current compilation and preserve them through step insertion and rendering. A job name, checkout action, surrounding block, or identical YAML MUST NOT establish ownership. Steps without a recorded origin MUST NOT qualify. The compiler MUST reject provenance that cannot be indexed or aligned with the emitted step sequence, and MUST reset provenance before building each workflow's jobs.

The exception MUST NOT suppress authored steps (including identical copies), steps in other jobs, other rules, error findings, or analysis failures. Standalone `gh aw lint` MUST retain its normal `artipacked` diagnostics, including for compiled lock files, because it has no compiler-local provenance. The exception does not change checkout credential persistence, token selection, per-checkout authentication, cleanup, permissions, or runtime authorization, and adds no `CTR-*` rule.

Implementation: `pkg/workflow/checkout_step_origins.go` and `compiler_lint_checkout_cleanup.go`, with `safe_outputs` origins captured in `compiler_safe_outputs_steps.go`. Evidence: `TestCompilerLintRetainedCheckoutException`, `TestCompilerLintRetainedMultiRepoCheckouts`, `TestCompilerLintGeneratedPRCheckoutSteps`, and `TestCompilerLintGeneratedPRCheckoutTransformations`. Standalone checkout-policy regressions remain in `pkg/workflow/lint/zizmor_regression_test.go`.

Separately, compilation MAY suppress warning-level `artipacked` findings for compiler-generated agent checkouts with literal `persist-credentials: true` immediately followed by the compiler's exact cleanup-and-verification step. The immediately following step MUST also have compiler-recorded origin and exactly match `generateCheckoutCredentialsCleanupStep`, including both cleanup and fail-closed credential verification; intervening steps, altered commands, conditions, or error-handling overrides MUST NOT qualify. The checkout path MUST be statically proven to place `.git/config` within both scripts' workspace discovery limit (`find -maxdepth 15`): at most 13 normalized directory components beneath the workspace. Omitted paths denote the workspace root. Deeper paths, expressions, absolute paths, parent traversal, and paths with uncertain separator or line-boundary semantics MUST retain their warnings. This exception MUST NOT change standalone lint, other findings, runtime YAML, or per-checkout credentials. Implementation: `compiler_lint_checkout_cleanup.go`, with capture in `compiler_yaml_checkout.go`; evidence: `TestCompilerLintVerifiedCheckoutCleanup`, `TestCheckoutWithinCleanupDiscoveryUnknownPaths`, `TestCompilerLintVerifiedCleanupMultiRepo`, `TestCompilerLintGeneratedCheckoutCleanup`, and `TestCompilerLintCheckoutCleanupProvenanceErrors`.

Source-only checks accept an AW AST independently or as a companion and skip native Actions without that evidence. They inspect authored frontmatter only; they do not recursively load imports or reconstruct compiler/CLI policy overrides. Version-check, private-to-public, install-scripts, and network-scope findings follow authored strict policy; conditional imports and bare allowed-label wildcards are always errors. Blanket write grants follow the same authored strict policy, while invalid OIDC read grants are always errors. Push-target findings remain warnings regardless of strict mode and defer when imports may supply constraints. Explicit domain allowances mixed with `defaults` do not hide a bare wildcard from network-scope, unlike the compiler's existing early-default acceptance.

Pull-request-target-roles follows authored strict policy; only its non-strict warning can be suppressed by `features.dangerously-allow-roles-read-and-pull-request-target: true`. That suppression never affects other rules. Safe-output-shell-expansion and firewall-ssl-bump findings are always errors. Safe-output-credentials follows authored strict policy and reports script-relative paths without script values. The shell check returns script-relative locations and pattern categories without script values; it checks every authored safe-output step and shares the compiler's lexical detector rather than treating ordinary Actions shell substitutions as forbidden.

Pull-request-target-checkout also follows authored strict policy and is independent of trigger-risk acknowledgment and role-warning suppression. It shares base-ref and literal-pair predicates with compiler validation, without treating parsed Actions jobs as evidence of AW checkout policy. Prompt-expression findings are always errors, including malformed interpolations that prevent further expression traversal. Its blocked-property check follows case-insensitive Actions property semantics; ordinary string literals are not treated as property access.

Remaining obligations require evidence beyond the parsed ASTs supplied here. Full CTR-001 authorization requires trusted job-purpose policy distinguishing agent privileges from intended safe-output writes. The remaining CTR-004/005/011/019 obligations need trusted command identity and effective sandbox, firewall, output-route, or success-gating semantics. The remaining CTR-008 obligations, CTR-028/030, and the remaining CTR-033/034 obligations need resolved imports, checkout/trigger provenance, guarded-expression reasoning, resolved authorization, or runtime repository metadata. The remaining CTR-003/010/013 obligations and CTR-016/023 need resolved tool/engine capabilities, site-specific expression policy, package operand semantics, or manifest history; full CTR-012 gating needs merged constraints and repository evidence. CTR-007/022/025/027/029/032 include content, subprocess, provenance, or runtime obligations not proven by static field predicates. No rule infers those obligations using raw YAML, helper basenames, or command substring matching. CTR-032 marker persistence specifically requires destination API evidence; host-side `MCP-COMPILE-*` capability boundaries are not generated-workflow properties.

#### 7.4.1 Generated Admission-Output Gating

Generated references to `needs.activation.outputs.admission-*` MUST follow effective admission enablement. When admission is disabled, agent, threat-detection, evals, and conclusion usage/session steps MUST NOT reference those outputs. Dry-run agent, threat-detection, and evals execution MUST NOT receive admission-result or admission-budget environment bindings. When enabled, component execution MUST select its corresponding budget output: `admission-max-ai-credits`, `admission-max-ai-credits-threat-detection`, or `admission-max-ai-credits-evals`. Conclusion usage/session generation MUST include admission metadata only when admission is enabled, preserve independently required grader, daily-credit guardrail, and job-duration bindings, and omit its step `env` block when no bindings remain.

Dry-run compilation retains the admission job, activation's forwarded admission outputs, and admission conclusion reporting when admission is enabled. Conclusion usage/session generation MUST retain admission metadata in this mode; recording the admission decision is distinct from applying its budgets to component execution.

This is a compiler-generated graph/expression correctness requirement supporting lint accuracy, not a new `CTR-*` threat class or an exception to lint analysis. It MUST NOT enable admission merely to satisfy lint, suppress authored findings, or change permissions or checkout authentication. Existing lock files require regeneration to remove stale disabled-admission references; the lock-file schema is unchanged.

Implementation is in `pkg/workflow/compiler_admission.go`, `awf_env.go`, `evals_steps.go`, `threat_detection_external.go`, and `notify_comment.go`. Evidence in `compiler_admission_test.go` covers repository/workflow opt-in combinations, disabled and dry-run component environment bindings, component budget selection across engines and detection paths, and lint-enabled compilation across both opt-in and dry-run states with and without detection/evals jobs. Compilation regressions require zero warnings and verify that dry-run retains admission jobs, forwarded outputs, and conclusion metadata without binding execution budgets. `notify_comment_test.go` verifies absence of admission bindings when disabled and preservation of independent guardrail/job-duration bindings, including omission of an empty step environment. These regressions do not establish live admission-service availability or runtime budget enforcement.

#### 7.4.2 Privileged Custom-Code Review Diagnostics

The default Actions/AW AST registry MUST include `privileged-checkout` and `artifact-execution` as warning-level review diagnostics in both strict and non-strict mode. They MUST remain distinct from mandatory compiler rejection, runtime actor authorization, immutable revision approval, and artifact provenance verification. They do not add a `CTR-*` identifier or claim complete CTR-008 or CTR-021 conformance. Disabling lint removes these diagnostics, not the independent strict `pull_request_target` policy or direct template-injection protections.

`privileged-checkout` MUST inspect explicit execution steps when the declared triggers include `pull_request_target`, `workflow_run`, `issue_comment`, `repository_dispatch`, `pull_request_review`, or `pull_request_review_comment`, including mixed triggers. It MUST warn for true or dynamic `actions/checkout` `allow-unsafe-pr-checkout` values, direct PR-head/dispatch/upstream-head checkout selectors, literal `refs/pull/` refs, direct `gh pr checkout`, and supported direct Git source-selection calls. Selectors include `github.event.pull_request.merge_commit_sha` and `github.event.workflow_run.head_commit.id`; fetch refspecs include an optional force marker. Plain clone analysis MUST inspect the repository operand, not its destination. Boolean and string literal false values, including literal false expressions, MUST NOT produce an opt-out finding. Source expressions MUST be parsed rather than inferred from quoted expression text; multiline interpolations MUST remain atomic during shell analysis without losing original offsets or diagnostic lines. Safe base selectors, harmless Git/gh inspection, and unrelated trusted custom actions MUST NOT be blanket-rejected. Fetch warnings identify source selection, not demonstrated execution or exploitation.

An exact `github.event.pull_request.merge_commit_sha` checkout MUST be exempt from the selector warning when the same job or step condition syntactically requires boolean `github.event.pull_request.merged` to be true, either directly or through equality with literal `true`. A conjunction MAY establish that requirement through any operand; every operand of a disjunction MUST establish it. The proof MUST also follow declared `needs` edges when downstream execution requires the guarded job's success, including implicit job-level `success()` semantics. With a status override, an explicit dependency-success condition or the conjunction of `!cancelled()` and a non-skipped dependency result MAY propagate that proof; an unqualified `always()`, a bare non-skipped check, or step-level `success()` MUST NOT establish dependency success. Missing dependencies, unknown conditions, quoted reference text, `closed` alone, and bypassing disjunctions MUST NOT establish the exemption. Graph traversal MUST terminate on cycles and honor cancellation, and a supplied Actions graph MUST take precedence over companion AW guards. Other selectors, fork repositories, and unsafe opt-outs MUST remain independently checked. This exception identifies landed merge history; it MUST NOT infer arbitrary upstream-output authorization or relax mandatory strict `pull_request_target` enforcement.

`artifact-execution` MUST inspect `workflow_run` execution blocks for recognized cross-run downloads through `actions/download-artifact` with an explicit cross-run `run-id` and potentially nonempty `github-token`, or `dawidd6/action-download-artifact`. Explicit current-run `github.run_id` selectors MUST be exempt; omitted built-in `run-id` and omitted or statically empty built-in tokens MUST retain current-run semantics. Dynamic tokens remain potentially cross-run. Cross-run extraction into the workspace root, a workspace ancestor, or an unknown destination MUST produce a review warning because artifacts may overwrite executable code or configuration. Subsequent modeled direct script/interpreter calls, local action paths, and supported package/build commands inside the literal download destination in the same execution block MUST warn, with a related download location. Bare `npm run` and `npm run-script` without a script name MUST NOT count as execution sinks. Step, job, and workflow working-directory defaults MUST be considered. Workspace Actions expressions MUST be parsed independently of whitespace or literal bracket-access spelling. Action-input shell variables MUST remain literal; supported workspace expansions in original shell operands MUST be distinguished from unknown expressions, never inferred from masking placeholders. Destination containment MUST account for workspace ancestors and filesystem roots. Dedicated-directory data-only consumers, earlier execution steps, and unrelated jobs MUST NOT be treated as demonstrated artifact execution. Producer success, branch filters, and repository identity MUST NOT be represented as artifact authenticity.

Both rules MUST emit value-free diagnostics, preserve the input ASTs, and prefer the supplied Actions execution graph over companion AW execution steps. Analysis MUST remain offline and deterministic. Existing action-pin metadata identifies reviewed defaults, not a complete affected-version database; historical and unknown checkout SHAs MUST NOT be labeled vulnerable without authoritative affected-version evidence. Full-SHA pinning MUST remain recommended, independently of whether a selected release contains newer guards.

Artifact paths MUST also resolve `runner.temp` expressions and direct `RUNNER_TEMP` shell expansions against a distinct symbolic root. Known temporary-directory data consumers MUST NOT be classified as unknown destinations or workspace overwrites, but modeled execution from those directories MUST remain warned. Literal action-input shell variables, unsupported expansions, path traversal into the workspace or an ancestor, and indirect consumers MUST retain their independent handling and coverage limits.

These are bounded static checks, not whole-program safety proofs. Arbitrary environment indirection, `cd`, nested command strings, aliases, command wrappers/options, other interpreters, third-party action internals, cross-job flows, and dynamically computed paths remain outside modeled execution coverage. Malformed modeled shell syntax MUST produce an incomplete-analysis warning; unsupported or unknown shells are not analyzed. Implicit Windows PowerShell MUST NOT be parsed as Bash; explicit supported shell overrides MUST take precedence. A clean result MUST NOT imply these unmodeled paths are safe, or that author-owned validation and provenance checks have been verified.

| Diagnostic | Implementation | Regression evidence |
|---|---|---|
| `privileged-checkout` | `pkg/workflow/lint/privileged_checkout.go`, `privileged_checkout_guard.go`; shared execution traversal, action-input booleans, Actions expression analysis, dependency guards, and Bash/sh AST parsing | `TestPrivilegedCheckoutInputs`, `TestPrivilegedCheckoutMergedGuards`, `TestPrivilegedCheckoutDependencyGuards`, `TestPrivilegedCheckoutGeneratedMergedChain`, `TestPrivilegedCheckoutGuardCyclesAndCancellation`, `TestPrivilegedCheckoutUnknownGuardExpressions`, `TestPrivilegedCheckoutCommands`, `TestPrivilegedCheckoutTriggersAndPins`, `TestPrivilegedCodeTraversalAndFailures` |
| `artifact-execution` | `pkg/workflow/lint/artifact_execution.go`; shared execution traversal and Bash/sh AST parsing | `TestArtifactExecutionSinks`, `TestArtifactDownloadBoundary`, `TestArtifactDownloadTokenBoundary`, `TestArtifactPathResolution`, `TestArtifactTemporaryDirectories`, `TestArtifactOriginalOperandOffsets`, `TestArtifactExecutionOrderingAndScopes`, `TestArtifactExecutionAWPostSteps`, `TestArticleArtifactChain` |
| Shell defaults and original-source offsets | `pkg/workflow/lint/privileged_checkout.go`; shared shell selection and interpolation masking | `TestPrivilegedShellMultilineInterpolations`, `TestPrivilegedShellRunnerDefaults`, `TestPrivilegedShellSkipsPowerShellSyntax`, `TestPrivilegedShellAWDefaultsAndContainers` |
| Registry, compiler wiring, and incomplete analysis | `pkg/workflow/lint/lint.go`, `pkg/workflow/compiler_lint.go` | `TestEveryBuiltInRulePositiveAndNegative`, `TestCompilerLintPrivilegedCodeDiagnostics`, `TestPrivilegedCodeMalformedShellCoverage` |

### 7.5 Proxy Startup Diagnostic Privacy Mapping

These supporting runtime controls implement Section 5.2.2; they are not additional AST lint coverage or a new compiler threat rule.

| Boundary | Implementation | Concrete evidence |
|---|---|---|
| Proxy forwarding without values in arguments | `actions/setup/sh/start_cli_proxy.sh`, `actions/setup/js/start_mcp_gateway.cjs`, shared `actions/setup/js/constants.cjs` | `actions/setup/js/start_cli_proxy.test.cjs`, `actions/setup/js/start_mcp_gateway.test.cjs`: all six variable names, unset/empty values, internal-host exclusions, and explicit gateway override precedence. |
| Console redaction before publication | `actions/setup/js/redact_cli_proxy_diagnostics.cjs`, `redact_secrets.cjs`, `add_mask_redaction.cjs`, `mask_value_matcher.cjs`, `start_mcp_gateway.cjs` | `actions/setup/js/redact_cli_proxy_diagnostics.test.cjs`, `start_cli_proxy.test.cjs`, `start_mcp_gateway.test.cjs`: raw/escaped values, late registrations, upstream failure, and both overlap directions. |
| Private capture and fail-closed CLI publication | `actions/setup/sh/start_cli_proxy.sh`, `actions/setup/js/start_mcp_gateway.cjs` | `actions/setup/js/start_cli_proxy.test.cjs`: artifact-root confinement, byte/line limits, capture/sanitizer/cleanup failures, and original startup status; `actions/setup/js/start_mcp_gateway.test.cjs`: owner-only stderr capture and configuration-stdout separation. |

### 7.6 Universal-Consumer Provider Credential Isolation

For `provider-env-mode: universal-llm-consumer` with a `copilot/` model, the
shared provider profile MUST supply the real credential as
`COPILOT_GITHUB_TOKEN` and MUST NOT alias it to `OPENAI_API_KEY` or
`CODEX_API_KEY`. This requirement applies both to
`secrets.COPILOT_GITHUB_TOKEN` and to `github.token` selected by
`copilot-requests: write`, independently of strict mode and sandbox enablement.
Provider destination allowlists do not establish credential audience: a
credential-shaped startup environment variable can enable an unintended
upstream adapter even when the client selects a different gateway.

When AWF is enabled, behavior-defined universal-consumer Copilot execution
MUST introduce the OpenAI-compatible client key as a non-secret placeholder
inside the sandbox's engine command, after AWF credential discovery. The
compiler MUST NOT place this placeholder in the runner step's
`OPENAI_API_KEY`; a non-credential sentinel variable such as
`COPILOT_DUMMY_BYOK` MAY carry it into the sandbox. Harness and direct-command
execution, including protected session capture, MUST preserve this boundary.
Sandbox-disabled execution MUST NOT gain the sandbox-only placeholder.
The Copilot `OPENAI_BASE_URL` alias MUST continue to select the Copilot
gateway when AWF is enabled. Anthropic and OpenAI/Codex credential profiles
and non-universal execution modes MUST retain their existing behavior.

| Boundary | Implementation | Concrete evidence |
|---|---|---|
| Provider-scoped credentials and gateway aliases | `pkg/workflow/universal_llm_consumer_engine.go`: `getUniversalLLMBackendProfile`, `ApplyUniversalProviderEnv` | `TestUniversalLLMConsumerEngine_CopilotCredentialIsolation`, `TestUniversalLLMConsumerEngine_NonCopilotCredentials`, `TestUniversalLLMConsumerEngine_ProviderURLsFollowNetworkTopology`: both Copilot credential sources, sandbox enabled/disabled, other providers, and gateway topology. |
| Sandbox-only client placeholder | `pkg/workflow/behavior_defined_engine.go`: `buildBehaviorDefinedExecutionEnv`, `buildFirewallCommand` | `TestBehaviorDefinedEngine_CopilotClientKey`, `TestBehaviorDefinedEngine_ProtectedCopilotClientKey`, `TestBehaviorDefinedEngine_NonUniversalProviderEnv`: direct/harness execution, protected capture, sandbox disablement, and unrelated modes. |
| Startup/client environment separation and emitted YAML | `pkg/workflow/behavior_defined_engine_provider_test.go` | `TestBehaviorDefinedEngine_CopilotAWFStartupEnvironment` executes the generated AWF invocation against a fake startup function with synthetic credentials; `TestBehaviorDefinedEngine_CompiledCopilotCredentials` compiles both credential modes and checks the emitted key placement. |

The fake startup test establishes command quoting and placeholder timing; it
does not execute AWF, prove deployed credential exclusion, or contact upstream
providers. This mapping adds no claim about partial-key redaction in upstream
error artifacts. Explicit author-owned credential overrides and external
engine definitions remain separately reviewable trusted configuration.
Operators MUST recompile and deploy existing locks with the fixed compiler;
previous runs and uploaded artifacts are not repaired by regeneration.

### 7.7 Experimental Pull Request Merge Authorization

`merge-pull-request` MUST remain experimental. The compiler MUST validate and serialize workflow-owned `required-checks` and `required-approvers` without exposing them as agent-overridable tool-call arguments. Entries MUST be nonempty strings, and approvers MUST be valid GitHub identifiers. The live handler MUST receive `checks: read` even when `required-checks` is omitted, because branch-policy check requirements are discovered at runtime. Global and per-handler GitHub App tokens MUST request the same permission; staged execution retains its read-only lookup permissions. The compiler MUST reject a missing or empty `allowed-base-branches` list, entries consisting only of `*` and `/`, and patterns containing expressions, negation, character classes, braces, extglobs, `?`, `+`, or backslash escapes, and MUST serialize the list to the handler as `allowed_base_branches`; destination scope MUST NOT be inferred from `allowed-branches`. Existing target authorization, repository allowlisting, default maximum of one operation, and refusal of default/protected base branches MUST remain unchanged.

The runtime handler MUST pass the evaluated PR head SHA as the merge API's expected `sha`. A mismatch MUST fail without retrying that mutation; any subsequent request requires fresh evaluation. Review-summary reads MUST fail closed on missing PR/thread data, unknown decision values, missing resolution flags, malformed pagination, repeated continuation cursors, or a head different from the evaluated revision. API errors MUST remain failures, with useful diagnostics.

Workflow `required-checks` MUST be unioned with branch-policy requirements. Every named check run MUST complete with `success` on the evaluated head; missing, pending, skipped, neutral, failed, or wrong-revision checks MUST block merging. A newer queued rerun MUST NOT be hidden by an older successful run. Missing app identities or multiple apps publishing the same required name MUST block merging rather than selecting a producer arbitrarily. The compiler MUST reject required names matching the workflow's resolved agent-controlled `create-check-run` name, including default and suffixed names. These controls match check-run names, not legacy commit-status contexts or authenticated expected producer identities. If the requirement union is empty, live and staged execution MUST NOT query check runs or return check-run metadata; no CI success is implied.

When `required-approvers` is nonempty, at least one allowlisted human account MUST have a current `APPROVED` review on the evaluated head. Matching is case-insensitive; the PR author, bot accounts, and authenticated merge identity MUST NOT supply authorization. Later decisive review state supersedes earlier approval by validated submission time, not creation ID; missing/invalid timestamps or ambiguous same-reviewer ordering MUST block authorization. Dismissed approvals and active changes requested MUST block authorization. Empty or omitted approval policy imposes no affirmative approval requirement: a null review decision is not proof of human consent.

Before either a merge or staged preview, the handler MUST revalidate PR policy fields, branch restrictions, the open upstream PR, review evidence, configured approvals, and required checks. Changed policy evidence or non-passing checks MUST block execution. Evaluated results MUST retain decision evidence, including available head/base revisions, gate configuration/results, successful check-run IDs, approval login/review/commit provenance, and evaluation/revalidation timestamps when reached. Failures retain partial evidence; idempotent already-merged success does not claim a fresh policy evaluation.

Asynchronously computed mergeability fields MUST NOT be compared as stable authorization inputs. Final revalidation MUST handle pending mergeability with bounded retries and MUST block if mergeability remains unconfirmed or conflicts are reported; stable policy inputs MUST still match the evaluated snapshot after those reads. Retrying read-only mergeability queries MUST NOT retry the merge mutation.

Results and decision evidence MUST designate returned metadata and failure details as untrusted data. Agent-facing tool contracts MUST instruct consumers not to treat those values as instructions or authority; this designation is not isolation or a guarantee against semantic prompt injection. Exact policy values and approval provenance MUST remain available for deterministic checks, revalidation, and audit.

The handler's `merge_pull_request:` debug records MUST contain only fixed event/phase names, counts, and booleans, excluding identities, revisions, metadata values, credentials, and raw errors. Label and allowed-pattern informational logs MUST report counts instead of raw text. Merge-rejection and caught-operation error logs MUST report status or phase rather than raw API diagnostics; structured untrusted results retain useful error details. These scoped logging controls do not establish that all existing operational logs or returned evidence are private, sanitized, or isolated from an LLM.

| Boundary | Implementation | Concrete evidence |
|---|---|---|
| Authored policy, validation, serialization, and permissions | `pkg/workflow/merge_pull_request.go`, `compiler_validators.go`, `safe_outputs_handler_registry_pull_requests.go`, `safe_output_handlers.go`; `pkg/parser/schemas/main_workflow_schema.json` | `TestMergePullRequestExplicitPolicies`, `TestMergePullRequestRejectsAgentControlledChecks` (explicit/default/suffixed names), `TestMainWorkflowSchema_MergePullRequestPolicies`, `TestMergePullRequestAllowedBaseBranches`, `TestMergePullRequestAllowedBaseBranchesCompilation`, `TestMainWorkflowSchema_MergePullRequestAllowedBaseBranches`, `TestCompileMergePullRequestCheckPermissions` (omitted/configured checks with Actions/global/per-handler App tokens), existing merge configuration/target and staged permission tests. |
| Revision-bound mutation, complete reviews, CI/approval provenance, and staged parity | `actions/setup/js/merge_pull_request.cjs` | `actions/setup/js/merge_pull_request.test.cjs`: missing/malformed/stale review evidence, pagination, SHA mismatch without mutation retry, changed policy state, bounded mergeability retries, CI outcomes and queued reruns, missing/ambiguous producers, no check reads/metadata with empty requirements in live/staged mode, submission-vs-creation ordering, invalid/ambiguous review timestamps, same-count approval replacement, and preserved authority limits. |
| Untrusted output and scoped log minimization | `actions/setup/js/merge_pull_request.cjs`; `actions/setup/js/safe_outputs_tools.json` | `actions/setup/js/merge_pull_request.test.cjs`: untrusted result/evidence markers, exact instruction-like metadata comparisons, label/pattern count-only informational logs, raw rejection/error details retained in results but omitted from corresponding logs, and structural-only debug records on success/failure/staged paths. |
| Experimental status and threat-warning abort behavior | `pkg/workflow/compiler_validators.go`, `actions/setup/js/safe_output_handler_manager.cjs` | `TestMergePullRequestExperimentalWarning`; `actions/setup/js/safe_output_handler_manager.test.cjs` merge-warning abort regression. |


These are compiler wiring and mocked runtime regressions, not live GitHub merge or deployment evidence, and add no `CTR-*` identifier. GitHub atomically enforces only the expected head SHA; base state, branch policy, checks, and reviews retain a race window after final reads. Labels, titles, and branch names are filters, not authorization. Operators must protect workflow policy and CI producers and keep approval credentials outside the acting agent's control; a human account type cannot prove a person rather than automation used those credentials. The handler does not revoke other tools' powers or isolate approval authority by itself. A revert is a compensating change and does not undo downstream deployments, published artifacts, external effects, or data migrations. The full operational contract is in the [safe-output merge specification](../docs/src/content/docs/specs/safe-outputs-specification.md#type-merge_pull_request).

### 7.8 Runtime Import Boundary Mapping

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Prompt-tree trust provenance | `actions/setup/js/interpolate_prompt.cjs`, `runtime_import.cjs` | `interpolate_prompt.test.cjs` covers the root and local/nested nodes. `runtime_import.test.cjs` covers author labels on local and cached imports. `runtime_import_target_policy.test.cjs` covers remote rejection before cache/dedup access, including remote targets nested in local files. |
| Generated prompt-action compatibility | `pkg/workflow/credential_free_prompt.go` | `credential_free_prompt_test.go` covers retained action/version comments, non-secret token input, runtime cleanup, output routing, and unchanged shell steps. `wasm_golden_test.go`: `TestWasmGolden_AllEngines` tracks expected generated prompt steps across engines. Golden comparisons check compiler output, not live action initialization or pre-startup credential isolation. |
| Local author bindings and credential-free prompts (CTR-010/017) | `pkg/workflow/conditions/expression_safety_validation.go`, `runtime_import_validation.go`, `compiler_yaml_prompt.go`, `credential_free_prompt.go`; `actions/setup/js/author_prompt.cjs`, `runtime_import.cjs` | `runtime_import_env_validation_test.go`: `TestRuntimeImportExpressionSafetyScope`, `TestCompilerRuntimeImportBindsNestedEnv`, `TestCompilerMainPromptPreservesEnvBindings`, and `TestRuntimeImportAnalysisBindsAuthorEnv` cover shared local/main capabilities, nested imports, comments, and runtime/inline/inlined-import modes. `env_secrets_validation_test.go`: `TestCompileEnvCredentialReferences` covers `github.*`, `toJSON(github.*)`, whole-context, computed, and token references across `env` and `engine.env` in strict and non-strict modes, with non-credential controls. `credential_free_prompt_test.go` covers the retained GitHub-script action with non-secret token input, post-initialization environment cleanup, preserved output routing and shell steps, absence of an authenticated module client, and secret-backed binding rejection. `TestCompilerPromptConfigurationVariableBoundary` and `TestPromptValueUsesCredentials` distinguish explicit non-secret configuration aliases from direct `vars` access and secret/token-backed compound expressions across strict/non-strict main and nested-local sources. `runtime_import.test.cjs` and expression fuzz tests retain direct evaluator token denial. `create_prompt.test.cjs` covers compiler-bound local conditions, literal values, and bounded nesting. |
| Event-derived work-claim data | `actions/setup/js/create_prompt.cjs`, `prompt_literal_values.cjs` | `create_prompt.test.cjs` covers data-only guidance, JSON assignment fidelity and escaped tags, literal import/conditional/skill/sub-agent markers, deferred-placeholder denial, preserved authored branches and claim-completion guidance, split prompt outputs, and unchanged prompts for unrelated event bodies. |
| Local-only targets and no prompt-assembly networking | `pkg/workflow/runtime_import_validation.go`; `actions/setup/js/runtime_import.cjs` | `pkg/workflow/runtime_import_target_policy_test.go` covers rejection of every remote target, including public HTTPS, nested imports, optional/ranged/deprecated forms, and false conditionals across runtime/inline/inlined-import modes. `actions/setup/js/runtime_import_target_policy.test.cjs` spies on fetch, HTTP(S), DNS, TCP, and TLS interfaces; covers rejection before cache/dedup access, value-free target diagnostics, unchanged ordinary URL references, and preserved local nesting/ranges/optional files. `runtime_import.test.cjs` retains repo-root path, inline definition, and symlink regressions. |

Deterministic regressions assert that prompt assembly does not call network interfaces; they do not prove agent-side network routing, tool availability, public-service trust, arbitrary credential redaction, or local-file trust. Existing AST `prompt-expression` checks remain a bounded source-form subset. No new `CTR-*` or compliance-test identifier is introduced.

### 7.9 Safe-Output Staging Ownership Boundary

The normative asset contract is [Safe Outputs: Asset Staging Ownership and Transport](../docs/src/content/docs/specs/safe-outputs-specification.md#asset-staging-ownership-and-transport). Before gateway configuration serialization/publication, startup MUST apply that contract's default identity and writable container-local `HOME` to both built-in `agenticworkflows` and `safeoutputs` backend containers. The rootless default MUST drop all capabilities and set no-new-privileges; rootful security options remain unchanged for compatibility. Rootless detection MUST use the resolved backend Docker socket explicitly; if detection fails, startup MUST warn and use the rootful runner UID/GID identity. Explicit container-user overrides and configured supplementary group arguments MUST remain effective; runner supplementary groups MUST NOT be added automatically. Overriding deployments retain responsibility for producer/host compatibility. Other backends and existing credential, mount, network, and authorization boundaries MUST remain unchanged.

Generated safeoutputs config, tools, metadata, validation, and output files MUST use owner-only (`0600`) no-follow writes, including when replacing existing files. The asset handoff MUST retain guarded exclusive `0600` file creation and `0700` guard-created private directories, including Claim subdirectories, rather than broadly changing ownership or modes. Runtime file-access errors MUST NOT be described as proof of artifact quota exhaustion or Git push failure. A successful MCP staging request is not a completed artifact upload or publication; downstream missing-artifact failures can be cascades of an earlier host-read failure.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Backend identity before configuration publication | `actions/setup/js/start_mcp_gateway.cjs`: `isRootlessDockerDaemon`, `applyBuiltinMCPRunnerIdentity`, and startup wiring | `start_mcp_gateway.test.cjs`: both built-ins, rootless capability restrictions and unchanged rootful arguments, explicit user/HOME preservation, unchanged unrelated/HTTP backends, idempotency, resolved socket selection despite a different launcher endpoint, warning and rootful fallback on detection failure, and VM startup wiring through each engine converter dispatch. |
| Owner-only generated safeoutputs files | `actions/setup/js/create_files.cjs`: `writeFile` and `renderFiles`; `generate_safe_outputs_tools.cjs`; `safe_outputs_append.cjs` | `create_files.test.cjs`, `generate_safe_outputs_tools.test.cjs`, and `safe_outputs_append.test.cjs`: owner-only create/replace/append modes and symlink rejection. |
| Private staged bytes and Claim traversal | `actions/setup/js/safe_outputs_handlers.cjs`: `uploadAssetHandler`; `symlink_guard.cjs`: `readGuardedFile`, `writeGuardedFile` | `start_mcp_gateway.test.cjs`: Linux-only backend-writer/host-reader subprocess regression checking file ownership, `0600` files, and `0700` Claim directories; `symlink_guard.test.cjs` and `safe_outputs_handlers.test.cjs`: bounded reads, link rejection, exclusive creation, path and identity guards. |
| Host artifact handoff and downstream publication | `pkg/workflow/publish_assets.go`; `actions/setup/js/upload_assets.cjs` | `pkg/workflow/publish_assets_test.go`: generated publication-job input/environment wiring; `actions/setup/js/upload_assets.test.cjs`: guarded consumption, content verification, and failure when every declared asset is missing. |

These regressions are runtime configuration and local filesystem evidence, not proof of Docker user-namespace mapping, arbitrary custom mounts or overrides, clean host state, or live GitHub recovery. Non-Linux skips and unavailable container execution MUST remain explicit coverage gaps. Deploying the fixed setup runtime adopts this policy without recompiling unchanged locks; existing failed runs and artifacts remain unchanged. No `CTR-*` or compiler compliance-test identifier is introduced.

### 7.10 Safe-Output PR Publishing Credentials

The compiler MUST implement [Safe Outputs GP5c](../docs/src/content/docs/specs/safe-outputs-specification.md#gp5c-persisted-pr-checkout-credentials). A retained default `GITHUB_TOKEN` can cause unsigned pushes to run as `github-actions[bot]` rather than the configured App and suppress downstream PR workflows. Conversely, substituting a global App token into every checkout can deny access to unrelated private repositories or use a token lacking `contents` when PR handlers have dedicated credentials.

The default workspace checkout MUST persist the resolved global-App PR token only for the host-target, shared-global-App case, preserving explicit checkout authentication and `ignore-if-missing` fallback. Additional static checkouts MUST NOT inherit this default-only override. Token minting MUST precede consumers; work-queue artifact downloads and claim reconciliation MUST precede global App minting and shared PR checkout.

These are generated-configuration requirements, not new authored-source lint diagnostics. Persistence MUST NOT expand repository scope, add permissions excluded by per-handler credential isolation, change static code-scanning upload credentials, or change agent-job credential handling. The compiler-only `artipacked` exception in Section 7.4 remains provenance-bound; credential availability does not authorize agent-generated code.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Default host checkout token and repository isolation | `pkg/workflow/compiler_safe_outputs_steps.go`: `prHandlersUseGlobalApp`, `prepareSharedPRCheckout`; `checkout_manager.go`: `SetDefaultPushToken`; `checkout_step_generator.go`: `GenerateDefaultCheckoutStep` | `TestSafeOutputsPRCheckoutGlobalAppTokenScoping`: optional-App fallback, per-handler App isolation, additional static checkouts, and cross-organization target isolation; `TestSafeOutputsPRCheckoutPersistsGlobalGitHubAppToken`: unsigned PR operations, mint-before-checkout, retained App token, and unchanged credential-stripping agent checkout. |
| Work-queue producer/consumer ordering | `pkg/workflow/compiler_safe_outputs_job.go`: `buildSafeOutputsSetupAndDownloadSteps`, `buildSafeOutputsDownloadSteps`, `calculatePreambleInsertIndex` | `TestWorkQueueSafeOutputsPRCheckoutFollowsAppToken`: reconciliation before minting before checkout. |
| Runtime checkout credential isolation | `pkg/workflow/compiler_safe_outputs_steps.go`; `github_token.go`: `resolvePRCheckoutToken`, `resolveStaticCheckoutToken` | `TestSafeOutputDynamicCheckoutTokenPriority`, `TestSafeOutputDynamicCheckoutKeepsHostingAndStaticAuth`, `TestSafeOutputDynamicCheckoutDoesNotInheritAnotherEntryApp`. |

Generated-YAML regressions do not prove live App installation access, effective repository permissions, push identity, or downstream workflow execution. Existing locks MUST be recompiled to adopt this compiler change; no new `CTR-*` identifier or lock-file schema is introduced.

### 7.11 Advisory Invocation Decisions Inside AWF

`skip-if-decision` is experimental. Nonempty agent-phase lists MUST emit the
standard compiler experimental-feature warning; syntax and behavior may change
without deprecation.

For a nonempty top-level `skip-if-decision` list, the compiler MUST require the
AWF agent sandbox and validate up to 64 nonblank string questions. Actions
expressions in questions MUST be rejected. Questions MUST be transported as
JSON environment data, not interpolated shell code or host-side decision
steps. Nonempty lists combined with declarative `protected-session-capture`
MUST be rejected: the decision wrapper retains the capture descriptor across
the exec-only boundary, and a skipped invocation cannot supply a verified
protected session. Absent/empty lists MUST preserve existing generated behavior.

The shared invocation harness MUST evaluate questions inside AWF before every
otherwise eligible initial, retry, resume, or continuation invocation,
including built-in engines, custom-harness overrides, and supported declarative/durable
execution. Deterministic retry, budget, deadline, and nonrecoverable-error
safeguards MUST remain authoritative. Any `deny` MUST suppress the proposed
invocation; otherwise any `allow` or all `unknown` MUST preserve the selected
execution path. API/model unavailability, timeouts, malformed responses, and
evaluation failures MUST abstain without a separate decision retry, additional
decision-model call, or independent workflow failure.

Harness initialization MUST be recorded before a potentially billable
decision request so startup recovery cannot infer zero usage from a missing
CLI attempt. This initialization marker MUST NOT claim that an agent CLI
invocation occurred; nonrecoverable preflight checks MUST still run first.

Decision requests MUST use the existing AWF API proxy and its model, network,
credential, budget, and usage policies. Direct-provider fallback and separate
credential discovery MUST NOT be introduced. Runtime `@file` evidence MUST be
read afresh relative to the engine working directory or workspace, confined
to the workspace or `/tmp/gh-aw/agent`, and checked by the existing guarded
regular-file reader. Sensitive paths, links, and oversized/changing files MUST
be rejected; an unreadable reference makes only its question `unknown`.
Imports MUST use the remaining per-question byte budget and account for
question text, evidence metadata, and JSON escaping within a 512 KiB ceiling.
The complete serialized Decisions request MUST be limited to 400,000 UTF-8
bytes, including input, question definitions, choices, escaped evidence, and
model/request framing. This approximates 100,000 tokens at four bytes per token;
it is not tokenizer-exact. A question exceeding the remaining request budget
MUST abstain without transmission; smaller questions MAY still join the batch.

Before transmission, questions and file evidence MUST be screened using
configured secret values and common credential patterns. A match MUST withhold
the entire question and its evidence as `unknown` with
`sensitive_content_blocked`; other safe questions retain their existing batch
path. All-blocked batches MUST make no proxy reflection or decision request.
File evidence MUST use JSON-escaped records with reference and byte-count
metadata, with data-only guidance outside the record. This structuring prevents
record-boundary injection, not semantic instruction-following by the model.

Only bounded decision metadata, including question indices, outcomes,
sanitized error codes, latency, and avoided invocations, MUST enter typed
`harness.decision` unified-session and audit evidence. Raw file contents,
question text, provider diagnostics, and credentials MUST NOT enter this
metadata. A denied invocation MUST NOT increment process attempts or retries.
Conditional no-op recording MUST follow the Safe Outputs specification's
invocation-decision skip contract and preserve earlier outputs and failures;
decision evidence MUST NOT authorize GitHub mutations or waive detection.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Compiler validation and sandbox-only transport | `pkg/workflow/feature/skipifdecision/skipifdecision.go`, `pkg/workflow/feature_skip_if_decision.go`, `pkg/workflow/feature_slices.go`, `pkg/workflow/engine_helpers.go`; `pkg/parser/schemas/main_workflow_schema.json` | `pkg/workflow/feature/skipifdecision/skipifdecision_test.go` and `pkg/workflow/skip_if_decision_test.go`: malformed configuration, import isolation, sandbox disablement, phase exclusions, built-in/custom/declarative/durable paths, protected-capture rejection, and absent/empty compatibility. |
| Eligible invocation gating, proxy-only requests, and guarded files | `actions/setup/js/harness_retry_runner.cjs`, `shell_harness.cjs`, `skip_if_decision.cjs`, `decisions_client.cjs`, `symlink_guard.cjs` | `skip_if_decision.test.cjs`, `harness_retry_runner.test.cjs`, and `shell_harness.test.cjs`: aggregation, failure abstention, runtime snapshots, normalized working directories, pre-request initialization markers, path confinement, restart paths, and avoided invocations. |
| Advisory evidence and safe-output preservation | `actions/setup/js/harness_retry_record.cjs`, `unified_session.cjs`, `compact_unified_session.cjs`; `pkg/cli/audit_decision.go` | `unified_session.test.cjs`, `compact_unified_session.test.cjs`, `unified_session_render.test.cjs`, and `pkg/cli/audit_decision_test.go`: bounded metadata, separate counts, and no-op preservation. |

File evidence and model answers remain untrusted semantic inputs: describing
them as evidence rather than instructions does not prevent prompt injection
or independently prove that work is complete. Credential screening is heuristic
and can miss unknown or encoded secrets or withhold benign examples; it does
not establish that arbitrary project data is safe to transmit. These regressions establish
compiler wiring and local/mocked behavior, not live AWF deployment, provider
availability, or absence of semantic false skips. Linux-only guarded-file
tests remain explicit coverage gaps on other platforms. No new `CTR-*` or
compiler compliance-test identifier is introduced.

### 7.12 Experimental Token Broker Credential Boundary

Token broker authentication is experimental; enabling any broker capability MUST emit the standard compiler experimental-feature warning. The compiler MUST fail closed on configurations that would expose or mix broker credentials:

- `tools.github.token-broker: true` and `safe-outputs.token-broker: true` MUST each be rejected when combined with `github-app` or `github-token` at the same level.
- `tools.github.token-broker: true` MUST require an enabled AWF sandbox that supports `--exclude-env`, so Actions OIDC request variables and the broker URL are excluded from the agent.
- `token-broker.copilot-request` MUST be rejected for Copilot inference in the main agent job and when combined with `permissions.copilot-requests: write`.
- Custom jobs that merely set the broker URL variable MUST NOT receive `id-token` permission.
- Jobs that exchange broker credentials on self-hosted runners MUST produce a compiler warning, because a persistent runner can carry code planted by an earlier job into a credential job.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Credential-source exclusivity, sandbox requirement, inference and permission conflicts | `pkg/workflow/token_broker.go`: `validateTokenBrokerGitHubConfig`, `validateTokenBrokerInference`, `validateTokenBrokerRequestPermissions` | `TestTokenBrokerGitHubCredentialConflicts`, `TestTokenBrokerGitHubRequiresBootstrapIsolation`, `TestTokenBrokerRejectsUnsupportedInference`, `TestTokenBrokerRejectsLegacyInferenceFallback` |
| Bootstrap variable exclusion | `pkg/workflow/awf_env.go`: `ComputeAWFExcludeEnvVarNames` | `TestTokenBrokerBootstrapExcluded` |
| Custom-job permissions are not implicitly elevated for broker use | `pkg/workflow/compiler_custom_job_properties.go`: `extractCustomJobCoreProperties` | `TestTokenBrokerDoesNotGrantOIDCToCustomJobs` |
| Self-hosted runner warning | `pkg/workflow/compiler.go`, `token_broker.go`: `tokenBrokerSelfHostedJobs` | `TestTokenBrokerSelfHostedJobs`, `TestTokenBrokerExperimentalWarning` |

These are compile-time guards, not evidence of broker-side authorization, replay resistance, or runner cleanliness; those obligations belong to the [Token Broker Specification](../docs/src/content/docs/specs/token-broker-specification.md). The bounded TLA+ model in `specs/token-broker/` is informative and is not a conformance artifact. No new `CTR-*` or compliance-test identifier is introduced.

### 7.13 Protected Safe-Output Authorization Baseline Verification

`gh aw validate --authorization-policy` is a read-only verifier for an externally protected baseline. It MUST fail closed: checks that cannot be completed or trusted MUST yield `incomplete`, while detected non-compliance, such as an `authority_mismatch`, `required_workflow_missing`, or `generated_workflow_drift`, MUST yield `violations`. Neither status passes; only `compliant` passes. The verifier MUST:

- require the complete `.github/workflows` inventory (no subsets, directory overrides, or engine overrides) and a checker-supplied verified repository ID matching the policy; accept an optional checker-supplied repository slug, validating it when present, for repository-scattered schedules; and, when pinned, require a matching policy SHA-256 digest;
- compile an isolated, immutable candidate commit snapshot with a Git environment that ignores inherited repository, object, alternate, and configuration variables;
- require literal authority bindings (endpoint and audience) that equal the baseline for every eligible safe-output route, rejecting runtime-variable bindings and missing requirements;
- report generated-lock drift, missing baseline-required workflows, uncovered executors, unresolved imports, and unapproved handwritten executable workflows.

Finding codes are `authorization_required`, `mutable_authority_binding`, `authority_mismatch`, `required_workflow_missing`, `generated_workflow_drift`, `executor_uncovered`, `inventory_unresolved`, `verification_incomplete`, and `policy_invalid`.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Policy parsing, pinning, and fail-closed command flow | `pkg/cli/authorization_command.go`, `authorization_policy.go` | `TestAuthorizationPolicySchema`, `TestAuthorizationPolicyCommandFailsClosed`, `TestAuthorizationCommandPolicyDigestDisclosure` |
| Isolated snapshot and Git environment | `pkg/cli/authorization_snapshot.go` | `TestAuthorizationGitEnvironmentIsolated`, `TestAuthorizationPolicySnapshot` |
| Binding comparison, lock drift, inventory, and import provenance | `pkg/cli/authorization_verify.go` | `TestAuthorizationPolicySnapshot`, `TestAuthorizationDependencyProvenance` |

The verifier proves that the compiled safe-output authority bindings match the baseline; it does not prove that the authority endpoint enforces policy or that handwritten workflows outside gh-aw authorization scope are safe. No new `CTR-*` or compliance-test identifier is introduced.

### 7.14 Host Runtime Temporary Paths and Source-Download Git Isolation

Host-only runtime temporary variables (`GH_AW_RUNTIME_TMP_DIR`, `GH_AW_RUNTIME_TMP_ID`, `TMPDIR`) exported by AWF installation are not writable inside the AWF sandbox. The compiler MUST exclude them from every AWF phase (agent and detection) when the pinned AWF supports `--exclude-env`, and MUST unset them before the engine command when it does not.

Git operations on disposable source downloads MUST use the hardened command context in `pkg/gitutil/source_command.go`: no hooks, fsmonitor, templates, credential helpers, or non-HTTPS protocols; no inherited `GIT_*` variables; ignored system and global configuration; and credentials supplied only through per-process configuration, never argv, clone URLs, or on-disk configuration.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Host runtime temp-variable exclusion and legacy fallback | `pkg/workflow/awf_command_builder.go`: `awfHostRuntimeTmpEnvVarNames`, `BuildAWFCommand` | `TestHostRuntimeTmpEnvExcludedFromAWFSandboxes`, `TestHostRuntimeTmpEnvLegacyAWFFallback` |
| Hardened source-download Git | `pkg/gitutil/source_command.go`: `SourceCommandContext`, `sourceCommandEnvironment` | `pkg/gitutil/source_command_test.go`: `TestSourceCommandContextClone`, `TestSourceCommandContextRejectsExecutableTransports`, `TestCreateSourceTempDirWithRelativeTMPDIR` |

Exclusion prevents inheritance of the variable names only; it does not protect credentials held in another process's memory. No new `CTR-*` or compliance-test identifier is introduced.

### 7.15 Activation Markdown Metadata Embedding

Authored markdown metadata (for example agent `model` or `tools` values) is untrusted text that the compiler embeds in the activation job. Embedding MUST keep the catalog inert for Actions expression evaluation, YAML single quotes, and shell single quotes: `inertJSON` escapes `$` and `'` as JSON `\u` escapes and encodes non-ASCII characters as UTF-16 escapes, so the payload is ASCII-only and chunk boundaries never split a character. Payloads larger than `activationMetadataChunkSize` MUST be written through `printf '%s'` chunk steps rather than a step environment value, and the decoded catalog MUST round-trip the authored value exactly. Neither path may execute authored text or evaluate `${{ ... }}` within it.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Inert JSON encoding of embedded metadata | `pkg/workflow/compiler_yaml.go`: `inertJSON`, `activationMetadataChunkSize` | `TestInertJSON`, `TestCompilerActivationMarkdownMetadataQuoting` (environment and chunked-printf subtests) in `pkg/workflow/compiler_markdown_metadata_test.go` |

This is a CTR-006 data-transport boundary. No new `CTR-*` rule or compliance-test identifier is introduced.

### 7.16 Local-Only MCP and Pre-Agent Proxy Access

The pre-agent DIFC proxy and the built-in HTTP MCP servers serve runner-local, non-browser clients. In host-network mode the DIFC proxy MUST listen on `127.0.0.1`. In bridge mode the AWF CLI proxy MUST use Docker bridge networking, publish host port `18443` on `127.0.0.1`, and use only a validated concrete IPv4 Docker bridge gateway discovered from `docker network inspect bridge`; gateway discovery or publication failures MUST fail closed. In isolation mode the AWF CLI proxy MUST remain loopback-only. The HTTP MCP server runner MUST bind loopback and non-internal IPv4 addresses on `docker0`, while preserving the existing request handler, authentication, and timeout behavior. It MUST reject any request carrying an `Origin` header with `403` before MCP routing and MUST NOT emit wildcard CORS headers. Originless health checks and API-key-authenticated MCP requests remain supported.

Generated MCP logs reports can contain sensitive workflow data and MUST be stored in an owner-only cache (fresh `0700` directory, exclusively created `0600` files, fail closed on unsafe paths and unsupported platforms). The legacy cache is neither read nor migrated.

`observability.otlp: false` is an authored opt-out that omits default OTLP settings and credential references from the generated workflow-level `env:` block, so they are not inherited by every job. Explicitly authored `env:` entries are unchanged, and the opt-out does not alter the CTR-017 `--exclude-env` sandbox exclusions.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Loopback-only host-network DIFC proxy | `actions/setup/sh/start_difc_proxy.sh`: `PROXY_LISTEN` | Static Docker-argument inspection in both network modes (no automated test) |
| AWF CLI proxy bridge publication and gateway validation | `actions/setup/sh/start_cli_proxy.sh` | Static inspection of Docker bridge-mode arguments, loopback publication, concrete IPv4 gateway validation, and fail-closed error paths; no live Docker networking evidence claimed |
| MCP Scripts listener binding | `actions/setup/js/mcp_http_server_runner.cjs` | `actions/setup/js/mcp_http_server_runner.test.cjs` host-resolution and loopback coverage; no live Docker networking evidence claimed |
| Origin rejection and no wildcard CORS | `actions/setup/js/mcp_http_server_runner.cjs` | `actions/setup/js/mcp_http_server_runner.test.cjs` |
| Owner-private MCP logs report cache | `pkg/cli/mcp_logs_report_cache_unix.go`, `pkg/cli/mcp_logs_report_cache_other.go` | `pkg/cli/mcp_logs_guardrail_cache_test.go` |
| OTLP default opt-out | `pkg/workflow/observability_otlp.go`: `isOTLPDisabled`, `injectOTLPConfig` | `TestCompileOTLPOptOut`, `TestNormalizeFrontmatterConfigOTLPDisabled` in `pkg/workflow/observability_otlp_test.go` |

These are existing-behavior mappings within CTR-017 and the host-side MCP boundary. No new `CTR-*` rule or compliance-test identifier is introduced.

### 7.17 Compile-Time Engine Release Cooldown Lookups

For a literal semantic `engine.version` with a nonzero `engine.cooldown`, the compiler queries public release metadata on the compiling host and MUST reject the workflow when the release is younger than the cooldown. This applies to the main engine and the threat-detection engine. The lookup is a host-side network boundary and MUST:

- Query only fixed public endpoints: `api.github.com/repos/github/copilot-cli/releases/tags/v<version>` for Copilot, or `registry.npmjs.org/<package>` for npm-installed engines. Package names MUST come from shared compiler constants or behavior-defined installation metadata and match `engineReleasePackagePattern`.
- Send no credentials, ignore `GH_HOST` and npm registry configuration, reject redirects, and time out after 5 seconds.
- Accept only a matching non-draft tag or package name with a past timestamp. npm packuments are streamed so that only `name` and `time[version]` are retained.
- Cache only publication times, in memory for 5 minutes, and never persist them or the policy decision.
- Skip the lookup during editor, offline, and Wasm compilation, and never block on it outside the context deadline.

A failed or skipped lookup fails open for release-age validation. The compiler MUST emit one warning per applicable release, record it as a structured diagnostic that Wasm callers also receive, and allow compilation to succeed. In development compilation, including `gh aw compile --dry-run`, a failed or skipped lookup MUST be represented as an unverified engine-release warning: the dry-run validation gate MAY pass when this is the only non-blocking warning, but `execution_authorized` MUST remain false until the release age is manually verified before dispatch. The report MUST expose both the unverified-warning count and the authorization state. Literal Copilot installs emit `--cooldown-days 0`, so runners need no enterprise-scoped token for public metadata. **Residual risk:** when the lookup does not complete, a young literal Copilot release installs without any age check, and authors must verify the release age manually. Dynamic Copilot versions keep the runtime check, which fails closed. npm engines keep npm's `min-release-age` enforcement at runtime.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Endpoint, package, and redirect restrictions | `pkg/workflow/engine_release_cooldown.go`: `engineReleaseTarget`, `fetchEngineReleaseTime` | `TestEngineReleaseCooldownNetworkSafety`, `TestEngineReleaseCooldownResolvedTargets` |
| Metadata validation and npm streaming | `parseEngineReleaseTime`, `parseNPMReleaseTime` | `TestEngineReleaseCooldownMetadata`, `TestEngineReleaseCooldownNPMStreamingMetadata` |
| Cache scope and lock release during lookup | `engineReleaseMetadata` | `TestEngineReleaseCooldownCachePolicyAndExpiry`, `TestEngineReleaseCooldownCacheDoesNotSerializeLookups` |
| Skipped lookups, fail-open warning, and authorization gating | `warnEngineReleaseCooldown`, `pkg/cli/compile_development.go`, `pkg/cli/compile_development_report.go`, `cmd/gh-aw-wasm/main.go` | `TestEngineReleaseCooldownSkippedLookups`, `TestEngineReleaseCooldownWarningCoversAllApplicableSettings`, `pkg/cli/compile_development_test.go` |
| Detector parity with the installer | `validateEngineReleaseCooldowns` | `TestEngineReleaseCooldownDetection`, `TestEngineReleaseCooldownDeprecatedFlagPreservesCopilotSDK` |
| Copilot runtime policy | `pkg/workflow/copilot_installer.go` | `TestCopilotLiteralCooldownRuntimePolicy`, `TestCompileEngineReleaseCooldownLiteral` |

This is an existing-behavior supply-chain mapping. No new `CTR-*` rule or compliance-test identifier is introduced.

### 7.18 Adaptive Routing History Writer

Setting `model-routing.adaptive: true` adds a post-conclusion `push_routing_history` job that records eligible runs on `memory/adaptive-routing/<workflow>` and enables protected adaptive selection. It requires AWF `v0.29.24+` with a compatible `apiProxy` image and remains subject to routing eligibility, unified-session evidence, history reconciliation, and writer safeguards. The setting does not alter the security boundary or authorize agent-controlled history.

The compiler MUST keep that history outside agent control:

- Reject any `tools.repo-memory` branch equal to or inside `memory/adaptive-routing`, so the agent can never edit its own record.
- Grant `contents: write` only to the writer job, never to the agent or other jobs; the writer job also receives `actions: read`, MUST depend on `activation`, `agent`, and `conclusion`, and MUST NOT run when the agent was skipped. The trusted pre-AWF `prepare_routing_history` step requires `contents: read` and `actions: read` in the agent job. The compiler MUST NOT widen an explicit denial of either.
- Emit the routing identity fields (workflow ID, definition hash, engine, and goal) only as fixed, quoted compiler-derived values. Newly compiled steps MUST use live routing without reading an inherited mode. Other runtime bindings, including a dynamically selected routing level, token/session-file bindings, and sub-agent declarations, are outside this requirement. The verdict MUST come from the unified session artifact, not from agent-written files.
- Reject explicit use for the tested ineligible cases: a fixed or non-routed primary model, `workflow_call`, workflows without a `conclusion` job (such as `tools.comment-memory` without `safe-outputs`), and workflows triggered only by excluded pull-request events. `pull_request_review` and `pull_request_review_comment` remain excluded. A repository default silently skips all ineligible cases. For workflows combining excluded and eligible triggers, explicit opt-in MUST warn that runs for the excluded events will be skipped; a repository default MUST NOT emit that warning and applies only to eligible runs. `pull_request_target` remains eligible. Adaptive routing does not require `tools.repo-memory`, and workflows that do not opt in compile unchanged.
- For `pull_request`, preparation, judge-only evaluation, and history saving MUST be restricted to first attempts from the same repository, with neither a bot author nor a bot sender, targeting the default branch. Preparation and the writer MUST compare the immutable blob of the executing compiled workflow with the corresponding blob on the live default branch. The writer MUST recheck before downloading artifacts and before each push attempt. Missing evidence, a mismatch, or a verification error MUST leave the run on ordinary routing without granting history writes or resetting history. A prepare-time denial or missing trust output MUST NOT be overridden, and trust MUST be independent of whether exploration is allowed. Recognized read-only token denials on `pull_request` writes MUST warn and skip without retrying; other write errors MUST retain their existing handling.
- `gh aw compile --dry-run` is an explicit compiler preview mode. It MUST validate `model-routing.adaptive` and check workflow eligibility without mutating the parsed `WorkflowData`. The emitted dry-run workflow MUST omit the compiler-managed `push_routing_history` job and its associated `contents: write` and `actions: read` permissions. A dry-run compilation MUST NOT charge the run as unsaved.
- The writer MUST also recheck `pull_request` trust before creating the root commit for a missing history branch. When `on.activation-context: current` loads activation inputs from the PR commit, `pull_request` runs MUST skip adaptive routing preparation and MUST NOT record history or run the routing judge. Other triggers retain their existing behavior. When classifying the first attempt from run-list metadata, reconciliation MUST use the original actor, not the actor who requested a re-run.
- For a real eligible run, when the agent has started and an existing `push_routing_history` writer does not succeed, a confirmed missing save MUST be recorded as `unsaved`, except that a skipped `pull_request` writer MUST be treated as settled. A job failure after its write landed is not a missing save. The dry-run omission does not weaken this real-run accounting requirement.
- On an empty history, the first writer records its own run and sets `reconciled_through` to its own run number with `unresolved_runs: []` without scanning pre-opt-in runs. To prevent an out-of-order earlier run from running a live test after a higher-numbered first writer has established coverage, `prepare_routing_history` MUST deny live exploration whenever `run_number <= reconciled_through` unless `run_number` is listed in `unresolved_runs`. Once history exists, missing-save reconciliation checks at most 2 unfiltered pages (200 runs) per save invocation; gaps beyond 200 runs leave `reconciled_through` unchanged, and aged-out `unresolved_runs` entries stay pending, pausing live exploration until `gh aw routing reset <workflow>`.
- With existing history but no `reconciled_through`, reconciliation MUST start at the reset boundary (zero if never reset), not infer coverage from the definition's first recorded run or from trimmed history. Unproven gaps MUST remain unresolved and pause live exploration. Prepare MUST deny exploration if the effective coverage boundary (the higher of `reconciled_through` and `reset_after_run`) is below `last_run`, even if the Actions listing reaches the start.
- The unexplained-run window MUST track the 10 highest distinct eligible first-attempt run numbers strictly above the reset boundary, independently of run-log retention and workflow-definition edits, without fetching historical workflow files. Reconciled unsaved eligible runs whose agent ran MUST charge uniformly as `unsaved` regardless of workflow edits or `pull_request_target` triggers. Late-arriving own saves from an older definition MUST stay out of model scoring while still tracking in the window and preserving separate receipt checks. Persisted `unexplained_window` objects carrying the retired `unverified` key MUST fail closed during pre-run preparation, history saving, environment-judge reads, and `gh aw routing` CLI reads rather than silently dropping charges or reopening exploration.
- A clean or no-agent `pull_request_target` run without its own save MUST NOT displace earlier charges unless the run listing confirms its base branch is the default branch. Reconciliation MUST exclude identifiable fork, bot, and non-default-base `pull_request` runs. A previously unseen, uncharged `pull_request` run without its own save MUST NOT enter the window unless the run listing confirms the default base. Missing base metadata MUST NOT trigger additional lookups.
- Two or more active unexplained charges MUST pause live exploration. Newer eligible runs displace older charges, and exploration MUST resume automatically when fewer than two charges remain and the other eligibility guards pass. Each save MUST recompute `unexplained` from the charged entries in the window and persist at most 10 runs. Preparation, history saving, and `gh aw routing` CLI reads MUST continue to accept persisted v3 windows of up to 50 entries, validating them in full (ascending unique run numbers above the reset boundary, charges inside `runs`, no retired keys, and preparation's tally agreement) before evaluating only the newest 10 runs. A routing reset clears the window; a workflow definition change preserves active unexplained charges and does not waive independent reconciliation checks.
- Persisted routing history uses format `v: 3`. If `state.json` on an existing history branch fails validation, `prepare_routing_history` MUST deny exploration, omit the adaptive routing summary, and warn without reconciling or mutating the branch. The environment judge MUST check the state version and workflow before reading `runs.jsonl` and warn and use empty comparison history if either check fails. The history writer MUST reject invalid state without mutating the branch, including after push-conflict retries. When reporting an unsupported version, these paths MUST direct operators to inspect the routing history branch or update `gh aw`, without recommending `gh aw routing reset` or unqualified branch deletion; they MUST NOT recommend reset for malformed state. `gh aw routing status` and `gh aw routing reset` MUST require format `v: 3` and reject other versions cleanly. Before persisting an incumbent promotion or resetting a pair's test budget from a selection receipt, the writer MUST recheck `last_ok !== false` against current scope history including the current run's own counted outcome and after push-conflict retries.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Reserved history namespace | `pkg/workflow/adaptive_routing.go`: `validateRepoMemoryBranchesNotReserved` | `TestRepoMemoryCannotWriteTheRoutingHistories` |
| Writer job permissions, ordering, environment, and preparation | `addPushRoutingHistoryJob`, `buildPushRoutingHistorySteps`, `prepare_routing_history` | `TestAdaptiveRoutingAddsWriterAndJudge`, `TestAdaptiveRoutingCompileAndPrepare` |
| Eligibility and opt-in precedence | `resolveAdaptiveRoutingSetting`, `adaptiveRoutingIneligibility`, `applyAdaptiveRouting` | `TestAdaptiveRoutingSettingPrecedence`, `TestAdaptiveRoutingFromAnImport`, `TestAdaptiveRoutingIneligibleWorkflows`, `TestAdaptiveRoutingRequiresCompatibleAWFAndAPIProxy` |
| Dry-run validation, omission, and compiler-data isolation | `pkg/workflow/compiler_development.go`, `pkg/workflow/adaptive_routing.go` | `TestAdaptiveRoutingDryRunOmitsWriterJob` (explicit and repository-default opt-in, compiler reuse without parsed-data mutation, and retained validation) |
| Trusted `pull_request` eligibility and lockfile verification | `pkg/workflow/adaptive_routing.go`, `actions/setup/js/routing_save_guard.cjs`, `prepare_routing_history.cjs`, `push_routing_history.cjs` | `TestAdaptiveRoutingPullRequestConditionsAndTrustWiring`, `TestAdaptiveRoutingPullRequestTriggerWarning`, and lockfile trust, writer re-verification, and token-denial tests in the corresponding JS suites |
| Real-run unsaved accounting | `actions/setup/js/push_routing_history.cjs`, `routing_save_guard.cjs` | PR #80804 tests for non-PR skipped/cancelled writers, and `pull_request` reconciliation tests in `push_routing_history.test.cjs` and `routing_save_guard.test.cjs` |

This is an existing-behavior mapping. The writer's `contents: write` is a deliberate, job-scoped grant; the history records routing evidence only and does not authorize model selection changes. No new `CTR-*` rule or compliance-test identifier is introduced.

### 7.19 No-Follow Host Copies from Agent-Writable Trees (CTR-040)

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Shared no-follow copy helper | `actions/setup/sh/safe_copy_lib.sh`, CLI `actions/setup/sh/safe_copy.sh` (`file` and `tree`, `--no-clobber`, `--exclude`) | `pkg/workflow/safe_copy_script_test.go`: `TestSafeCopyFileRefusesSymlinkedDestinations` (leaf and parent links, target unchanged), `TestSafeCopyFileCopiesThroughSymlinkedTrustedRoot`, `TestSafeCopyFileSkipsUnsafeOrMissingSources`, `TestSafeCopyTree`, `TestSafeCopyTreeLogsArePrivacyPreserving` (reason codes, placeholders, no injection or contents) |
| Copilot session state copy | `actions/setup/sh/copy_copilot_session_state.sh` | `pkg/workflow/copilot_session_copy_test.go`: `TestCopilotSessionCopyScriptRejectsDestinationSymlinks`, `TestCopilotSessionCopyScriptReplacesRegularDestinationFile` |
| ARC DinD consolidation excludes `actions` with no-clobber | `pkg/workflow/arc_dind_artifact_consolidation.go` | `TestAgentOutputFallbackArtifactArcDind` in `pkg/workflow/compiler_artifacts_test.go` |
| Safe-outputs and work-queue finish copies | `pkg/workflow/compiler_yaml_step_lifecycle.go` | `TestWasmGolden_CompileFixtures` golden lock output |
| Safe-output artifact staging copies | `actions/setup/js/staging_conflicts.cjs`, used by `upload_artifact.cjs` and `safe_outputs_handlers.cjs` | `actions/setup/js/upload_artifact.test.cjs` and `actions/setup/js/safe_outputs_handlers.test.cjs`: bounded reads, source swaps, exclusive publication, and Linux-only fail-closed behavior |
| Detection firewall logs, audit, and harness retry | `pkg/workflow/threat_detection_steps.go` | `TestBuildCopyDetectionFirewallLogsStep` in `pkg/workflow/threat_detection_firewall_test.go` |
| Gemini client error reports | `pkg/workflow/gemini_engine.go` | `TestGeminiEngine` in `pkg/workflow/gemini_engine_test.go` |
| Durable Copilot session capture and trim | `actions/setup/js/durable_session.cjs`: `findSymlinkBelow`, `trustedRoot`, `copyRegularTree`, `displayPath`; `actions/setup/js/durable_files.cjs`: `noSymlinks(file, root)` checks the root itself and performs separator-aware ancestor traversal | `actions/setup/js/durable_session.test.cjs`: planted leaf/parent links during trim (relative link location in the error), symlinked durable directory, skipped source links (summary without host paths); `actions/setup/js/durable_files.test.cjs`: symlinked-root regression |
| Bounded formal model | [`specs/workflow-security/HostArtifactCopy.tla`](workflow-security/HostArtifactCopy.tla): planted leaf, parent, and source links; fail-closed refusal; `actions`-excluding consolidation; trusted module load; diagnostics | `specs/workflow-security/check.py` `check_host_artifact_copy`: exhaustive secure baseline, nine single-guard negative controls that each violate exactly their named invariant, and four reachability witnesses |

These are local filesystem regressions with fake targets and a bounded abstract model. They do not prove AWF mount layout, runner `HOME` sharing, that the implementation refines the model, or the behavior of any particular model.

### 7.20 Bot Allowlist Account-Type Verification

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Account-type verification | `getAccountType` and `isBotAccount` in `actions/setup/js/check_permissions_utils.cjs`: sender type when the sender is the actor, otherwise users API; unverifiable types fail closed, and non-404 lookup failures log a warning | `actions/setup/js/check_membership.test.cjs` "bots allowlist": `User` login equal to an allowlisted App slug, absent sender with `User` lookup, `Bot` lookup for slug and `[bot]` logins, lookup 404 and 500 |
| CTR-027 synchronization provenance | `main` in `actions/setup/js/check_membership.cjs`: a verified `User` with an allowlisted login skips the `confused_deputy` denial and takes the `on.roles` check; Bots and unverifiable identities remain denied | `actions/setup/js/check_membership.test.cjs`: verified `User` with write access is `authorized`, with read access is `insufficient_permissions`; lookup 404 or 500 keeps `confused_deputy` |
| Pre-activation admission | `checkBotAllowlistAuthorization` in `actions/setup/js/check_membership.cjs`; installation is optional after a conclusive absent result on `repository_dispatch` and, for an actor matching `GH_AW_COPILOT_BOT_NAMES`, on `pull_request` and `pull_request_target` | `actions/setup/js/check_membership.test.cjs`: allowlisted Bot senders keep `authorized_bot`, `bot_not_active`, `repository_dispatch`, and Copilot alias behavior |
| Allowlist write fallback | `actions/setup/js/compute_text.cjs` | `actions/setup/js/compute_text.test.cjs`: a `User` login equal to an allowlisted App slug gets empty outputs after a failed permission lookup |
| Bounded formal model | [`specs/workflow-security/BotAllowlistAdmission.tla`](workflow-security/BotAllowlistAdmission.tla): `AllowlistRequiresBotAccount`, `NonBotUsesRoles`, `AllowlistAdmissionRequiresInstallation`, `VerifiedSenderBotAdmitted`, `CopilotPullRequestBotAdmitted` | Exhaustive secure baseline; negative controls `type-check-bypass`, `sender-mismatch-trust`, and `lookup-fail-open` violate `AllowlistRequiresBotAccount`; `install-optional-everywhere` and `pr-install-optional-any-actor` violate `AllowlistAdmissionRequiresInstallation` |

These controls rely on GitHub-reported account types and on the `[bot]` login suffix being reserved for App accounts. A centralized `workflow_dispatch` with a propagated actor whose users-API lookup fails (for example, some built-in identities) is decided by `on.roles`.

### 7.21 Opt-In npm Lockfile Corroboration

The compiler MAY accept `safe-outputs.threat-detection.npm-lockfile-packages` as an
opt-in corroboration input for the external/default JavaScript threat detector.
This option MUST contain one through eight unique npm package names. Each name
MUST satisfy the compiler schema's npm package-name pattern and 214-character
maximum. The compiler MUST validate the names before placing them in generated
workflow data.

The compiler MUST emit the npm metadata staging step only when all of the
following hold:

- the external detector is selected;
- threat detection is not disabled;
- at least one validated package is configured; and
- a patch is present.

The staging step MUST use the fixed HTTPS origin
`https://registry.npmjs.org/`, URL-encode the validated package name, omit
credentials, reject redirects, use a three-second timeout, and send the
specified package-metadata `Accept` header. It MUST NOT use patch-derived values
in a request. The runner-side lookup is not model access, does not grant model
network permission, and MUST NOT be performed when the effective network policy
does not permit `registry.npmjs.org` through the `node` ecosystem or an
equivalent explicit allowance. Firewall SSL interception, custom allow URLs or
arguments, a blocked registry or suffix, or unfamiliar blocking rules MUST cause
the metadata permission flag to be false.

The staging implementation MUST stream no more than 4 MiB per response, validate
the returned package name and versions, cap retained versions at 4096, retain
only version, tarball, and integrity fingerprints, and write bounded metadata to
a host staging file. A per-package lookup failure MUST mark that package
unavailable and MUST NOT itself become a threat finding.

The detector MAY compare staged metadata only with complete
`version`/`resolved`/`integrity` tuples occurring in a single unified-diff hunk,
standard `package-lock.json` paths, and configured package names. Inspection MUST
be bounded to 32 observations, eight patch files, and a one-megabyte inspection
budget. The staged data MUST remain untrusted comparison evidence: a match is not
a safety determination, a mismatch requires investigation, and unavailable or
incomplete evidence is not a threat.

The bundled detector MUST receive this evidence only when the compiler-generated
argument enables npm metadata inspection. The deprecated `features.gh-aw-detection`
flag MUST NOT select a different detector implementation. The option
MUST NOT create a threat verdict, permission grant, model network access, new
`CTR-*` rule, or new compiler compliance-test identifier.

| Boundary | Implementation | Regression Evidence |
|---|---|---|
| Schema, configuration, detector argument, and conditional runner emission | `pkg/parser/schemas/main_workflow_schema.json`, `pkg/workflow/threat_detection_config.go`, `pkg/workflow/threat_detection_external.go`, `pkg/workflow/threat_detection_steps.go` | `pkg/workflow/threat_detection_steps_test.go`: opt-in, external-detector, network-allowance, blocking, disabled-engine, and patch-presence cases |
| Fixed-endpoint staging and bounded metadata handling | `actions/setup/js/stage_npm_metadata.cjs` | `actions/setup/js/threat_assessment.test.cjs`: no request without grant, fixed endpoint/options, and bounded evidence behavior |
| Lockfile comparison and evidence semantics | `actions/setup/js/threat_npm_lockfile.cjs`, `actions/setup/js/threat_assessment.cjs` | `actions/setup/js/threat_assessment.test.cjs`: match, mismatch, unavailable evidence, and no cross-hunk joining |

These tests establish compiler wiring and local JavaScript behavior. They do not
prove registry availability, TLS trustworthiness, correctness of arbitrary
package metadata, absence of malicious packages, complete lockfile coverage, or
semantic safety of a matching tuple. Existing network, detector, safe-output,
and threat-verdict requirements remain authoritative.

### 7.22 Experimental Issue Artifact Publication

The compiler MUST reject `safe-outputs.create-issue-artifact` without runnable AI threat detection and route the publisher through the consolidated safe-output job. It MUST require usable structured agent output in bundled detection. The MCP backend reads guarded file inputs into the same structured request as inline inputs; the detector inspects the complete artifact content without following links or rendering HTML. Missing, unreadable, malformed, or oversized structured evidence MUST NOT be treated as a clean scan.

For workflows enabling this output, bundled detection MUST require the entire serialized agent-output file to fit within a fixed 64 KiB detector-context budget. Exceeding that limit MUST make the complete output uninspectable and block publication; the detector MUST NOT authorize publication based on partial evidence. This limit does not raise budgets for other evidence channels. The compiler MUST NOT export that file's contents as an Actions agent job output.

The handler manager MUST deny the operation before authorization on a warning, failure, skipped, or missing conclusion. This operation publishes directly to an existing issue and has no review-first warning fallback. Authorization, repository and issue resolution, sanitization, and staged suppression remain independent gates. [`SafeOutputTargetAuthorization.tla`](workflow-security/SafeOutputTargetAuthorization.tla) models the issue-artifact publication gate separately from the content classifier; it does not prove detection accuracy or GitHub API behavior.

### 7.23 Local Workflow Include Installation

| Boundary | Implementation | Regression evidence |
|---|---|---|
| Nested source resolution, normalized targets, required errors, optional missing files, and long lines | `pkg/cli/packages.go` | `TestCollectPackageIncludesRecursive`, `TestCollectLocalIncludeDependenciesNestedTargetsAreWorkflowRelative`, `TestCollectLocalIncludeDependenciesPropagatesRequiredNestedReadErrors`, `TestCollectLocalIncludeDependenciesAcceptsLongMarkdownLines`, `TestCopyIncludeDependenciesCleansTargetPathBeforeValidation`, `TestCopyIncludeDependenciesPropagatesRequiredReadErrors`, `TestCopyIncludeDependenciesFromPackageWithForce` |
| Traversal, symlink, force, and repository destination containment | `pkg/cli/packages.go`, `pkg/cli/add_workflow_content.go`, `pkg/cli/add_command_orchestrator.go` | `TestCopyIncludeDependenciesRejectsEscapingTargets`, `TestAddWorkflowRejectsLocalIncludeTraversal`, `TestResolveWorkflowTargetDirRejectsSymlinkEscape`, `TestAddWorkflowKeepsDestinationRootedAfterDirectoryReplacement` |
| Rooted tracking and rollback | `pkg/cli/file_tracker.go` | `TestCopyIncludeDependenciesFromPackageWithForce_FileTracker`, `TestFileTracker_RootedRollbackDoesNotFollowReplacedParentSymlink` |

These local tests do not establish protection against every concurrent
filesystem mutation or prove that partial-write failures can always be
rolled back.

### 7.24 Experimental Pull Request Artifact Publication

The compiler MUST reject `safe-outputs.create-pull-request-artifact` and
`safe-outputs.create-pull-request.max-artifacts` greater than zero without
runnable AI threat detection. Enabling the standalone output MUST emit the
experimental feature warning. Either form MUST require usable structured
agent output in bundled detection. A zero or omitted `max-artifacts` does not
independently enable inline artifacts or their detection requirement.

The detector MUST inspect every standalone PR artifact and every inline
`create_pull_request` artifact as untrusted data, including materialized
content and attachments, without executing markup, fetching links, or
uploading data. The complete serialized agent output MUST fit the 64 KiB
detector-context budget. Missing, unreadable, malformed, or oversized evidence
MUST NOT yield a clean verdict, including in warn mode; partial evidence MUST
NOT authorize publication. The compiler MUST NOT export the file contents as
an Actions agent job output.

Publication MUST require a successful detection conclusion, the workflow
repository on GitHub.com, and a confirmed PR head. Inline artifact failure
MUST NOT undo or fail a successfully created pull request. The publisher's
live-head checks and the safe-output specification's staging, authorization,
and artifact validation requirements remain independent gates.

**Conformance evidence**: `TestCreatePullRequestInlineArtifactsCompilation`
and `TestCreatePullRequestArtifactHostDetection` cover opt-in, AI, and
evidence configuration; `actions/setup/js/detect_threats.test.cjs` and
`actions/setup/js/threat_assessment.test.cjs` cover required evidence.
`actions/setup/js/create_pull_request.test.cjs` covers guarded head
confirmation and isolated artifact failures.

## 8. Compliance Testing

Each active rule MUST have at least one deterministic test that covers its primary trigger and stable diagnostic. Rule additions MUST add tests in the same change set; deprecated-rule tests become `[DEPRECATED]`.

### 8.1 Test ID Catalog

| Test ID | Rule | Detection Trigger | Expected Compiler Action | Stable Diagnostic ID |
|---------|------|--------------------|---------------------------|----------------------|
| **T-CTR-001** | CTR-001 Privilege Escalation | Unauthorized generated-job write permissions or an `id-token` declaration | Reject unauthorized repository writes, missing required OIDC permissions, and `id-token: read`; allow `id-token: write` with an informational reminder and no additional warning count. | `CTR-001` |
| **T-CTR-002** | CTR-002 Unpinned Action Integrity | Reject unpinned action references in strict contexts | Reject unpinned action references in strict contexts. | `CTR-002` |
| **T-CTR-003** | CTR-003 Unsafe Tool Scope Expansion | A nonempty authored Bash allowlist is used with `tools.github.mode: gh-proxy` and contains no command whose first token is `gh`, or a wildcard/overbroad tool scope is otherwise policy-violating | Reject or warn on policy-violating wildcard or overbroad tool scope. For `gh-proxy`, require an explicitly scoped `gh` command unless the allowlist is unrestricted; preserve acceptance for wildcard/unrestricted allowlists, the default shell, and non-`gh-proxy` modes. | `CTR-003` |
| **T-CTR-004** | CTR-004 Sandbox Bypass Configuration | Reject generated configuration that disables required sandboxing | Reject generated configuration that disables required sandboxing. | `CTR-004` |
| **T-CTR-005** | CTR-005 Unsafe Output Route | Direct writes bypass safe outputs, or custom jobs bypass enabled detection through direct/transitive dependencies or status-override conditions | Reject unsafe write routes, unordered custom jobs, jobs between agent and detection, and invalid conditions; inject a direct detection dependency plus successful-job and clean-output guards for ordinary downstream custom jobs; allow only contract-validated leaf jobs with `detection-gate: status-only` to retain authored status conditions; block agent-derived output/artifact/file access and preserve disabled-detection behavior. | `CTR-005` |
| **T-CTR-006** | CTR-006 Template Injection | Inline expressions in executable shell text, expanding heredocs, malformed or ambiguous heredoc boundaries, or generated MCP configuration | Extract executable expressions into environment data with warnings or reject prohibited remaining expressions; preserve only verified quoted-body exemptions; leave unproven scripts unchanged for conservative validation; keep parser diagnostics value-free; serialize and resolve MCP expressions as single-pass parsed data under Section 5.1.4. | `CTR-006` |
| **T-CTR-007** | CTR-007 Markdown Content Security | Detect unsafe external markdown, including obfuscation, scripts, and social engineering | Detect unsafe external markdown, including obfuscation, scripts, and social engineering. | `CTR-007` |
| **T-CTR-008** | CTR-008 Pull Request Target Safety | A `pull_request_target` workflow acknowledges trigger risk, configures base or external checkouts, sets `fetch`, or combines the trigger with `on.roles` containing `read` or `all` | Reject the unsafe role combination in strict mode regardless of acknowledgment, checkout, or feature flag; in non-strict mode warn unless `features.dangerously-allow-roles-read-and-pull-request-target: true`, which suppresses only that warning. Suppress only the strict trigger warning when acknowledged; accept only explicit disablement, trusted base checkouts, or exact allowlisted literal repository/ref pairs without `fetch`; otherwise reject in strict mode and warn in non-strict mode. | `CTR-008` |
| **T-CTR-009** | CTR-009 Shell Expansion in Safe-Outputs | Reject dangerous shell expansion in safe-output scripts | Reject dangerous shell expansion in safe-output scripts. | `CTR-009` |
| **T-CTR-010** | CTR-010 Expression Safety Allowlist | Reject unauthorized or line-terminator-containing GitHub Actions expressions | Reject unauthorized or line-terminator-containing GitHub Actions expressions. | `CTR-010` |
| **T-CTR-011** | CTR-011 Network Firewall Configuration | Reject missing firewall prerequisites and strict-mode wildcard domains | Reject missing firewall prerequisites and strict-mode wildcard domains. | `CTR-011` |
| **T-CTR-012** | CTR-012 Safe-Outputs Wildcard Push Scope | Warn for unconstrained wildcard PR-branch pushes | Warn for unconstrained wildcard PR-branch pushes. | `CTR-012` |
| **T-CTR-013** | CTR-013 Argument Injection via Package/Image Names | Reject hyphen-prefixed package and image names before subprocess use | Reject hyphen-prefixed package and image names before subprocess use. | `CTR-013` |
| **T-CTR-014** | CTR-014 Supply Chain Attack via Install Scripts | Warn, or reject in strict mode, when Node install scripts are enabled | Warn, or reject in strict mode, when Node install scripts are enabled. | `CTR-014` |
| **T-CTR-015** | CTR-015 Allowed Label Glob Scope | Reject bare `*` safe-output allowed-label patterns | Reject bare `*` safe-output allowed-label patterns. | `CTR-015` |
| **T-CTR-016** | CTR-016 Compile-Time Manifest Drift | Reject new restricted secrets or action references absent from an existing manifest | Reject new restricted secrets or action references absent from an existing manifest. | `CTR-016` |
| **T-CTR-017** | CTR-017 Secret Leakage via Environment Variables and Telemetry | Uncontrolled secret-expression placement, secret-tainted values in OTLP attributes, OTLP-enabled AWF generation with `--exclude-env` support, or universal-consumer Copilot credential routing | Warn, or reject in strict mode, for uncontrolled secret-expression placement; report secret-tainted OTLP attributes with value-free diagnostics; exclude all three host-side OTLP variables from agent, bundled detection, and evals sandboxes while retaining host exporters and non-OTLP behavior. Keep both Copilot credential sources out of OpenAI/Codex credential aliases; introduce the compatible placeholder only inside enabled AWF execution as mapped in Section 7.6. | `CTR-017` |
| **T-CTR-018** | CTR-018 Version Integrity Bypass | Warn, or reject in strict mode, for `check-for-updates: false` | Warn, or reject in strict mode, for `check-for-updates: false`. | `CTR-018` |
| **T-CTR-019** | CTR-019 Cache-Memory Integrity Enforcement | Detection-separated cache access, explicit publication acceptance, and compatibility boundaries | Verify generated cache modes, GHES omission, dry-run precedence, trigger combinations, low-trust write warnings, and failed/missing/rejected detector gates under Section 5.1.3. | `CTR-019` |
| **T-CTR-020** | CTR-020 Conditional Import Security | Reject `imports` entries containing `if` | Reject `imports` entries containing `if`. | `CTR-020` |
| **T-CTR-021** | CTR-021 Workflow Run Trigger Branch Scope | Warn, or reject in strict mode, for unscoped `workflow_run`; always reject missing `workflows` | Warn, or reject in strict mode, for unscoped `workflow_run`; always reject missing `workflows`. | `CTR-021` |
| **T-CTR-022** | CTR-022 Git Subprocess Argument Injection | Reject unsafe remote ref/path arguments before invoking Git | Reject unsafe remote ref/path arguments before invoking Git. | `CTR-022` |
| **T-CTR-023** | CTR-023 Bash Command Allowlist Illusion | Reject explicit bash restrictions for engines that cannot enforce them | Reject explicit bash restrictions for engines that cannot enforce them. | `CTR-023` |
| **T-CTR-039** | CTR-025 Framework Self-Prompt Misattribution | Strip only a leading framework `<system>` block before analysis | Strip only a leading framework `<system>` block before analysis. | `CTR-025` |
| **T-CTR-041** | CTR-026 Generated Job Timeout Expression Injection | Reject non-positive or expression job timeout values | Reject non-positive or expression job timeout values. | `CTR-026` |
| **T-CTR-042** | CTR-027 Allowlisted Bot Synchronization Provenance | An allowlisted bot synchronizes a PR authored by another actor | Authorize only when the bot, repository provenance, and PR author satisfy all trust requirements; otherwise deny with `confused_deputy` or `bot_not_active`. | `CTR-027` |
| **T-CTR-043** | CTR-028 Agent Configuration Restore Provenance | A pull-request-triggered workflow generates an agent job that installs agent content through `steps:` or `pre-agent-steps:` | Emit the base-branch restore of the engine's agent configuration folders and root instruction files after the PR checkout and before any agent-content install step and the agent execution step. | `CTR-028` |
| **T-CTR-044** | CTR-029 Repository Dispatch App Authorization | An allowlisted GitHub App sends `repository_dispatch` and the collaborator lookup reports it absent | Authorize only the allowlisted App, verified as a `Bot` account, on `repository_dispatch`. A same-named `User` account falls through to `on.roles`. Deny non-allowlisted actors, lookup failures, and all other triggers. | `CTR-029` |
| **T-CTR-045** | CTR-030 Activation Checkout Provenance | A workflow with pull-request and/or review triggers generates an activation sparse checkout | Pin supported PR events to the PR base SHA unless `on.activation-context: current` is set; preserve the existing fallback ref for other events and the same-repo guard when activation auth may use `GITHUB_TOKEN`. | `CTR-030` |
| **T-CTR-046** | CTR-031 Private-to-Public Flow Opt-Out | A workflow configures `tools.github.private-to-public-flows` as `allow` or a server-ID list | Reject both forms in strict mode; emit a security warning in non-strict mode. | `CTR-031` |
| **T-CTR-047** | CTR-032 Safe-Output Execution Provenance Spoofing | A built-in, custom, maintenance, or activation-time publisher creates an issue comment, PR description, or PR review comment/reply, including forged markers, buffered comments, cross-repository targets, and custom/disabled footers | Pass the runtime check-run ID only to the publishing step; replace supplied reserved HTML and Markdown markers with trusted metadata; fail closed on invalid or missing identity; verify that the first persisted body retains the creating `run_id` and `run_url` after destination API filtering, using HTML comments except Markdown anchors for each PR review comment. | `CTR-032` |
| **T-CTR-048** | CTR-033 Explicit Checkout Expansion | A checkout selector is an expression or list, with multi omitted, false, true, or non-boolean; imports mix modes | Enable list controls only for literal true; validate single expression results before both jobs' checkout without list restrictions; reject literal lists without opt-in, invalid mode types, invalid single results, and missing multi policy; preserve per-mode merge identity and independent write authorization. | `CTR-033` |
| **T-CTR-049** | CTR-034 Pull Request Fork Admission | A `pull_request` event uses omitted, pattern, wildcard, or author-association fork configuration | Admit same-repository PRs; default to denying forks; admit a fork only when a configured repository pattern or explicit author-association matches; preserve non-PR triggers and do not change permissions or secret availability. | `CTR-034` |
| **T-CTR-050** | CTR-035 Safe-Output Minted Token Reuse | An authored safe-output step references an undeclared `*-app-token` step output | Report the referencing field; error under strict mode, warning otherwise | `CTR-035` |
| **T-CTR-051** | CTR-036 Safe-Output Environment File Mutation | An authored safe-output step writes `GITHUB_ENV`/`GITHUB_PATH` or calls `core.exportVariable`/`core.addPath` | Report the script field; error under strict mode, warning otherwise | `CTR-036` |
| **T-CTR-052** | CTR-037 Safe-Output Credential-Persisting Checkout | An authored safe-output `actions/checkout` step omits `persist-credentials: false` | Report the checkout step; error under strict mode, warning otherwise | `CTR-037` |
| **T-CTR-053** | CTR-038 Safe-Output Handler Input Tampering | An authored safe-output `run` script writes, edits, removes, truncates, moves, or copies onto `/tmp/gh-aw` handler inputs | Report the `run` field; error under strict mode, warning otherwise | `CTR-038` |
| **T-CTR-054** | CTR-039 Privileged Comment Trigger Exposure | Comment/review triggers or inline/centralized AW commands with default, trusted, broadened, imported, dry-run, or malformed roles and weak, absent, strong, disabled, shorthand, imported, malformed, bare-lockdown, or guard-overridden GitHub policy; AW-only, graph-only, and companion inputs | Warn for broadened AW admission plus weak filtering; preserve trusted/default/dry-run roles, approved/merged filtering without lockdown override, explicit tool disablement, unknown-policy abstention, safe triggers, AW-origin suppression, lint opt-out, command coverage without duplicates, independent CTR-008 controls, and emission-based deduplication including bypass, reuse, and warning-write failures | `CTR-039` |
| **T-CTR-055** | CTR-040 Host Copy Link-Following from Agent-Writable Trees | A post-agent host copy or safe-output staging copy whose untrusted source or destination contains a planted leaf symlink, parent-directory symlink, or source swap | Emit `safe_copy.sh` for mapped compiler copy sites, with `actions` excluded from no-clobber consolidation. Refuse leaf and parent links and leave link targets byte-identical; skip symlinked or non-regular sources; replace regular destinations atomically without staging residue. Safe-output staging MUST pin source directories, verify opened files, use bounded copies and publish complete temporary files exclusively; unsupported no-follow platforms fail closed. | `CTR-040` |

The core tests exercise their catalog trigger and assert the expected rejection, warning, rewrite, or runtime-safe output.

### 8.2 Optimizer Protocol Test ID Catalog

| Test IDs | Rules |
|---|---|
| T-CTR-024–038, T-CTR-040 | Suppression and optimizer protocol requirements in Section 6 |

Optimizer tests cover suppression validation/auditing/SLA/expiration; degraded API, timeout, and rate-limit handling; and missed schedules. The concrete norm-to-test mapping is maintained in `specs/compiler-threat-detection-compliance/README.md` (Section 6.4 and Section 6.6 norm tables) and enforced against `pkg/workflow/compiler_threat_optimizer_protocol_test.go` by `TestFormal_ComplianceReadmeNormTestNamesStaySynced`.

### 8.3 Deprecated Test ID Retirement

A test ID that is deprecated under Section 5.4 MUST remain listed in Section 8.1, marked `[DEPRECATED]`, but MUST leave the required conformance gate: `requiredTestIDs()` excludes any row marked `[DEPRECATED]`, so a deprecated rule's test is retained for audit history without being required to pass.

## 9. References

- RFC 2119: Key words for use in RFCs to Indicate Requirement Levels
- GitHub Actions syntax and permissions documentation
- gh-aw security architecture and safe-output specifications
- zizmor maintainers and contributors: [zizmor](https://github.com/zizmorcore/zizmor), [Audit Rules](https://docs.zizmor.sh/audits/), and [MIT License](https://github.com/zizmorcore/zizmor/blob/main/LICENSE) (informative upstream attribution for selected AST checks)
- Depi Security: [Backdooring the next release of Codex through GitHub Action pipeline exploit chaining](https://depi.security/blog/20261111-backdooring-codex/) (November 2026; informative incident record for Section 3.1)

## 10. Change Log

The version history for this specification is maintained in `specs/compiler-threat-detection-changelog.md`. A version change MUST add an entry there in the same pull request that updates Section 2.
