---
title: GitHub Actions Compiler Threat Detection Changelog
description: Version history and dated mapping audits for the compiler threat detection specification
sidebar:
  order: 1006
---

# GitHub Actions Compiler Threat Detection Changelog

**Specification**: https://github.com/github/gh-aw/blob/main/docs/src/content/docs/specs/compiler-threat-detection-spec.md
**Editors**: GitHub Next (GitHub, Inc.)

This changelog records the version history and the dated mapping audits for `docs/src/content/docs/specs/compiler-threat-detection-spec.md`. The specification itself holds only normative requirements; every version bump and every daily optimizer audit entry is recorded here.

## Version History

The 1.0.90 transport contract additionally requires fail-closed rejection of gateway `${NAME}` references after runtime-data substitution, including boundary-assembled references and mixed authored/runtime strings. The pinned gateway expands raw JSON and parsed header/environment values again; launcher-local single-pass replacement does not prevent that downstream credential-expansion path. Regression evidence covers dummy-credential payloads and both downstream expansion stages without live endpoint calls.

Review corrections for 1.0.90 require proven Bash-decoded quoted delimiters, mount expression transport across all JSON engine renderers, and canonical binding values for whitespace-equivalent expressions. Legacy-reference and mixed-value compatibility MUST NOT weaken the downstream expansion check.

Compatibility diagnostics for 1.0.90 reject statically visible mixed gateway/transport values before lock emission and warn, without configuration values, when shell computations will remain literal. The source codemod shares the compiler's Bash boundaries, preserves quoted bodies and comments, and fails atomically on unproven heredocs. These migration aids do not replace runtime rejection of dynamic placeholder data or make gateway variables available on the runner.

Further 1.0.90 review regressions cover scalar/array expression transport, built-in GitHub volume bindings, data-only mount allowlist exports, normalized former heredoc escapes, unsupported CA-path rejection, and suffix-preserving Bash references in the compiler and source codemod. These corrections retain the same runtime guard and compatibility version.

The unreleased 1.0.81 merge-policy mapping also covers ambiguous check producers, compiler rejection of explicit/default/suffixed agent-controlled check names, validated submission-time review ordering, and same-count approval replacement during revalidation. It distinguishes runtime-required `checks: read` from the absence of check-run reads or returned metadata when requirements are empty, in both live and staged mode. Evidence mappings include structural-only debug records, count-only label/pattern logs, and status/phase error logs with full diagnostics retained in untrusted results. Approval provenance remains available for audit and final revalidation; neither metadata designation nor check-name matching authenticates an instruction source or expected check producer, and log minimization does not establish prompt-injection isolation.

