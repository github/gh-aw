---
title: Split compilation and deployment
description: Caller format, compatibility and deployment protocol for shared agentic workflows
---

# Split compilation and deployment

**Version**: 1.0.0

**Status**: Draft

**Editors**: GitHub Next (GitHub, Inc.)

The keywords MUST, MUST NOT and SHOULD have the meanings in [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119).
This specification defines split format 1, independently of the lock schema and gh-aw release.

## 1. Ownership and compilation

Workflows with `split: true` frontmatter MUST resolve the source Markdown and
its transitive imports in the central checkout, force `inlined-imports: true`
before prompt assembly, and emit `.github/workflows/NAME.lock.yml`. Maintainers MUST publish
this reusable workflow before deploying its callers. They SHOULD review source
and central lock changes in the same PR and enforce split compilation in CI.
No central event other than `workflow_call` may start the implementation.
Recompilation MUST preserve split mode while `split: true` remains in the
frontmatter. Setting it to `false` MUST restore ordinary compilation.

The compiler MUST build the ordinary event-aware job graph, including access,
activation context, sandbox, firewall, prompts, engines, tools, MCP configuration,
threat detection, safe outputs, dependencies, telemetry and conclusion. These
MUST stay central. Checkout of code under analysis MUST retain consumer context.
The caller MUST NOT contain Markdown, implementation jobs, scripts or the
central manifest. It MUST consist of trigger configuration, scheduling, explicit
grants and forwarding, metadata, and one call to the published lock.

Version 1 requires portable jobs. Local actions, runtime source imports,
repository-only imports, external agent files, MCP scripts, local MCP commands or host mounts, nested workflow
calls, work queues, separate command routers, adaptive routing,
dispatch-based continuations, GitHub Enterprise Server compatibility mode,
dynamic secret selection, dynamic network inputs, trial mode and full Markdown
stale checks MUST be rejected rather than resolved in the consumer. Runtime
scripts supplied by setup MUST come from the referenced runtime, not a local
`./actions` path. Embedded scripts operate on consumer data. The signature gate
replaces the absent consumer Markdown freshness check, not actor authorization,
admission, version checks or fork protections.

The compiler MUST retain skills, Copilot SDK execution and custom jobs in the
callee. It MUST warn when local skills or SDK agent staging depend on the
caller's checkout. Custom jobs MUST pass the same contract gate and permission
checks as generated jobs.

The compiler MUST retain supported custom steps in their central jobs,
including activation steps, built-in job hooks and their outputs. It MUST
warn that steps can run outside the sandbox with the caller's job credentials
and checkout. Ordinary step validation and the prohibition on local actions
still apply.

## 2. Partition and interface

The compiler MUST lower `on` using normal trigger compilation, including
filters, slash-command event expansion and compiler-managed dispatch inputs.
For `slash_command` with `strategy: centralized`, split compilation MUST
resolve native comment events and validate their conflicts instead of
depending on a separate command router.
It MUST preserve the compiled workflow `name`, event definitions, workflow
`concurrency` and `run-name` in the caller. Job concurrency, event-specific conditions,
slash-command matching and authorization MUST remain on the original jobs.
The caller MUST use the original GitHub event; a synthetic dispatch MUST NOT
replace it. `--split-events` selects a nonempty subset by **compiled** event
name. Omitting it selects all. Unknown events MUST fail. Fuzzy schedules MUST
use the ordinary scatter function with seed `owner/repo/.github/workflows/NAME.md`
for the target, preserving explicit crons and sequence order.

The callee MUST declare required string inputs `split_signature` and
`split_format_version`. Dispatch inputs MUST be forwarded by name from
`inputs`, preserving boolean, number and string types; choice and environment
selectors yield strings. Typed, required or nonempty-default manual inputs
MUST use dispatch-only triggers in v1 to avoid coercion on other events.
Deployment MUST verify that the published dispatch metadata produces the
declared call input types, required flags and defaults.
Split compilation MUST reject an existing `workflow_call` trigger, even alongside
other events. The compiler owns the entire reusable interface and MUST NOT
merge or replace an authored one. Collisions with protocol names MUST fail. The caller consumes no
outputs in v1. A protocol consuming outputs MUST bind their names and semantics
in a future contract.

Top-level permissions MUST be empty. The call job MUST request the maximum
effective level per `GITHUB_TOKEN` scope across jobs (`write` > `read` > absent),
excluding App-only scopes. Jobs MUST retain their own narrower grants. Secret
declarations MUST include statically referenced secrets as optional. The caller MUST pass
each by the same name, never `inherit` or the automatic `GITHUB_TOKEN`.
The runtime MUST NOT reuse deployment credentials, combine read/write tokens,
or elevate caller grants.

## 3. Metadata and canonical signature

Both files MUST start with `# gh-aw-metadata: ` and one JSON object using
`schema_version: "v4"`. `compiler_version` describes **that file's** compiler.
The following additional fields define the split relationship:

| Field | Value |
| --- | --- |
| `compilation_mode` | `"split"` |
| `split_role` | `"caller"` or `"callee"` |
| `split_format_version` | integer `1` |
| `split_signature` | `sha256:` followed by 64 lowercase hex digits |
| `split_callee` (caller) | object with `repository`, `path` and exact `ref` strings |
| `source` (caller) | `repository/path@ref`, identical to `jobs.agentic.uses` |
| `split_events` (caller) | sorted selected event names |
| `split_triggers` (callee) | object with `on` and optional `name`, `concurrency` and `run-name` |
| `split_schedules` (callee) | aligned fuzzy cron strings, empty string for fixed cron; absent without schedules |

Implementations MUST hash the UTF-8 bytes of the following closed record
with SHA-256 and prepend `sha256:` to the lowercase hex digest. Use compact
Go `encoding/json.Marshal` serialization, no trailing newline or BOM, default
HTML escaping (including `&`, `<`, `>`), no Unicode normalization. Record
fields MUST occur in the order shown; dynamic map keys and name lists MUST
sort by ascending UTF-8 bytes. Empty maps are `{}`; empty name lists are `null`.
Input records are `type`, `required`, then `default` only for a non-null
default, preserving scalar type including false, zero and empty string. Secret
records contain `required` only. The protocol fixes identity forwarding, GitHub
event propagation and the empty caller output set. `events` is the **shared**
allowed set, not a target's selection; `dispatch` lists forwarded dispatch keys.

```json
{"call":{"inputs":{"split_format_version":{"type":"string","required":true},"split_signature":{"type":"string","required":true}},"secrets":{"BOT_TOKEN":{"required":false}}},"events":["push"],"dispatch":null,"permissions":{"contents":"read"},"protocol":"github-event/dispatch-by-name/secrets-by-name/no-outputs/v1"}
```

Digest: `sha256:f13ea68cf8d9b54694d6880dca9b66c83f08e6bed1605c14c0666a98248d2fc3`.
Comments, descriptions, prompts, compiler and runtime versions, timestamps,
internal jobs, action pins, target schedules, filters and references MUST NOT
enter the digest. Only their effects on the defined contract may affect it.

## 4. Compatibility and execution

Format and signature MUST match exactly. Incompatible changes to caller
generation, trigger interpretation, validation, metadata or the call protocol
MUST change the format version. A compiler release alone MUST NOT. Future
compatibility exceptions require a specification revision and conformance tests.

The first activation gate MUST have no token grants. It MUST compare both
identifiers byte-for-byte, check the event against the allowed set and fail
closed. Every other job, including `always()` jobs, MUST explicitly depend on
successful validation. A mismatch MUST report `SPLIT_CONTRACT_INCOMPATIBLE`,
expected and received identifiers, caller and callee, event and redeployment
instructions. GitHub itself rejects missing required arguments before any
callee job can produce a diagnostic. Empty or malformed delivered values MUST
fail in the gate. These identifiers are public and MUST NOT authenticate callers.
Deployment MUST verify the format-1 gate script and its execution controls,
not just the presence of the diagnostic message.

Run information and unified sessions MUST use execution evidence: caller ref,
`job.workflow_ref`, `job.workflow_sha`, contract identifiers, callee compiler
and runtime versions where available. Logs and audit MUST NOT reconstruct
missing historical values by dereferencing today's branch or tag.
Agent-written `aw_info.json` MUST NOT establish split provenance.

## 5. Deployment and upgrades

`gh aw deploy OWNER/REPO/.github/workflows/NAME.md` MUST resolve
the ref from the source's `@REF`, then `--split-ref`, then the current Git
branch, failing if none is available. Split deployment is selected by this
source form and requires a published lock compiled from frontmatter with
`split: true`. Deployment MUST use the same ref for
the caller's `uses:` and the published lock, verify its interface against metadata,
and render the selected plan per target. Branches, tags, release channels and
commit SHAs are permitted. Pins MUST NOT be silently replaced. A mutable ref
allows future implementations to use the granted secrets and permissions.
Operators SHOULD protect release branches, review and promote tested commits,
retain the previous SHA for rollback and use a parallel channel for breaking
changes until all consumers migrate.

Multiple source arguments MUST resolve to distinct caller paths. Deployment
MUST check every source before installing callers and group changed callers
in one PR per target, retaining a marker for each changed path. Deployment
SHOULD add the `agentic-workflows` label to new and verified compatible open
PRs missing it and warn if labeling fails. Repeated
`--repo` arguments and quoted `owner/pattern` selectors MUST deduplicate
targets by host and repository. A target failure MUST NOT prevent attempts
on remaining targets and MUST produce a nonzero batch exit status.

Deployment requires source read, target clone, workflow branch write and PR
access via `gh` (scoped installation token or PAT). This MUST NOT be treated
as Actions sharing authorization. Public targets require public sources;
internal targets admit public or authorized internal sources; private targets
also admit authorized private sources. Nonpublic sharing requires the applicable
owner or enterprise relationship and repository access settings. The CLI MUST
stop if it cannot determine source visibility or, for nonpublic sources,
the sharing level or target visibility. A `local_only` policy applies to
the callee and the actions it references. The CLI MUST reject known
denials and report unverified relationships and allowlists;
operators MUST verify outstanding policies before merging. Public reuse across
unrelated organizations remains subject to target policy.