| Version | Change |
|---|---|
| 1.0.119 | Section 5.1.2 cross-references Safe Outputs §10.7 (TDP1–TDP7): the detection job takes intent and metadata only from the activation artifact, stages deferred runtime values as untrusted inputs, fails closed on a staging-contract mismatch, gates default-condition custom detection steps on successful preparation, and leaves intent unavailable without an activation job. `CompiledWorkflow.tla` adds `DetectionIntentProvenance` and the `agent-intent` negative control. No new `CTR-*` rule, permission grant, or `T-CTR-*` test ID. |
| 1.0.118 | Section 7.18 removes pre-first-write reconciliation and `first_write_run` (#82245): the first writer establishes `reconciled_through = runNumber` with `unresolved_runs: []`, `prepare_routing_history` denies live exploration for out-of-order runs `<= reconciled_through` not listed in `unresolved_runs`, and post-bootstrap reconciliation is bounded to 2 unfiltered pages (200 runs) per save invocation. No new `CTR-*` rule, permission grant, or `T-CTR-*` test ID. |
| 1.0.117 | Section 7.18 removes the `tools.repo-memory` prerequisite for `model-routing.learning` (#82031) and rejects or skips workflows with no `conclusion` job (such as `tools.comment-memory` without `safe-outputs`). The reserved `memory/adaptive-routing/` namespace, writer permissions, unified-session verdict sourcing, and dry-run guarantees are unchanged. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.116 | Mapping-only: Section 7.4 records that the CTR-012 `push-target` lint accepts `required-author` (#81458) alongside title and label constraints. No new threat ID, permission grant, or lock-file schema change. |
| 1.0.115 | Section 7.18 applies missing-save accounting to the first history write. The optional `first_write_run` field keeps its identity across workflow edits until coverage or a reset catches up with all saved runs (#81191). No permission changes. |
| 1.0.114 | Clarifies CTR-010 compile-time and runtime-import rejection of all JavaScript line terminators (LF, CR, U+2028, U+2029) before expression trimming, with separate compile-time diagnostics rendered on one line. No new threat ID or lock-file schema change. |
| 1.0.113 | Section 7.18 moves the unreleased `adaptive-routing` opt-in to `model-routing.learning` (#81142). `observe` records the ordinary router pick; `false` disables recording without disabling routing. The reserved history namespace, writer permissions, unified-session evidence, and dry-run guarantees are unchanged. No new threat rule or lock-file format change. |
| 1.0.112 | Mapping-only clarification for Section 7.18 and PR #80804: `gh aw compile --dry-run` is an explicit compiler preview mode that validates adaptive-routing eligibility and configuration, preserves parsed `WorkflowData`, omits the compiler-managed `push_routing_history` job and its `contents: write`/`actions: read` permissions from emitted dry-run output, and does not charge dry-run runs as unsaved. Real failed/cancelled runs with an agent started and an existing writer whose conclusion is not success, including skipped/cancelled writers, remain unsaved. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.111 | Mapping-only: adds Section 7.18 for the `adaptive-routing: observe` history writer (#80583): reserved `memory/adaptive-routing/` namespace, job-scoped `contents: write`/`actions: read`, fixed compiler-derived routing identity fields, unified-session verdict sourcing, and test-mapped eligibility behavior. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.110 | Clarifies CTR-017 whole-context secrets exposure and maps `overprovisioned-secrets` diagnostics to it. Literal and dynamic single-secret selection remain distinct from serializing or projecting all secrets; selector expressions are still inspected for nested whole-context exposure. Preserves strict/non-strict severity, local inheritance warnings, the compiler-generated call-workflow fallback exception, and independent credential-placement and disclosure controls. Regression evidence covers the repository-to-secret-name mapping in both Actions and AW ASTs. No new threat identifier, permission, runtime behavior, or lock-file compatibility change. |
| 1.0.109 | Adds CTR-039/T-CTR-054 for comment/review triggers and AW command shorthands, requiring broadened effective actor admission (`all`, `read`, or `triage`) together with explicit weak GitHub integrity filtering or lockdown overriding configured guard fields. Trusted/default roles, approved/merged filtering without lockdown override, and explicit GitHub disablement suppress comment findings; unknown policy, string shorthand, and bare lockdown do not establish weak filtering. Compiler lint uses effective roles (including dry-run overrides), resolved tools, and AW-origin suppression paths, retaining centralized commands beside dispatch graphs. CTR-008 deduplication requires actual validator warning emission. This single unreleased entry incorporates review refinements; external event policies, generated triggers, permissions, runtime authorization, checkout, and template-injection controls are unchanged. |
| 1.0.108 | Mapping-only: adds Section 7.17 for compile-time engine release cooldown lookups (fixed public endpoints, no credentials or redirects, streamed npm metadata, in-memory cache, fail-open warning diagnostics) and the residual risk that literal Copilot installs skip the runtime age check. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.107 | Mapping-only: adds Section 7.16 for loopback-only pre-agent DIFC proxy binding, `Origin` header rejection without wildcard CORS in the HTTP MCP server runner, the owner-private MCP logs report cache, and the `observability.otlp: false` default opt-out. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.106 | Mapping-only: adds Section 7.15 for inert embedding of authored activation markdown metadata (`inertJSON`, chunked `printf` transport) as a CTR-006 data-transport boundary. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.105 | Mapping-only: adds Sections 7.12–7.14 for the experimental token-broker credential boundary, protected safe-output authorization baseline verification (`validate --authorization-policy`), and host runtime temp-variable exclusion with hardened source-download Git. No new `CTR-*` rule or `T-CTR-*` test ID. |
| 1.0.104 | Adds CTR-035 through CTR-038 for accidental misuse of safe-output write credentials by authored `safe-outputs.steps` (minted token reuse, `GITHUB_ENV`/`GITHUB_PATH` mutation, credential-persisting checkout, handler input tampering), enforced by the `safe-output-credentials` Actions/AW lint rule with per-finding threat IDs via `Rule.FindingThreatRuleIDs`, and conformance tests T-CTR-050 through T-CTR-053. |
| 1.0.103 | Aligns the false-positive suppression SLA as MUST within 10 business days for non-strict rejection controls, clarifies that Section 6 `T-CTR-*` identifiers are test IDs rather than catalog rules, and assigns the open CTR-032 destination-filtering obligation to Safe Outputs maintainers under T-CTR-047. Destination-filtering evidence remains outstanding; no implementation behavior changed. |
| 1.0.102 | Audit-only normative clarification mapping existing behavior: `merge-pull-request` requires a scoped, owner-declared `allowed-base-branches` list (compiler, schema, and runtime validation; #77371), and CTR-006 `template-injection` treats actor and user/login metadata as attacker-controlled (#77516). No new threat identifier, permission, or compiler behavior change. |
| 1.0.101 | Audit-only normative clarification that whole-context, `github.*`, `github.token`, and `secrets` references (including wildcard and computed forms) are credential-bearing for prompt bindings and workflow/engine environment validation, while `github.event.*`, `vars.*`, and quoted literals are not. Maps existing implementation (`credential_free_prompt.go`, `awf_env.go`) to `TestCompileEnvCredentialReferences`. No new threat identifier, permission, or compiler behavior change. |
| 1.0.100 | Closes security alert 1093 in the existing CTR-017 secret-leakage/publication boundary. Generated agent step-summary publication now runs only under `always()` plus the successful secret-masking condition. Redaction fails closed on EACCES/EPERM scan errors and summary-symlink unlink failures. The summary publisher uses the shared Linux descriptor-relative no-follow reader, accepts only isolated regular files up to 10 MiB, preserves missing/empty no-op behavior, and rejects symlinks, non-regular files, and replacement races. Evidence includes compiler gating, redaction regressions, guarded-reader regressions, and wrapper coverage. No new threat identifier, permission, workflow schema, or Safe Outputs contract is introduced. |
| 1.0.99 | Specifies AWF-resident advisory invocation decisions, compiler-validated data-only question transport, guarded runtime file evidence, deterministic aggregation and failure abstention, and separate sanitized session/audit accounting. Review corrections reject nonempty lists with protected session capture, normalize nested working directories, and record harness initialization before billable decision requests without claiming a CLI invocation. Heuristic credential screening withholds matching questions as unknown; JSON-escaped evidence records separate file data without claiming semantic instruction isolation or complete secret detection. Preserves safe-output publication authority and existing retry/budget/detection boundaries. Requires matching compiler/setup runtime for configured workflows; absent/empty lists retain existing behavior. Maps local and mocked regression evidence without claiming live deployment or semantic prompt-injection isolation. No new threat identifier or permission grant. |
| 1.0.98 | Applies validated effective runner UID:GID defaults to both built-in `agenticworkflows` and `safeoutputs` backend containers, while retaining explicit user, HOME, and supplementary group settings. Requires owner-only no-follow writes for generated safeoutputs config, tools, metadata, validation, and output files, including replacements; no new threat identifier, permission grant, or lock-file schema change. |
| 1.0.97 | Extends CTR-006 validation to raw `run:` content, including comments and quoted heredocs, while retaining Bash-aware sanitizer and codemod behavior. Clarifies manual migration for prohibited expressions in preserved regions and documents `env:` plus an unquoted heredoc for values. No new threat identifier, permission grant, or lock-file schema change. |
| 1.0.96 | Specifies the GP5c safe-output PR publishing credential boundary: persist the resolved global-App token only on the default host checkout when PR handlers share that App, preserve explicit/static/per-entry authentication and missing-key fallback, and order work-queue reconciliation and App minting before shared checkout. Maps generated-step regressions without claiming live installation access, push identity, or downstream workflow execution. Regenerate workflow locks; no new threat identifier, permission grant, repository-scope expansion, or lock-file schema change. |
| 1.0.95 | Makes object-pack object/byte/entry budgets, subprocess/network deadlines, output buffers, batch sizes, and finite history-depth schedules configurable through repository variables. Preserves defaults and validates settings explicitly without echoing invalid configuration values. Compiler bindings cross gateway/container boundaries and independently source upload-validation and publisher policy from trusted repository variables rather than uploaded metadata or agent-written environment files. Aligns envelope-header and preview enforcement across stages. Deploy matching setup runtime and regenerate workflow locks. Extends the bounded recovery model with trusted configuration, independent publisher budgets, and configurable attempt counts; a checksum-pinned TLC run passed all 18 recovery profiles, controls, and witnesses. This is finite-model evidence, not proof of byte/time thresholds or implementation refinement. No new threat identifier, permission grant, or frontmatter setting. |
| 1.0.94 | Closes raw-staging parent-replacement and pre-upload recovery-envelope disclosure boundaries. Requires descriptor-pinned traversal and post-redaction preview validation before upload, preserves original checkout and structured operation-limit diagnostics, and requires object-pack-compatible fallback instructions without mutating original uploads. Retains selected-object packaging, native pack validation, strict tip verification, and publisher policies. Regenerate workflow locks for the upload guard and deploy the matching setup runtime. A checksum-pinned TLC run on 2026-11-02 UTC passed all 114 safe-output profiles, negative controls, and witnesses; this is bounded-model evidence, not implementation refinement. No new threat identifier, permission grant, or frontmatter setting. |
| 1.0.93 | Makes AGG-005 recovery monorepo-aware: pinned-tip range selection omits unrelated objects; local baseline hints confer no remote authority; trusted fetches start treeless and depth-one, then deepen within pinned finite budgets; changed baseline blobs require independent trusted-tree membership before pre-import hydration. Filtered tree synthesis preserves unchanged promised blobs without hydrating them. Preserves exact event baselines, offline regeneration, preview checks, and publication policies. Updates the bounded recovery model without claiming TLC execution or live GitHub verification. |
| 1.0.92 | Specifies the local-only generation and deferred object-pack recovery boundary through AGG-001–005: transport and configured-program denial, raw/index-only staging, no generation-token forwarding, bounded complete-object packaging and preview verification, isolated authorized fetch before import, exact trusted baselines, and preserved publication policies. Maps offline runtime and real-Git packaging/application regressions plus separate bounded generation/recovery models, without claiming live GitHub authentication, TLC execution, or deployment verification. Preserves privileged publication recovery, transport integrity, and compiler argument safety as independent controls. No patched release, new compiler rejection, `CTR-*` identifier, permission grant, or lock-file schema change is claimed. |
| 1.0.91 | Maps the safe-output container-to-host staging ownership boundary and the shared built-in backend runner-identity policy. Requires validated numeric UID/GID defaults and a writable container-local HOME before configuration publication, preserving explicit overrides, unrelated backends, credentials, mounts, network policy, and guarded private-file/Claim-directory modes. Distinguishes staging, host ZIP upload, and downstream publication failures; ownership is access evidence, not content trust or detector acceptance. Maps startup and guarded filesystem regressions with explicit Linux/container/live-execution limits. Deploy the fixed setup runtime; no new compiler rejection, threat identifier, permission grant, frontmatter setting, or lock-file compatibility change. |
| 1.0.90 | Extends CTR-006 for HIGH CWE-94 alert 1057: unquoted heredocs remain executable expression sinks, including hash-prefixed and quote-looking lines. Requires shared offset-preserving Bash parsing, exact delimiter and tab-strip semantics, continuation-aware quotation, nested quoted-body preservation, full-script comment context, and conservative rejection when parsing or boundary verification fails without destructive sanitizer rewrites or value-bearing parser diagnostics. Documents the residual pre-shell Actions interpolation risk in quoted bodies. Requires MCP expression environment bindings with full SHA-256 names, shell-safe JSON serialization, single-pass parsed-data resolution before URL validation, missing-binding errors, and legacy runner/gateway reference compatibility. Maps cross-path regressions, harmless Bash reproduction, five-engine compilation and runtime transport tests; does not claim whole-program or formal parser safety. Existing locks require recompilation and deployment with the matching gateway startup runtime; no new threat identifier, permission grant, frontmatter setting, or lock-file schema change. |
| 1.0.89 | Adds explicit data-only guidance for event-derived work-queue assignments and protects their rendered envelopes from prompt directives and deferred substitution. Preserves assignment JSON, authored prompt processing, and claim-completion guidance without claiming model-enforced isolation. Clarifies the existing allowance for explicit non-secret `vars`-backed environment aliases, retaining direct `vars` and credential-binding rejection. Maps work-claim and strict/non-strict main/nested-local configuration regressions. Deploy the fixed setup runtime; no new threat identifier, permission grant, or lock-file compatibility change. |
| 1.0.88 | Removes runtime-import network fetching entirely, including previously allowed public HTTPS. Compiler/runtime reject remote targets before network/cache/dedup access, including optional, nested, ranged, deprecated-alias, and false-conditional cases. Removes URL transport/response processing while preserving local author bindings, credential cleanup, and per-node trust metadata. External retrieval moves to the agent's tools inside the AWF sandbox under existing network policy. Migrate remote runtime imports and deploy matching compiler/runtime with regenerated locks; frontmatter compile-time imports are unchanged. No new threat identifier or permission grant. |
| 1.0.87 | Aligns the specification and reference docs with the implemented author/static source matrix, additive version-1 prompt-tree trust labels, pinned GitHub-script rendering with a non-secret token placeholder, post-initialization environment cleanup, and retained output routing/shell helpers. Clarifies that false conditionals do not bypass import validation, trust labels do not promote descendants or values, and older compiler/runtime combinations require matching deployment and lock regeneration. Maps trust-label and all-engine golden regressions. Documentation-only clarification; no generated-output, runtime, permission, or lock-file schema change. |
| 1.0.86 | Supersedes the 1.0.85 prompt launcher contract: keeps pinned `actions/github-script`, supplies a literal non-secret token placeholder instead of its default token, and scrubs inherited environment variables before loading prompt modules. Exposes only `core` and `context` to modules, not authenticated clients or helpers. Removes `/usr/bin/env` child launchers and preserves existing shell validation/printing, author/static import policy, trust labels, and secret-backed binding rejection. Tests cover generated action inputs, runtime environment cleanup, and unchanged shell steps. Cleanup is after action initialization and does not provide pre-startup isolation. Recompile workflow locks; no new threat identifier or permission grant. |
| 1.0.85 | Supersedes the local-fragment capability restriction: repository-local runtime files are author sources and share explicit compiler-selected non-secret bindings, including nested imports, compound expressions and conditions. Remote HTTPS remains expression/directive-free static text with the existing transport boundary. Every prompt-tree node records runtime-assigned `author` or `untrusted` trust, including the root and nested/cached imports. Generated activation prompt steps use credential-free child environments, no default GitHub token or authenticated API client, and no inherited Node startup options. Secret-backed prompt bindings fail even in non-strict mode. Maps author-binding, evaluator-denial, literal-provenance and process-environment regressions. Deploy matching compiler/setup runtime and regenerate locks; prior runs remain unchanged. No new threat identifier or permission grant. |
| 1.0.84 | Extends the static remote-content boundary to inline agent/skill control markers, including closing markers, without disabling author/local definitions or public HTTPS imports. Requires explicit rejection and socket cleanup for protocol upgrades and supported response decompression before text conversion/content validation, with cancellation, timeout and stream errors enforced through decoding. Unsupported/malformed encodings fail rather than becoming corrupted prompt text. Preserves the existing provenance policy and documents the remaining natural-language trust boundary. Deploy the fixed setup runtime; no new threat identifier, permission grant, or lock-file compatibility change. |
| 1.0.83 | Closes two runtime-import capability bypasses without changing the intended provenance policy. Wrapped local-fragment expressions are authorized before conditional placeholder generation, including fenced and unmatched conditionals that could otherwise disclose an author-only environment binding during late substitution. Static remote validation shares the renderer's branch grammar and rejects bare elseif aliases before they can select an enclosing author branch, including aliases assembled by comment removal. Adds focused rejection and author/provenance compatibility regressions. Deploy the fixed setup runtime; no new threat identifier, permission grant, or lock-file compatibility change. |
| 1.0.82 | Restricts remote runtime imports to literal public HTTPS URLs and expression/directive-free content. Rejects HTTP, other schemes, dynamic URLs, and network paths before network access. Validates raw responses before stripping comments/frontmatter or selecting lines; optional imports cannot suppress these failures. Retains all-answer DNS/socket pinning, TLS verification, redirect denial and diagnostic privacy; removes URL disk-cache reads. Preserves local path boundaries and expression capabilities, while validating nested workflows-relative and explicit `.agents` fragments. Maps compiler-mode, static-content and transport regressions. HTTP/remote-expression users must migrate to local files or static HTTPS content and deploy the fixed compiler/setup runtime; prior logs/artifacts remain unchanged. No new threat identifier, permission grant, or lock-file schema change. |
| 1.0.81 | Specifies runtime-import expression isolation under CTR-010/017 while preserving explicit main author-prompt environment bindings. Requires nested/local compile-time rejection, runtime evaluator enforcement, and comment stripping before validation/binding. Documents the separate runner-side SSRF boundary: public IPv4/IPv6 destinations, all-answer DNS validation pinned to sockets, no redirects or unchecked connection reuse, preserved TLS verification, and resolution/body timeouts. Requires redacted URL diagnostics without changing query-sensitive requests/cache keys and invalidates pre-policy URL cache entries. Maps scoped compiler, fuzz, token-denial, destination, timeout, cache, and redaction regressions with explicit mock/static-analysis limits. Also maps experimental `merge-pull-request` hardening to the compiler/runtime boundary in Section 7.7: expected-head SHA binding without mutation retry, fail-closed review evidence and pagination, workflow-owned `required-checks` and independent human `required-approvers`, final policy revalidation, staged parity, and partial decision evidence. Maps compiler/schema/permission tests and mocked runtime/manager regressions without claiming live GitHub or deployment verification. Preserves experimental status, existing authority limits, and threat-warning abort behavior. Documents optional-policy defaults, credential and check-producer trust, residual non-atomic policy races, and limits of reverting downstream effects. Deploy the fixed setup runtime and regenerate affected locks; prior logs/artifacts are unchanged. New merge-policy settings require recompilation; live handlers and their GitHub App tokens require `checks: read` even without configured checks, for runtime branch-policy requirements. No new compiler threat identifier or lock-file schema change. |
| 1.0.80 | Extends CTR-017 with provider-scoped universal-consumer Copilot credentials: neither secret-based nor `copilot-requests: write` credentials may be aliased to OpenAI/Codex credential variables. Requires the compatible client placeholder only inside AWF execution after startup discovery, preserving gateway aliases, direct/harness/protected execution, sandbox-disabled behavior, and other providers. Maps exact generated-YAML and fake startup/client environment regressions without claiming live AWF verification or upstream partial-key redaction. Existing locks require recompilation; previous runs/artifacts and explicit author overrides remain separate boundaries. No new threat identifier, permission grant, frontmatter setting, or lock-file schema change. |
| 1.0.79 | Clarifies drive-memory's separate persistence boundary: admitted issue/slash-command runs retain detection-accepted writes through repository/ref/drive-name preview storage, not Actions cache event/token policy. Documents cross-event content reuse, unverified service-side enforcement, detector limitations, and dry-run/restore-only/no-detection behavior. Adds exact generated-YAML and event/result regression evidence without changing production behavior, threat identifiers, or lock-file compatibility. |
| 1.0.78 | Synchronizes CTR-019 with the implemented cache lifecycle: restore and local edits, artifact handoff, stricter successful-agent/detection/event publication gates, optional validation, and later restoration. Records policy-hash/custom-key/repository-scope limits, artifact-only retention, and the absence of retroactive cache authentication or purge. Distinguishes platform cache-token read policies, entry restore-only configuration, dry-run, and host-side MCP read-only compilation. Maps compiler sink validation, native scalar handling, namespace/lifecycle regressions, and the limits of existing workflow/safe-output/MCP TLA+ models. Documentation/evidence clarification only; no new runtime behavior, threat identifier, or lock-file compatibility change. |
| 1.0.77 | Closes the empty dependency-cache list exception to the detection-enabled agent's read-only cache policy: only parsed, nonempty entries preserve dependency-save capability. Requires independent validation of workflow- and job-level cache-mode literals before actionlint compatibility suppression, including trusted events without cache actions. Maps empty-list generated-YAML, invalid-scalar CLI, and reusable-caller regression coverage. Preserves valid dependency saves, dry-run, GHES, and no-detection boundaries; no new threat identifier, frontmatter setting, or lock-file schema change. |
| 1.0.76 | Fixes an incomplete cache-write denylist that allowed issue/discussion runs to override GitHub's default-branch read-only cache boundary. Publisher and dependency-save guards now share a fail-closed allowlist matching the seven documented write-capable events plus merge-ref-isolated `pull_request`; missing and unknown events are denied. Extends known-event lint diagnostics, mixed-trigger and reusable-caller coverage, and the acceptance matrix, including accepted no-output results. Preserves dry-run, GHES, dispatch, and no-detection boundaries. Also adds literal `checkout.pull-request-floating-head`, default false, as an explicit current-head/non-approval alternative to event revision binding, preserving SHA fetch, fetch-time revalidation, actual-HEAD verification, authorization, and checkout-disable policies. Generated locks require regeneration for cache access; no new threat identifier or permission grant. |
| 1.0.75 | Blocks cache-memory publication on `pull_request_target`, `issue_comment`, and `workflow_run` regardless of detector acceptance, preventing low-trust publication into trusted cache lineages. Preserves trusted dependency-cache saves through runtime-conditioned actions and trigger-scoped tokens, explicitly documenting their pre-detection write capability. Shares the detection-acceptance helper with drive-memory publication and custom-job guards. Extends narrow actionlint compatibility to job-level cache policies while preserving malformed-value and misplaced-key errors. Maps trust/save, rejection, dry-run, and compatibility tests; generated locks require regeneration. Also maps runtime immutable PR revision isolation and actual-HEAD verification, replacing the moving-ref description: event/review revision binding, fail-closed stale revision and dispatch context checks, event-only revision propagation, and explicit current-head/non-approval semantics for issue comments and unbound manual dispatch. Preserves actor/bot authorization, checkout provenance policy, credential and sparse/shallow behavior, and independent safe-output lifecycle checks. No new threat identifier, frontmatter setting, permission grant, or lock-file schema change. |
| 1.0.74 | Strengthens CTR-019 with read-only agent cache tokens, restore-only frontmatter dependency caches, a separate write-only cache-memory publisher, and explicit detector acceptance in addition to successful jobs. Specifies warning/failed/skipped/missing detection handling, dry-run precedence, the existing CLI/config GHES opt-out, and unchanged no-detection behavior. Maps effective low-trust explicit-write diagnostics and generated-YAML/acceptance regression coverage. Separates capability grants from artifact authenticity and records GHES, custom-job, unsigned-content, and persistent-runner limitations. Also specifies the default Actions/AW `privileged-checkout` and `artifact-execution` warning contracts, mapping adversarial, benign, registry, and compiler integration evidence. Separates unsafe checkout opt-outs and direct source selection from authorization, and cross-run workspace extraction or modeled execution from artifact authenticity. Includes token-gated built-in cross-run lookup, context-aware workspace and runner-temp paths with ancestor containment, metadata-only npm commands, clone source operands, forced PR refspecs, additional commit selectors, a boolean-guarded landed merge-SHA exception with bounded dependency/status propagation, atomic multiline interpolation, and runner-default shell boundaries. Clarifies pwn-request compiler coverage versus runtime and deployment trust, including trusted custom execution, immutable-pin currency, actor versus historical-revision approval, upstream artifact-as-data handling, host/cache persistence and separation, platform-policy limits with date-independent effective-policy checks, opt-outs, and safe-output warn mode. Preserves data-only consumers, current-run artifacts, strict PRT policy and clean-detection gates, direct template-injection protections, offline compilation, and full-SHA pinning. Unknown or historical SHAs are not assigned invented vulnerability status. Generated locks require regeneration for cache access changes; the new review warnings add no runtime enforcement. No new threat identifier, compiler rejection, permission grant, frontmatter setting, or lock-file schema change. |
| 1.0.73 | Audit-only clarification that same-repository bot PR `edited` checkout is a runtime trust control restricted to allow-listed actors and body-only changes under Security Architecture Specification RS-05a. No new threat identifier, permission grant, or lock-file schema change. |
| 1.0.72 | Audit-only clarification that same-repository bot PR `labeled` events remain subject to the RS-05a collaborator permission floor. No new threat identifier, permission grant, or lock-file schema change. |
| 1.0.71 | Added a separate compiler-only `artipacked` exception for agent checkouts immediately followed by compiler-owned credential cleanup and verification. Requires current-compilation provenance, unique full-block parsed-field matching, exact adjacency, and statically proven discovery coverage; altered, authored, ambiguous, interrupted, deep-path, and unknown-path blocks remain warned. Preserves runtime YAML, per-checkout authentication, other diagnostics, and standalone lint. Maps adversarial, discovery-depth boundary, multi-repository, sparse-checkout, compilation, and provenance-reset regressions. |
| 1.0.70 | Specifies generated admission-output gating for agent, threat-detection, evals, and conclusion usage/session steps. Disabled admission emits no activation admission-output references; dry-run component execution omits admission environment bindings. Preserves component-specific budget selection and independent grader, daily-credit, and job-duration bindings. Also specifies the compiler-only `artipacked` warning exception for retained-credential checkouts in the exact generated `safe_outputs` PR checkout/authentication block, requiring current-compilation provenance, a unique full-block parsed-field match, and provenance reset between workflows; modified or ambiguous blocks remain ineligible. Preserves authored-step and other-job diagnostics, other rules, errors, analysis failures, standalone lint, and runtime authentication. Maps admission-only lint compilation, component/usage, exclusion, multi-repository, compiler integration, and reuse regressions. Regeneration removes stale references; no new threat identifier, permission grant, or lock-file schema change. |
| 1.0.69 | Restored CTR-005's `detection-gate: status-only` syntax and added a bounded TLA+ model for the validated exception: detection completion ordering, failure/warn continuation, and prohibited agent-data access. No new threat identifier, permission grant, or lock-file schema change. |
| 1.0.68 | Specified the supporting runtime privacy contract for CLI proxy and MCP gateway startup diagnostics: name-only proxy forwarding, redaction of all six runner proxy variables and late mask registrations, coalesced credential overlaps, private capture, withheld gateway configuration stdout, and bounded fail-closed CLI publication. Mapped concrete regression suites and added proxy-bearing upstream-failure and gateway late-mask coverage. Does not claim arbitrary-log confidentiality or additional CTR-017 static analysis; no new compiler rejection, threat identifier, permission grant, or lock-file schema change. |
| 1.0.67 | Audit-only clarification of retained PR-head checkout after source-branch deletion. Maps same-repository `pull_request` ref isolation and actual checked-out baseline export to RS-05a, preserves fatal checkout errors and independent safe-output lifecycle checks, and leaves CTR-008/028/030 unchanged. No new threat identifier, permission grant, or lock-file schema change. |
| 1.0.66 | Extended CTR-005 with custom-job ordering and detection gates. The compiler checks the final graph, rejects unordered and pre-detection downstream jobs, and adds non-overridable successful-job and clean-output guards to ordinary downstream custom jobs, including reusable workflow calls. Adds a contract-validated `detection-gate: status-only` exception for leaf status-reporting jobs that cannot consume agent-derived data. Failure, cancellation, skips, missing results, and warn-mode findings block ordinary custom jobs; disabled detection remains exempt. Mapped the transitive Actions/AW `custom-job-detection` subset, the opt-out contract, graph/condition regressions, and regenerated lock files. No new threat identifier or lock-file schema change. |
| 1.0.65 | Added `otlp-secret-leak`, an Actions/AW AST lint subset of CTR-017 that detects secret-tainted OTLP span/resource attributes and modeled Actions environment flows with value-free diagnostics. Documented that the check is advisory and cannot identify hard-coded credentials, arbitrary runtime values, or collector trust. No new threat identifier or lock-file schema change. |
| 1.0.64 | Adds the compromised-intermediate-CA threat and maps bootstrap/runtime controls to security architecture §6.8: independently authenticated AWF/Copilot checksum manifests, literal frontmatter manifest-pin overrides bound to explicit versions, compiler-pinned Compose bytes, authenticated apt signing key, HTTPS-only redirects, actual Go release-toolchain verification and bounded runtime inventory. Overrides propagate through matching detection/eval installations; Copilot overrides bypass toolcache activation. Preserves CTR-011 destination authorization as a separate boundary and records broader download enforcement as a candidate. Unreviewed release downloads without a supplied pin fail closed; no new threat identifier or lock-file schema change. |
| 1.0.63 | Audit-only clarification of the Copilot SDK runtime boundary: explicit staged-only skill registration with ambient discovery disabled, hard rejection of file and symlink roots, and unchanged permission-denial counting and termination. Separates prompt recovery guidance from authorization and preserves CTR-023 engine-capability checks and CTR-028/030 generated provenance requirements. No new threat identifier or lock-file schema change. |
| 1.0.62 | Added authored `pull-request-target-checkout` (CTR-008 subset) and `prompt-expression` (CTR-010 subset) rules, bringing the AST registry to 23 rules. Shared existing base-ref and literal-pair trust predicates with compiler checkout validation and reused the Actions expression visitor for prompt checks. Preserved authored strict/non-strict checkout policy, import uncertainty, exact allowlist matching, value-free prompt diagnostics, and native Actions evidence boundaries. Prompt checks reject multiline/malformed interpolations and blocked property traversal without claiming the full context allowlist. Added registry, CLI, compiler-policy, cancellation, and repository-workflow regressions. No new threat identifier or lock-file schema change. |
| 1.0.61 | Added known compiler threat IDs to every built-in AST rule, propagated registry-owned references through text/JSON diagnostics and rule listings, and moved detailed lint reference content out of the CLI page. Unmapped extension rules can omit the reference. Checks URL-filter SSL prerequisites in compiler-accepted non-strict `sandbox.agent.args`; legacy `network.firewall` blocks require migration rather than an invalid SSL-setting remedy. Added mapping, output, and source-to-compiler regressions without changing the compiler schema. No new threat identifier or lock-file schema change. |
| 1.0.60 | Reviewed the threat catalog against the 18-rule Actions/AW registry and added three authored-AW checks: privileged PR-target role admission (CTR-008 subset), safe-output shell expansion (CTR-009), and URL-filter SSL prerequisites (CTR-011 subset), bringing the registry to 21 rules. Shared the existing lexical shell detector with compiler validation without changing its policy. Preserved strict/non-strict role severity and scoped warning suppression, import uncertainty, value-free diagnostics, and native Actions evidence boundaries. Added registry contracts, CLI regressions, shared-detector tests, and repository-workflow coverage. No new threat identifier or lock-file schema change. |
| 1.0.59 | Required registry-wide positive/negative contracts across supported ASTs and strict/non-strict AW. Added debug-only CLI visibility for secret-leak coverage warnings while preserving internal diagnostics, error findings, analysis failures, and other rules' warnings. Corrected JavaScript object-rest member provenance without filtering genuine secret-derived values. No new threat identifier or lock-file schema change. |
| 1.0.58 | Added AST-only observable subsets for tool scope (CTR-003), sandbox configuration (CTR-004), image argument injection (CTR-013), explicit checkout expansion (CTR-033), and fork author-association values (CTR-034), bringing the registry to 18 rules. Preserved import uncertainty and authored strict policy without inferring runtime provenance, capabilities, visibility, or authorization. Refined opt-in JavaScript masking/public-metadata semantics while retaining unresolved-flow warnings. No new threat identifier or lock-file schema change. |
| 1.0.57 | Converted further compiler policies into AST linters: bare network allowances (CTR-011 subset), unconstrained wildcard PR-branch push targets (CTR-012 subset), enabled Node install hooks (CTR-014), and bare label allowlists (CTR-015). Rules declare AW/Actions AST targets; the CLI accepts `.md`, `.yml`, and `.yaml` without compilation. AW-only checks visit explicit execution nodes and report unavailable generated-flow coverage. Preserved source strict-policy severities, always-warning push findings, deprecated constraint aliases, import uncertainty, and valid domain/label patterns. No new threat identifier or lock-file schema change. |
| 1.0.56 | Added independently observable explicit permission-scope and invalid OIDC-read checks (CTR-001 subset), plus authored AW source checks for disabled version checking (CTR-018), conditional imports (CTR-020), and private-to-public flow opt-outs (CTR-031). Extended the CTR-017 subset with opt-in native Go TypeScript compiler-backed JavaScript analysis. Documented strict-policy severities, native Actions/source-evidence boundaries, explicit JavaScript compiler/source configuration, and deferred authorization/import-resolution obligations. No new threat identifier or lock-file schema change. |
| 1.0.55 | Mapped independent Actions/AW AST lint checks for immutable action references (CTR-002), direct template injection (CTR-006), modeled secret disclosure (CTR-017), workflow-run scope (CTR-021), and literal job timeouts (CTR-026). Documented observable subsets, concrete implementation/test evidence, and candidates requiring source policy, semantic analysis, or runtime evidence. No new `CTR-*` identifier, replacement of existing conformance requirements, or lock-file schema change. |
| 1.0.54 | Added MCP-COMPILE-001–006 for the host-side compilation boundary: startup-only write capability, dedicated read-only mode plus `--no-emit --no-check-update`, early rejection of writing/scanner options, filesystem and Docker image-store preservation, cached-only remote imports and nested includes rooted at the repository, generated-YAML validation independent of stale locks, and write-enabled authorization/emission. Preserved trusted CLI no-emit import population. Mapped concrete regression tests and a bounded TLA+ model with synthetic negative controls and reachability witnesses. No new generated-workflow `CTR-*` rule or lock-file schema change. |
| 1.0.53 | Audit-only clarification that same-repository bot checkout on `pull_request` and `pull_request_target` `ready_for_review` and `reopened` events is a runtime trust control governed by Security Architecture Specification RS-05a, not a new compiler threat rule. |
| 1.0.52 | Audit-only clarification of the safe-output patch/bundle runtime integrity boundary (PTI-001–007 and bounded TLA+ evidence), plus CTR-033 / T-CTR-048 for explicit `checkout.multi: true`, single-repository expression validation in agent and safe-output jobs, mode-preserving merges, and bounded TLA+ negative controls and reachability witnesses. No new generated-workflow compatibility change beyond CTR-033. |
| 1.0.51 | Extends CTR-008 to reject `pull_request_target` with `on.roles` containing `read` or `all` in strict mode; in non-strict mode, the dangerous feature flag suppresses only the roles warning. |
| 1.0.50 | Extended CTR-032 with creating-run traceability for every issue comment, PR description, and PR review comment from first publication. Specified HTML execution markers except percent-encoded Markdown anchor markers for review comments and replies, independent of visible footers, with forged-marker and destination API filtering coverage required. |
| 1.0.49 | Added CTR-032 for step-scoped safe-output publishing identity, replacement of forged execution-provenance comments, and fail-closed runtime metadata validation. |
| 1.0.48 | Audit-only clarification that same-repository checkout for allow-listed App comments and reviews is a runtime trust control governed by Security Architecture Specification RS-05a, not a new compiler threat rule. |
| 1.0.47 | Audit-only clarification that same-repository checkout for allow-listed App comments is a runtime trust control governed by Security Architecture Specification RS-05a, not a new compiler threat rule. |
| 1.0.46 | Extended CTR-017 OTLP exclusions to evals AWF sandboxes and mapped evals-enabled/disabled regression coverage. |
| 1.0.45 | Extended CTR-017 with OTLP collector endpoint/header exclusions for agent and inline/external threat-detection AWF sandboxes when `--exclude-env` is supported; retained host-side exporter access and mapped OTLP-enabled/disabled regression coverage. |
| 1.0.44 | Clarified CTR-001: the `id-token: write` audience/trust-policy reminder is informational and does not increment compiler warnings or block warnings-as-errors validation; OIDC permission enforcement remains unchanged. |
| 1.0.43 | Clarified CTR-008 for the scoped `pull_request_target` checkout policy: exact literal allowlist matching, warning-only risk acknowledgment, and rejection of configured `fetch` values. |
| 1.0.42 | Audit-only clarification that same-repository bot PR checkout authorization is a runtime trust control governed by Security Architecture Specification RS-05a, not a new compiler threat rule. |
| 1.0.41 | Added CTR-031 for strict rejection and non-strict warning of `tools.github.private-to-public-flows`, which can expose private data through public logs or destinations. |
| 1.0.40 | Added CTR-030 for PR-base provenance of activation sparse checkout before loading imports or skills; preserves non-PR refs and the `GITHUB_TOKEN` same-repo fallback guard. |
| 1.0.39 | Added CTR-029 for fail-closed authorization of allowlisted GitHub Apps that send `repository_dispatch`; a conclusive absent collaborator lookup is accepted only for the allowlisted App on that trigger. |
| 1.0.38 | Audit-only review of the safe-outputs workspace checkout discovery path; the agent-writable workspace trust boundary is a runtime control recorded in the safe-outputs (Threat T7, RCR1–RCR7) and checkout-behavior (§3.5, T-CHK-016) specifications, and is not a new compiler threat class. |
| 1.0.37 | Added CTR-028 for base-branch agent configuration restore provenance on pull-request triggers; the restore is emitted after the PR checkout and before any step that installs agent content, for every engine. |
| 1.0.36 | Audit-only review; Opengrep build-reproducibility alerts (`github-actions-npm-install-non-deterministic`, `actions-uv-pip-install-non-deterministic`, `actions-pip-install-inline-no-hash-check`, `github-actions-setup-node-missing-version`, `dockerfile-non-sha-pinned-image`) are external-scanner findings outside conformance scope; no new CTR rule required. |
| 1.0.35 | Audit-only review; open code-scanning alerts (#681/#678/#676/#675 allocation-overflow, #679 useless-assignment, #674/#669/#668/#667 bad-redirect-check, #663 http-to-file-access, #657 smoke-test dummy, #652/#651 stale GraphQL-injection claim, #680 out-of-context stray commit artifacts) are not new compiler threat classes. |
| 1.0.34 | Added CTR-027 for trusted same-repository allowlisted bot synchronization and fail-closed confused-deputy handling. |
| 1.0.33 | Audit-only review; issue #59894's `close_issue.cjs` command-injection claim is a false positive (no `exec`/subprocess call exists in the file). |
| 1.0.32 | Audit-only review; #675–677 and #667–669/#674 are not new threat classes. |
| 1.0.31 | Audit-only review; #672 is not a new threat class. |
| 1.0.30 | CTR-001 status-function guard mapping update only. |
| 1.0.29 | CTR-004 Playwright renderer mapping update only. |
| 1.0.28–1.0.27 | CTR-004 enclave and CTR-006 guard-renderer mapping updates only. |
| 1.0.26 | Added CTR-026 timeout-expression rejection. |
| 1.0.25–1.0.23 | Added CTR-025 and mapping-only audit updates. |
| 1.0.22 | Added suppression and optimizer-failure requirements. |
| 1.0.21–1.0.15 (including 1.0.20) | Added CTR-022, CTR-023, and CTR-021. |
| 1.0.14–1.0.8 | Added CTR-020, CTR-019, CTR-018, CTR-017, and CTR-016. |
| 1.0.7–1.0.0 | Established CTR-001–015, conformance model, and daily reconciliation. |

## Mapping Audits

### Mapping Audit (2026-11-27)

Reviewed 11 commits from the last two days that could affect compiler-generated workflow safety: #81458, #81456, #81419, #81404, #81382, #81371, #81265, #81234, #81381, #81403, and #81485.

Findings and disposition:

- PR author restriction (#81458): `required-author` on `update-pull-request` and `push-to-pull-request-branch` is already handled. The CTR-012 `push-target` lint treats it as a wildcard-push constraint (`TestPushTargetRule`, `pkg/workflow/lint/policy_conversions_test.go`). Separately, `push-to-pull-request-branch` handler permissions include a `pull-requests: read` mode (`pkg/workflow/safe_outputs_permissions_test.go`); this is not an `issues: read` grant for the filter. Updated the Section 7.4 CTR-012 mapping and bumped to 1.0.116. No new `CTR-*` rule.
- Native issue status safe output (#81265): `set-issue-status` uses the existing guarded safe-output permission logic, with close/reopen denied by default; no new compiler-detectable construct. No new `CTR-*` rule.
- Sanitizer allowlist hardening (#81404), DIFC proxy image pull retry (#81382), enterprise-token release-check scoping (#81456), and first-write routing accounting (#81234): runtime or CLI behavior. The Section 7.16 loopback-only proxy listener and Section 7.18 history writer boundaries are unchanged. No new `CTR-*` rule.
- `file-access` prompt lint (#81371), JSON unknown-field linter (#81419), graders accounting (#81381), and test/docs/workflow-guidance commits (#81403, #81485): advisory or repository-development tooling, not compiler-generated workflow security checks. No new `CTR-*` rule.
- No production `threat-detection-suppress` annotation requires suppression SLA action.
- Steering issue #81489 had no comments.
- Go tests were not executed; only specification and changelog text changed and no implementation was modified. The GitHub integrity filter withheld pull-request file lists, so dispositions rely on PR descriptions and local source inspection. Code-scanning alerts were not retrieved separately.

### Mapping Audit (2026-11-26)

Reviewed 11 commits from the last two days (most recent: #81182, #81171, #81162, #81144, #81142, #81116, #81034, #81033, #80999, #80766, #80582) touching compiler, linter, and runtime security boundaries. Commits #81108, #81167, and #81151 below are context-only references and are not part of that reviewed set.

Findings and disposition:

- Shell AST finding preservation (#81033): already implemented. The CTR-038 visitor in `pkg/workflow/lint/safe_output_credentials.go` latches `found = true`, and the remote-script walker in `remote_script_execution.go` appends diagnostics without overwriting earlier findings as it continues traversing sibling statements and redirects. Existing CTR-038 cases in `safe_output_credentials_test.go` cover protected redirects combined with stderr redirection in both orders; Section 7 already maps CTR-038 to those files. No spec change and no new `CTR-*` rule.
- Routing-history reconciliation (#81171, #81162, #81144) and `model-routing.learning` configuration (#81142): runtime reconciliation and configuration changes within the Section 7.18 history writer; the reserved namespace, writer permissions, and dry-run guarantees are unchanged. No new `CTR-*` rule.
- Sandboxed threat detection port to JavaScript (#80582): runtime detector shipped by the setup action; it does not alter the compiler-emitted detection gate or CTR-detection-gate rules. No new `CTR-*` rule.
- Sensitive public file permission linter (#80766), TrimSpace byte-conversion analyzer (#81116), and coverage staging conflict rejection (#81034): repository development tooling, not checks on compiler-generated workflows. No new `CTR-*` rule.
- Project status update safe-output defaults (#80999), CLI help (#81108), and documentation/context changes (#81182, #81167, #81151): no compiler-generated security construct changed.
- The `schema-demos/schema-demo-threat-detection-suppress.md` workflow contains a coverage-only demo annotation; no production `threat-detection-suppress` annotation requires suppression SLA action.
- Steering issue #81199 had no comments.
- Go tests could not be executed (the required Go 1.27.4 toolchain download failed offline). Only changelog text changed; no implementation or specification was modified. The GitHub integrity filter withheld pull-request file lists, so dispositions rely on commit messages and local source inspection. Code-scanning alerts were not retrieved separately.

### Mapping Audit (2026-11-24)

Reviewed the only compiler-relevant commit in the last two days: #80583 (adaptive-routing observe mode).

Findings and disposition:

- Adaptive routing history writer ([#80583](https://github.com/github/gh-aw/pull/80583)): the compiler already enforced the reserved `memory/adaptive-routing/` branch, job-scoped `contents: write` + `actions: read`, quoted compiler-derived routing identity fields, and unified-session verdict sourcing. Section 7.18 maps only the eligibility cases asserted by regression tests: fixed/non-routed models, `workflow_call`, and missing repo-memory; the repository-default skip is tested for fixed/non-routed models and `workflow_call`. Added the mapping and bumped to 1.0.111. No new `CTR-*` rule; the observe-mode regression test asserts that the agent job and all other jobs are unchanged.
- No `threat-detection-suppress` annotations were reviewed beyond the prior audit's finding, so no suppression SLA action applies.
- Steering issue #80597 had no comments.
- Go tests could not be executed (the Go 1.27.4 toolchain download failed offline). Only specification and changelog text changed; no implementation was modified. Code-scanning alerts were not retrieved separately.

### Mapping Audit (2026-11-22)

Reviewed commits from the last two days (most recent: #79905, #79909, #79925, #79924, #79903, #79961, #79906, #79887, #79888, #79119, #79876) touching compiler, CLI, and runtime security boundaries.

Findings and disposition:

- Pre-agent proxy and MCP HTTP access narrowing (#79924): already implemented in `start_difc_proxy.sh` (`PROXY_LISTEN=127.0.0.1:18443` in host-network mode, loopback-only publication in bridge mode) and `mcp_http_server_runner.cjs` (403 for any `Origin` header, no wildcard CORS), with tests in `mcp_http_server_runner.test.cjs`. Added Section 7.16 mapping. No new `CTR-*` rule.
- Owner-private MCP logs report cache (#79903): already implemented in `pkg/cli/mcp_logs_report_cache_unix.go` with tests in `mcp_logs_guardrail_cache_test.go`. Mapped in Section 7.16.
- OTLP default opt-out (#79909): already implemented by `isOTLPDisabled` and `injectOTLPConfig`, with `TestCompileOTLPOptOut`. Mapped in Section 7.16; CTR-017 exclusions are unchanged.
- Activation metadata DEL escaping (#79925): YAML-compatibility fix to `inertJSON` covered by the existing Section 7.15 mapping and `TestInertJSON`; the PR states it is not an injection fix. No spec change.
- Self-hosted AWF Docker lease serialization (#79119), reproducible Copilot SDK/TypeScript LSP/PageIndex installs (#79887, #79888, #79883), release asset attestation (#79876), dependency patches (#79910–#79915), Copilot effort-suffix translation (#79905), frontmatter `: null` preservation (#79906), and CI/benchmark fixes (#79961, #79917): availability, supply-chain pinning, or tooling changes outside compiler threat-detection rules; no new compiler detection class.
- No `threat-detection-suppress` annotations exist in workflow sources outside this optimizer prompt (the only match is the schema demo `schema-demos/schema-demo-threat-detection-suppress.md`, a demonstration with no owner or expiry), so no suppression SLA action applies.
- Go tests could not be executed (the required Go 1.27.4 toolchain is unavailable offline). Only specification, changelog, and changeset text changed; no implementation was modified. Code-scanning alert listing was not retrieved separately; dispositions rely on commit messages and local source inspection.

### Mapping Audit (2026-11-21)

Reviewed commits from the last two days (most recent: #79630, #79596, #79597, #79617, #79600, #79598, #79549, #79576, #79558, #79565, #79572, #79546, #79498, #79482) touching compiler, CLI, and runtime security boundaries.

Findings and disposition:

- Activation metadata quoting regressions (#79597): already implemented by `inertJSON` and the chunked `printf` transport in `pkg/workflow/compiler_yaml.go`, now with shell-breakout tests in `compiler_markdown_metadata_test.go`. Added Section 7.15 mapping as a CTR-006 data-transport boundary. No new `CTR-*` rule.
- One-shot OTEL configuration (#79549): its compiler changes were restored before merge; CTR-017 OTLP exclusions and attribute lint are unchanged.
- Repo-memory overlapping-run replay (#79558), per-attempt safe-output isolation and temporary-target authorization (#79546, #79498, #79482), and token-broker safe-output tests (#79572): runtime or test-only changes within existing safe-output and token-broker controls (Sections 7.9 and 7.12); no new compiler detection class.
- Code Scanning work queue (#79600), alias wildcards (#79576), ledger verification (#79617), CLI help (#79596), Dependabot manifests (#79565), and validation coverage (#79598): no compiler-generated security construct changed.
- No `threat-detection-suppress` annotations exist in workflow sources outside this optimizer prompt, so no suppression SLA action applies.
- Go tests could not be executed (the required Go 1.27.4 toolchain is unavailable offline). Only specification, changelog, and changeset text changed; no implementation was modified. The GitHub integrity filter withheld pull-request file lists, so dispositions rely on commit messages and local source inspection.

### Mapping Audit (2026-11-20)

Reviewed commits from the last two days (most recent: #79351, #79361, #79342, #79334, #79321, #79105, #79295, #79287, #79268, #79280, #79277, #79282, #79283) touching compiler, CLI, and runtime security boundaries.

Findings and disposition:

- Safe-output credential misuse lint (#79268): already covered by CTR-035–CTR-038 (spec 1.0.104); no change.
- Token-broker authentication for GitHub tools and safe outputs (#79105): already enforced by `validateTokenBrokerGitHubConfig`, `validateTokenBrokerInference`, `validateTokenBrokerRequestPermissions`, `tokenBrokerSelfHostedJobs`, and the AWF bootstrap exclusion, with tests in `token_broker_test.go` and `token_broker_github_test.go`. Section 7.12 maps bootstrap exclusions to `ComputeAWFExcludeEnvVarNames` and custom-job permission extraction to `extractCustomJobCoreProperties`; self-hosted warnings remain mapped to `tokenBrokerSelfHostedJobs`. No new `CTR-*` rule.
- Protected authorization baseline verification (#79287): already implemented in `pkg/cli/authorization_*.go` with tests. Section 7.13 distinguishes incomplete verification from detected violations, requires a matching verified repository ID, and documents the repository slug as optional schedule-scattering context. No new `CTR-*` rule.
- Host runtime TMPDIR excluded from AWF sandbox env (#79277) and hardened disposable source-download Git (#79067): already implemented in `awf_command_builder.go` and `pkg/gitutil/source_command.go` with tests. Added Section 7.14 mapping. No new `CTR-*` rule.
- Azure Monitor connector (#79282), webhook gateway specification and TLA+ models (#79283), native Copilot credit reporting (#79295), LangGraph engine (#79280), and trace-context propagation (#79351): no new compiler detection class; designs, runtime, or telemetry only.
- No `threat-detection-suppress` annotations exist in workflow sources outside this optimizer prompt, so no suppression SLA action applies.
- Go tests could not be executed (the required Go 1.27.4 toolchain is unavailable offline; local Go is 1.26.11). Only specification and changelog text changed; no implementation was modified.

### Mapping Audit (2026-11-14)

Reviewed commits from the last two days touching compiler, parser, bootstrap, and runtime security boundaries.

Findings and disposition:

- Required scoped `allowed-base-branches` for `merge-pull-request` (#77371): already enforced by `validateMergePullRequestBaseBranches` and the runtime handler, with tests. Added the compiler validation and serialization requirement and test mapping to Section 7.7. No new `CTR-*` rule.
- Actor/user-login template-injection sources (#77516): already enforced by `pkg/workflow/lint/template_injection.go` and covered by `TestTemplateInjectionSources`. Clarified the CTR-006 conformance row. No new `CTR-*` rule.
- Firewall v0.29.13 and MCP gateway v0.5.9 bump (#77338): `DefaultFirewallVersion` matches the v0.29.13 checksum pin in `actions/setup/sh/release_integrity.sh`; covered by existing bootstrap release-digest controls. No rule change.
- Fixed Pi sub-agent executable (#77474), skipped ledger persistence on safe-output failure (#77480), duplicate-footer, and dependency-ordering fixes: runtime or safe-output behavior with no new compiler detection class.
- Open high-severity code-scanning alerts: none reviewed as new. No `threat-detection-suppress` annotations exist in workflow sources, so no suppression SLA action applies.
- Go tests could not be executed (the required Go 1.27.4 toolchain is unavailable); only specification and changelog text changed, and no implementation was modified.

### Mapping Audit (2026-11-13)

Reviewed commits from the last two days touching compiler, parser, bootstrap, and runtime security boundaries.

Findings and disposition:

- Firewall v0.29.12 checksum pin (#77231, #77082): already covered by the independently provisioned release-digest bootstrap controls mapped in security architecture §6.8 and the Section 2 bootstrap note; the checksum entry in `actions/setup/sh/release_integrity.sh` matches `DefaultFirewallVersion`. No rule change.
- Quote-adjacent HTML attribute sanitization (#77007) and the earlier temporary-file, symlink, and step-summary hardening (#76954, #76958, #76974): runtime content-sanitization and filesystem controls that the compiler does not detect in authored workflows. Existing CTR-017 coverage is unchanged. No new `CTR-*` rule.
- `status_changed` issue trigger acceptance (#77179): schema/trigger validation only; it grants no permission and introduces no new threat class.
- Open high-severity code-scanning alerts: none returned (one item was withheld by the secrecy policy). No `threat-detection-suppress` annotations exist in workflow sources, so no suppression SLA action applies.
- Go tests could not be executed in this environment (the required Go 1.27.4 toolchain could not be downloaded); no implementation or normative specification text changed, so no version bump was made.

### Mapping Audit (2026-11-12)

Reviewed commits from the last two days touching compiler, parser, and runtime security boundaries.

Findings and disposition:

- Credential-bearing wildcard projections (#76980): already implemented by `isCredentialReference` and `valueUsesCredentialReference` and covered by `TestCompileEnvCredentialReferences`. Added the explicit requirement and test mapping to CTR-010/017 (spec 1.0.101).
- Temporary-file, symlink, shell-data, and fallback-config log hardening (#76954, #76958, #76951, #76952, #76955, #76956, #76974): runtime and CLI hardening that the compiler does not detect in authored workflows. Existing CTR-017 summary-publication coverage already maps the step-summary change. No new `CTR-*` rule.
- Label-length compile-time rejection (#76941): input validation without a new threat class; no rule change.
- Open high-severity code-scanning alerts: none returned (one item was withheld by the secrecy policy). No `threat-detection-suppress` annotations exist in workflow sources, so no suppression SLA action applies.
- Go tests could not be executed in this environment (the required Go 1.27.4 toolchain could not be downloaded); no implementation changed.

### Mapping Audit (2026-11-04)

Rechecked the Section 2 implementation snapshot against the current compiler, validator, AST-lint, runtime-boundary, and test files. The mapping remains current; the Section 5.1.1 CTR-032 requirement to test destination API filtering and inspect persisted bodies is still an explicit open test obligation. No implementation behavior or compiler compatibility changed.

### Mapping Audit (2026-10-27)

#### Immutable PR Revision Isolation

Reviewed immutable PR checkout in [PR #72541](https://github.com/github/gh-aw/pull/72541), `actions/setup/js/checkout_pr_branch.cjs`, event evidence propagation in `aw_context.cjs`, their regression suites, and the `TestFormalRS05a_*` runtime bridge cases. Checkout fetches a validated immutable SHA from the current repository's origin and verifies actual `HEAD` before success or baseline export. Ordinary PR events retain their recorded revision across head movement or branch deletion; labels and reviews reject stale revision evidence, with reviews bound to `commit_id`. API-resolved paths recheck the head after fetch. Malformed PR dispatch context and unavailable required evidence fail explicitly.

Issue comments and unbound manual dispatch remain current-head execution, not historical revision approval. Comment timestamps surface newer PR activity without claiming that timestamps prove approval or rejecting the router's own status-comment update. Actor permission and same-repository bot restrictions remain independent. Tests cover invalid/missing context, API failure, stale event/review evidence, API/fetch races, mismatched actual commits, and real Git checkout after branch deletion and head movement. The bounded SMT model covers authorization only; solver execution was unavailable during this change's validation. No live dispatch or exploit testing was performed.

This maps a runtime control, not a compiler-detectable threat or a new `CTR-*` rule. CTR-008/028/030, generated lock-file schema, and permission grants remain unchanged. The earlier retained-ref audit below describes the superseded implementation, not the current revision-selection contract.

#### Privileged Custom-Code Diagnostics

Reviewed the bounded privileged custom-code diagnostics in [PR #72542](https://github.com/github/gh-aw/pull/72542). The default AST registry now warns on explicit checkout guard opt-outs, supported direct PR/dispatch/upstream source selection, recognized cross-run workspace extraction, and later modeled artifact execution in the same execution block. Section 7.4.2 records the implementation and regression evidence without reclassifying the warnings as strict rejection or runtime provenance enforcement.

The contracts preserve safe base checkouts, current-run downloads, dedicated-directory data-only consumers, and independent actor guards and template-injection protections. Compilation remains offline; existing action-pin metadata does not establish a complete vulnerable-version inventory. Arbitrary shell dataflow, action internals, and cross-job provenance remain unproven, and no live attack or workflow dispatch is claimed.

### Mapping Audit (2026-10-26)

Reviewed the same-repository bot checkout handling for `pull_request` and
`pull_request_target` `labeled` events in
`actions/setup/js/checkout_pr_branch.cjs`, its regression tests, RS-05a, and the
bounded checkout authorization model. Label events remain outside the trusted
branch-action allowlist and require collaborator write-or-higher permission.
The same-repository exception retains the exact Bot sender/runtime actor match
and positive runtime, PR-head, and PR-base repository ID equality checks for
its listed actions. This is a runtime trust clarification, not a
compiler-generated construct or a new `CTR-*` rule.

### Mapping Audit (2026-10-24)

Reviewed the admission-output gating split in [PR #71784](https://github.com/github/gh-aw/pull/71784), extracted from [PR #71711](https://github.com/github/gh-aw/pull/71711) as a partial response to #71710. The compiler now gates admission environment bindings on effective opt-in, propagates enablement into evals and threat-detection execution, and conditionally emits conclusion usage/session admission metadata. Independent environment bindings remain intact.

`TestAdmissionOptIn`, `TestAdmissionComponentBudgetOutputs`, `TestAdmissionSessionOutputs`, `TestAdmissionComponentExecutionWiring`, and `TestUsageActivityGenerationIncludesJobResults` cover the generated bindings. `TestAdmissionOutputGatingCompilesWithLint` compiles workflows with and without detection/evals jobs across both opt-in and dry-run states, requires zero warnings, and checks the emitted output references. Dry-run retains admission jobs, forwarded outputs, and conclusion metadata while omitting admission bindings from component execution; the shared `admissionBudgetOutputsEnabled` helper centralizes only the execution-budget gate. This fixes generated expression consistency without disabling lint or enabling admission unnecessarily. It does not add a threat identifier, checkout lint exception, repository-memory change, or runtime authentication change, and does not claim live admission-service or budget-enforcement evidence.

### Mapping Audit (2026-10-22)

Reviewed the shared PR checkout change in
[`PR #71210`](https://github.com/github/gh-aw/pull/71210),
`actions/setup/js/checkout_pr_branch.cjs`, its regression suite, and Security
Architecture Specification RS-05a. The same-repository `pull_request` fast path
now fetches `+refs/pull/<number>/head:refs/remotes/origin/pr-head` and resets the
local source-named branch from that fetched ref, matching the existing
fork/other-event path. A deleted source branch no longer prevents checkout of
the retained PR head; stale local branches and event SHAs cannot select the
baseline. This is runtime ref isolation, not a new compiler-detectable threat.

The real-Git regressions in `actions/setup/js/checkout_pr_branch.test.cjs`
first reproduce the missing-source-branch fetch failure, then verify exact PR
content, local branch, fetched ref, actual checked-out baseline, and unchanged
shallow/full-clone status for open and closed payloads. They also verify that
the deleted remote branch is not recreated. These isolated local tests do not
prove GitHub's ref-retention policy, live API behavior, or atomicity between
PR-state checks and later effects.

Existing missing-retained-ref and error regressions preserve the distinction
between live-state-confirmed lifecycle invalidation and authentication,
permission, network, or unknown failures. Failed checkout still stops the
agent rather than continuing on base content. Successful retained-head
checkout does not bypass the safe-output manager's live-state checks;
intentional closed-event workflows remain supported. Actor trust, CTR-008
trusted checkout policy, CTR-028/030 configuration provenance, permissions,
conformance test identifiers, and generated lock formats are unchanged.

### Mapping Audit (2026-10-19)

Reviewed staged skill registration in `actions/setup/js/copilot_sdk_session.cjs`,
the permission handler in `copilot_sdk_permissions.cjs`, the mocked session and
driver regressions, SDK driver §3.5/§4.5, and Copilot Opt's recovery guidance.

The driver registers the explicit staged root without ambient discovery in
normal and bare sessions. Absent roots remain empty; files, symlinks, and dangling
symlinks fail before SDK session creation. This is a root-type check, not
recursive entry validation or proof of staged instruction provenance. CTR-028
and CTR-030 continue to govern the compiler-generated provenance controls.

The permission handler rejects shell chains containing unauthorized segments
unless the full command is explicitly allowed. Its rejection callback, not
generic tool errors such as a missing skill, increments the denial budget.
Copilot Opt retains its three-denial threshold and reads staged phase files
directly; prompt guidance does not broaden permissions or bypass enforcement.
CTR-023 still concerns compiler-side engine capability, not a promise that
agent-generated commands will be permitted.

Evidence is in `actions/setup/js/copilot_sdk_session.test.cjs` (staging in
normal/bare sessions, ambient exclusion, and invalid roots) and
`actions/setup/js/copilot_sdk_driver.test.cjs` (permission matching and denial
guard termination). These mocked regressions do not establish native SDK skill
discovery, filesystem integrity, or live workflow recovery. No new `CTR-*` rule,
conformance test ID, permission, suppression, or lock-file schema is introduced.

### Mapping Audit (2026-10-16)

Reviewed the same-repository bot checkout exception for `pull_request` and
`pull_request_target` `ready_for_review` and `reopened` events in
`actions/setup/js/checkout_pr_branch.cjs`, the regression tests, RS-05a, and the
bounded checkout authorization model.

The bot exception still requires a Bot sender whose login exactly matches the
runtime actor and positive runtime, PR-head, and PR-base repository IDs that all
match. Forks, unsupported actions, inconsistent provenance, and non-bot actors
retain the collaborator permission floor. This is a runtime trust clarification,
not a compiler-generated construct or a new `CTR-*` rule.

### Mapping Audit (2026-10-14)

Reviewed `transport_integrity.cjs`, both PR handlers, publication retry callbacks,
and the transport regression tests. Captured validation bytes are consumed
through private snapshots; nonregular files fail promptly, integrity errors
remain permanent, and only registered local Git cleanup may proceed after failure.
Full byte checks remain mandatory at trust boundaries, without full artifact
scans around unrelated local commands. Filesystem causes and safe diagnostics
remain available without publishing artifact contents.

The controls are runtime obligations in Safe Outputs PTI-001–007, with bounded
state-machine evidence in `workflow-security/SafeOutputTransport.tla`. They
complement artifact provenance, detection, authorization, and CTR-005 routing
rather than adding a compiler-detectable construct or a new `CTR-*` rule.

### Mapping Audit (2026-10-12)

Reviewed the allow-listed GitHub App checkout exception for `pull_request_review`
in `actions/setup/js/checkout_pr_branch.cjs`, together with its regression tests,
RS-05a requirements and validation mapping, and the comment/review checkout TLA+
model.

Findings and disposition:

- The review exception requires a Bot sender whose login exactly matches the
  review author and canonically matches the runtime actor, an explicit `on.bots`
  allow-list entry, and a positive runtime repository ID equal to the API-verified
  PR head and base repository IDs.
- Fork PRs, unlisted bots, identity mismatches, missing repository provenance,
  and other actors retain the collaborator-permission floor.
- The compiler emits no generated-workflow construct for this runtime trust
  decision. No `CTR-*` rule is warranted; RS-05a and its formal model specify
  the authorization boundary.

### Mapping Audit (2026-10-09)

Reviewed the allow-listed GitHub App checkout exception for `issue_comment` and `pull_request_review_comment` in `actions/setup/js/checkout_pr_branch.cjs`, together with its regression tests and RS-05a validation evidence.

Findings and disposition:

- The exception requires a Bot sender whose login exactly matches the comment author and canonically matches the runtime actor, an explicit `on.bots` allow-list entry, and a positive runtime repository ID equal to the API-verified PR head and base repository IDs.
- Fork PRs, unlisted bots, identity mismatches, missing repository provenance, and other actors retain the collaborator-permission floor. App slug and `[bot]` identities are treated as equivalent only for comparison with the runtime actor.
- No compiler-generated construct or active CTR rule changed. This is a runtime checkout authorization control governed by Security Architecture Specification RS-05a; no new `CTR-*` rule is warranted.

### Historical Mapping Audit Summary (through 2026-09-23)

Detailed entries older than 30 days are summarized here. These audits found no new compiler threat class or requirement for a new `CTR-*` rule. They classified external scanner findings as false positives, stale results, or outside the compiler's conformance scope; documented runtime-only checkout controls in the relevant safe-output and checkout specifications; and found no active suppression annotations requiring an SLA response.