Comparison MUST parse one YAML document per caller, ignore comments and
mapping order, and retain scalar contents, types, expressions and sequence
order. Compatibility and location MUST be checked separately. A valid match
MUST preserve existing bytes and skip PR creation. A missing caller, changed
selection, effective YAML, ref, signature, format or invalid metadata requires
installation or repair. A header-only compiler upgrade MUST NOT create a PR.
Deployment MUST reject a renamed gateway-dispatch caller whose path differs
from its admission binding. Replacing an existing lock that is not an
identifiable split caller requires `--force`. A local Markdown source
MUST NOT be overwritten even with `--force`.
Ordinary compile, purge, watch, update and upgrade MUST NOT treat a source-less
caller as an orphan or install central Markdown. Status SHOULD identify its
central dependency. Repository-level setup and pin maintenance MUST still
run in repositories containing only split callers.

Before creating a PR for a changed or missing caller, deployment MUST check
open same-repository PRs targeting the checked-out base branch. Generated PR
bodies MUST include `<!-- gh-aw-deploy-split: sha256:HEX -->`, where `HEX` is
the lowercase SHA-256 digest of the UTF-8 repository-relative caller lock path.
The marker locates candidates only. Deployment MUST compare the caller at each
matching PR's immutable head SHA using the same compatibility rules and skip
creation on a match (`compatible_open_pr`). Discovery or read errors MUST stop
deployment for that target rather than risk a duplicate.

Deployment MUST report per-target outcomes with caller and callee, including
`compatible`, `new_split_deployment`, `trigger_configuration_changed`,
`trigger_compilation_changed`, `split_reference_changed`, `split_signature_changed`,
`split_format_incompatible`, `invalid_split_metadata`, `invalid_caller_yaml`,
`reusable_workflow_inaccessible`, `compilation_failed` or `deployment_failed`.
Publication failures MUST stop rollout before installation. Target failures
MUST NOT create a successful outcome or undo other targets' PRs. Retrying a
merged rollout SHOULD be a no-op. For 100 identical targets the expected PR
counts are 100 initial, zero for each compatible central or comment change,
one for one target selection change, and 100 for a shared breaking change.

## 6. Conformance index for sections 3 and 4

This index maps the metadata/signature and compatibility/gate requirements to
the focused evidence in
[`split_contract_test.go`](../pkg/workflow/split_contract_test.go) and
[`caller-v1.golden`](../pkg/workflow/testdata/split/caller-v1.golden).
“Gap” means these artifacts do not directly establish the full requirement;
the listed test or fixture should not be read as evidence for that behavior.

| Requirement | Test or fixture evidence | Gap |
| --- | --- | --- |
| §3: Both files have the v4 metadata header and compiler version; caller and callee carry the required role-specific split metadata. | `TestSplitGolden` compares generated caller output with the fixture; its header contains caller metadata and the caller body includes the reusable-workflow call and forwarded inputs. | The supplied golden is caller-only. Callee metadata, general metadata validation, and all required field/type combinations are not independently covered here. |
| §3: The signature is SHA-256 over the closed canonical record with the specified JSON encoding, ordering, scalar types, and empty-value rules. | `TestSplitGolden` compares generated output to the fixed signature in the golden and rejects changed signed permissions. | No separate assertions cover every serialization rule, including key/list sorting, escaping, scalar edge cases, empty maps/lists, absent defaults, input/secret record projection, shared events, or dispatch keys. |
| §3: Descriptive and non-contract values MUST NOT affect the digest. | The golden contains a fixed caller signature. | No invariance tests establish that comments, descriptions, prompts, versions, timestamps, internal jobs, pins, schedules, filters, and references are excluded except where they change the contract. |
| §4: Format and signature compatibility is exact; incompatible semantics require a format change, while compiler-version-only changes remain compatible. | `TestSplitSemanticComparison` checks format/signature changes; `TestSplitGolden` compares callers generated with different compiler versions. | The tests do not establish that future compatibility exceptions require a specification revision and conformance tests. |
| §4: The activation gate is grant-free, validates identifiers and allowed events, fails closed, gates every job, emits the required mismatch diagnostic, rejects malformed values, and does not treat public identifiers as authentication. Deployment verifies the gate and execution controls. | `TestSplitGolden` checks the generated caller and rejects changes to selected gate dependencies, comparisons, failure exit, permissions, and execution controls. | The caller fixture does not establish every callee gate property. Direct cases for event allowlisting, malformed/empty delivery, all-job dependencies including `always()`, diagnostic contents, non-authentication, and deployment verification are not present in these artifacts. |
| §4: Run/session provenance uses execution evidence, does not reconstruct historical values from mutable refs, and does not trust agent-written `aw_info.json`. | None in the listed test or fixture. | The full provenance and audit requirements remain untested by these artifacts. |

See [reusing workflows](https://docs.github.com/actions/how-tos/reuse-automations/reuse-workflows)
and [reusable workflow limits and access](https://docs.github.com/actions/reference/workflows-and-actions/reusing-workflow-configurations).
