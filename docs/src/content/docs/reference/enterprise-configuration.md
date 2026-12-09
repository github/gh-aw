---
title: Enterprise Configuration
description: Deployment and runner applicability for GitHub Agentic Workflows, including GHEC, GHES, ARC/DinD, component prerequisites, and support boundaries.
sidebar:
  order: 51
---

# Enterprise Configuration

Use this page to assess deployment and runner applicability and to configure GitHub Enterprise Server (GHES) and GitHub Enterprise Cloud (GHEC) compatibility.

> [!IMPORTANT]
> **Component compatibility is not end-to-end product support.** GHES routing, artifact compatibility mode, and ARC/DinD execution do not establish official GitHub Agentic Workflows availability on GHES or certify a server release or ARC chart. Combinations without an explicit owner-confirmed commitment remain **unconfirmed**.

## Deployment and runner applicability

Choose deployment and runner topology independently. GHEC on `github.com`, GHEC with data residency (`*.ghe.com`), and GHES are distinct deployments. ARC describes runner infrastructure, not a deployment or AI engine.

| GitHub deployment | Implemented compatibility | Evidence and product boundary |
| --- | --- | --- |
| `github.com`, including GHEC organizations | Default GitHub and Copilot endpoints | [Published product requirements](https://docs.github.com/en/copilot/concepts/agent-capabilities/agent-powered-workflows-and-operations/about-github-agentic-workflows#requirements), quickstart, and hosted Linux CI. No promise for every engine, feature, or runner. |
| GHEC with data residency (`*.ghe.com`) | Tenant-specific endpoint routing and host/domain configuration | Endpoint tests and [tenant troubleshooting](/gh-aw/troubleshooting/debug-ghe/), not a live tenant matrix. End-to-end availability is **unconfirmed**. |
| GHES (custom hostname) | CLI host configuration, artifact/cache compatibility mode, endpoint routing | Compiler and endpoint tests, not a live GHES release matrix. End-to-end availability and a minimum GHES release are **unconfirmed**. |

| Runner topology | Component prerequisites | Evidence and limitations |
| --- | --- | --- |
| GitHub-hosted Linux | Docker/Compose and compatible Linux tooling | Hosted gh-aw and AWF CI, not tenant or GHES validation. GitHub-hosted runners are not available for GHES. |
| Self-hosted Linux, shared runner/daemon filesystem | Docker access; daemon-visible workspace, tool, and output paths | Configuration path exists. Hosted CI does not certify custom images, persistent state, or security policies. |
| Self-hosted ARC/DinD, split filesystems | Privileged DinD sidecar, shared work volume, accessible Docker socket, `DOCKER_HOST`, sysroot staging | Implemented split-filesystem path. AWF live split-DinD checks are **not Kubernetes ARC** validation. ARC chart combinations remain **unconfirmed**; no minimum chart version is established. |

For official runner availability, see [GitHub-hosted runners](https://docs.github.com/en/actions/concepts/runners/github-hosted-runners). For firewall applicability, see [AWF environment and runner applicability](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#environment-and-runner-applicability), [enterprise routing](https://github.com/github/gh-aw-firewall/blob/main/docs/enterprise-configuration.md), and [ARC/DinD configuration](https://github.com/github/gh-aw-firewall/blob/main/docs/arc-dind.md).

### End-to-end availability and owner confirmation

An end-to-end statement must cover the **gh-aw compiler, selected engine and provider, MCP gateway and servers, AWF, Actions runner, and dependent GitHub services** (workflow syntax, tokens and permissions, artifacts, caches, APIs, and enabled Copilot services). A passing compiler test or accepted AWF schema establishes none of the others' availability.

GitHub's [published GHEC requirements](https://docs.github.com/en/enterprise-cloud@latest/copilot/concepts/agent-capabilities/agent-powered-workflows-and-operations/about-github-agentic-workflows#requirements) cover Actions, an AI-engine account, and an authenticated CLI. They do not certify GHES or ARC component versions. Configuration examples and engine choice do not establish support. See [engine contracts](/gh-aw/reference/engines/) and [authentication](/gh-aw/reference/auth/) for provider requirements.

The [tracking issue](https://github.com/github/gh-aw/issues/75716) records this gap. The [AWF owner request](https://github.com/github/gh-aw-firewall/issues/11245#issuecomment-6710853719) covers firewall applicability, not gh-aw product support.

### Component versions and validation evidence

When validating, record compiler, engine, provider, and model versions; MCP gateway and server image digests; AWF, runner, Docker, and Compose versions; the GitHub release; and, for ARC, chart and Kubernetes details. The `.lock.yml` records compiled pins; upgrading the CLI alone does not update compiled workflows.

| Component or feature | Prerequisite and scope | Evidence |
| --- | --- | --- |
| GHES artifact actions | Compatibility mode selects `upload-artifact@v3.2.2` and `download-artifact@v3.1.0`. Their Node.js 24 runtime requires Actions Runner `2.327.1+`, an action-runtime requirement rather than a GHES floor. | [Pin selection](https://github.com/github/gh-aw/blob/main/pkg/actionpins/resolve.go), [generated artifact tests](https://github.com/github/gh-aw/blob/main/pkg/workflow/ghes_artifact_pins_integration_test.go) (YAML generation only; they do not run on a GHES appliance), and the [upload](https://github.com/actions/upload-artifact/tree/v3.2.2) and [download](https://github.com/actions/download-artifact/tree/v3.1.0) requirements. |
| GHES cache syntax | Compatibility mode omits compiler-generated `cache-mode`. The server must still support the remaining Actions syntax and cache actions. | [Cache-mode compiler tests](https://github.com/github/gh-aw/blob/main/pkg/workflow/jobs_cache_mode_test.go) and the announcement below. |
| ARC/DinD fixes | Historical floors are gh-aw `v0.82.8` and AWF `v0.27.22`. The compiler startup gate requires AWF `v0.27.20+` for sysroot and chroot mount fixes. Neither certifies newer releases or an ARC/GHES combination. | [ARC required versions](/gh-aw/reference/arc-dind-copilot-agent/#7-required-versions) and [compiler validation](https://github.com/github/gh-aw/blob/main/pkg/workflow/runner_topology_validation.go). |
| AWF and MCP gateway pins | This revision defaults to AWF `v0.29.21` and MCP gateway `v0.5.15`. Match docs and schema to your lock file, including overrides. | [Compiler version constants](https://github.com/github/gh-aw/blob/main/pkg/constants/version_constants.go). |
| Docker and Compose | AWF documents Docker Engine `20.10+` and Compose `v2.0+` baselines, not an exact-version CI matrix. Docker must be reachable by the runner and gateway. | [AWF version prerequisites](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#version-specific-prerequisites-and-optional-runtimes). |
| Copilot engine | Requires applicable licensing, policy authorization, inference credentials, and connectivity to the deployment's Copilot endpoint. Runner-registration credentials do not authorize inference. | [Copilot authentication](/gh-aw/reference/auth/#copilot_github_token) and [GHES prerequisites](/gh-aw/troubleshooting/common-issues/#copilot-engine-prerequisites-on-ghes). |
| Optional runtimes | Cloud Hypervisor is preview, limited to GitHub-hosted Ubuntu x86_64 KVM runners (not self-hosted or ARC). NVX is preview, requires AWF `v0.28.49+`, explicit provisioning and attestation, Linux x86_64 KVM, and rejects ARC/DinD. | [Runtime restrictions](/gh-aw/reference/agent-runtimes/) and [AWF optional runtimes](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#version-specific-prerequisites-and-optional-runtimes). |

AWF's [CI matrix](https://github.com/github/gh-aw-firewall/blob/main/docs/compatibility.md#ci-test-matrix) separates hosted Linux checks from the [live split-DinD harness](https://github.com/github/gh-aw-firewall/blob/main/.github/workflows/test-docker-harness-observation.yml). These are configured checks, not proof that every run passed.

### ARC filesystem and AWF configuration scope

With `runner.topology: arc-dind`, compilation enables sysroot staging, and runtime probes a `tcp://` `DOCKER_HOST`. The runner and daemon must share the work root at compatible absolute paths, and workspace, tool cache, home and output state, and mounts must be daemon-visible. The runner's private `/usr`, `/lib`, `/bin`, and `/sbin` need sysroot staging. Rootless installation does not remove the DinD sidecar's `privileged: true` requirement. See the [ARC walkthrough](/gh-aw/reference/arc-dind-copilot-agent/) and the [self-hosted host isolation checklist](/gh-aw/reference/self-hosted-runners/#host-isolation-checklist).

The pinned AWF [published schema](https://github.com/github/gh-aw-firewall/blob/v0.29.7/docs/awf-config.schema.json) and [source schema](https://github.com/github/gh-aw-firewall/blob/v0.29.7/src/awf-config-schema.json) describe standalone AWF JSON, not gh-aw frontmatter. Applicability notices merged after `v0.29.7`, so AWF `main` links give current scope guidance.

| Standalone AWF field | Meaning at the pinned release |
| --- | --- |
| `runner.topology` | `standard` or `arc-dind`. ARC enables sysroot staging and tool-cache warnings only. |
| `runner.sysrootImage` | Optional ARC sysroot image override. Defaults to the release-tagged `build-tools` image in a named volume. |
| `container.dockerHost` | Docker daemon URI. Defaults to `DOCKER_HOST`. |
| `container.dockerHostPathPrefix` | Bind-source path translation. Intentionally omitted by gh-aw's shared-work ARC path. |
| `network.isolation` | Docker-network egress isolation without host sudo or `NET_ADMIN`. Experimental in the pinned schema. |

gh-aw derives topology, isolation, and Docker-endpoint arguments from frontmatter and environment. It intentionally omits path-prefix translation in its [ARC config builder](https://github.com/github/gh-aw/blob/main/pkg/workflow/awf_config_build.go). Standalone AWF users must configure daemon-visible paths, staging, endpoint, and isolation as described in [AWF ARC/DinD configuration](https://github.com/github/gh-aw-firewall/blob/main/docs/arc-dind.md). Do not copy AWF JSON fields into frontmatter or infer product support from schema acceptance. AWF runtime options such as gVisor or Docker Sandboxes are not gh-aw frontmatter options.

For sponsorship, independent review, and evidence requirements, see [Human Review and Compliance Patterns](/gh-aw/reference/compliance-patterns/).

## GitHub Enterprise Server (GHES) Compatibility

### GHES Compatibility Mode

GHES releases that predate `@actions/artifact` v2.0.0 cannot use `actions/upload-artifact@v4+` or `actions/download-artifact@v4+`. Compiled workflows there fail with `GHESNotSupportedError`.

Compatibility mode (`aw.json` `ghes` or `gh aw compile --ghes`) targets releases that require the v3 artifact backend, emitting `upload-artifact@v3.2.2` and `download-artifact@v3.1.0`. GitHub.com compilation keeps the latest artifact actions.

It also omits compiler-generated workflow and job `cache-mode` fields, including dry-run fields. The [GitHub announcement](https://github.blog/changelog/2026-09-10-control-github-actions-cache-access-with-cache-mode/) establishes availability on GitHub.com only. Enable compatibility mode when the server lacks this syntax, then recompile. It is a combined GHES switch, not a cache-only option or automatic version negotiation.

> [!WARNING]
> Omitting `cache-mode` removes the scoped-token cache restriction. Detection-enabled cache-memory restores, publisher event and validation gates, and event-conditioned dependency-cache actions remain. Dry-run still uses restore-only cache actions and omits the cache-memory publisher, but cannot constrain arbitrary cache writers through the scoped token on unsupported servers. See [cache access boundaries](/gh-aw/reference/cache-memory/#cache-access-boundaries).

The earlier “GHES 3.21.x and earlier / Actions Runner 2.327.1+” guidance covers only the v3 artifact backend and the Node.js 24 runner requirement. The `3.21.x` boundary has no versioned product commitment, and [artifact-action GHES guidance](https://github.com/actions/upload-artifact#ghes-support) says v4+ is unsupported on GHES. Keep compatibility mode enabled unless your server's Actions documentation confirms support for that backend and `cache-mode` syntax.

#### Enable via `aw.json` (recommended)

Set `ghes: true` in `.github/workflows/aw.json` to apply compatibility to every workflow in the repository:

```json
{
  "ghes": true
}
```

#### Auto-detection with `gh aw init`

Running `gh aw init` outside CI in a GHES repository writes `ghes: true` to `aw.json` automatically. CI skips this step, so set `"ghes": true` in `.github/workflows/aw.json` manually, or run `init` from a developer checkout.

#### Enable via CLI flag

Pass `--ghes` to `gh aw compile` for a one-off compilation:

```bash
gh aw compile --ghes my-workflow.md
```

> [!NOTE]
> `--ghes` applies only to the current compilation. Use `aw.json` for repository-wide compatibility. See [auto-detection with `gh aw init`](#auto-detection-with-gh-aw-init) for the CI limitation.

## GitHub Enterprise Server CLI Setup

For `gh` CLI host authentication, `GH_HOST` setup, and org or enterprise `update` and `upgrade` rollouts, see [GitHub Enterprise Server Support](/gh-aw/setup/cli/#github-enterprise-server-support) and [Organization and enterprise rollouts](/gh-aw/setup/cli/#organization-and-enterprise-rollouts).

Compilation resolves action tags to SHAs on github.com without sending enterprise credentials there. To avoid the 60-requests-per-hour anonymous limit, set `GH_AW_GITHUB_COM_TOKEN` or run `gh auth login --hostname github.com`. See [GHE.com and GHES credentials](/gh-aw/reference/workflow-linters/#github-enterprise-cloud-with-data-residency-and-github-enterprise-server).

## Centralized Activation Admission

Admission code is omitted by default. Set `"admission": true` in `.github/workflows/aw.json` and recompile to add the `activation` check and `conclusion` callback repository-wide, without changing job permissions. An explicit repository setting overrides `on.admission` in frontmatter.

Configure an OIDC-authenticated authority with organization or repository Actions variables: `GH_AW_DEFAULT_ADMISSION_URL`, `GH_AW_DEFAULT_ADMISSION_AUDIENCE`, and `GH_AW_DEFAULT_ADMISSION_ON_OUTAGE`. An empty endpoint skips both steps at runtime but not their jobs, and does not remove `id-token: write`. Activation hooks and other conclusion steps share that job-wide permission; the agent does not acquire it. Provision organization variables in each enrolled organization, and configure the authority's issuer, accepted claims, and trusted workflow identities.

Approved admission supersedes daily-AIC validation and supplies the primary and optional component allowances for runtime credit limits. Omitted optional allowances keep their configured limits. Disabled admission and ignored outages keep daily validation and existing component limits. The default outage policy is `ignore`; select and protect `block` when availability must not bypass admission. Variables are cooperative defaults, not mandatory policy. Reusable workflow callers must grant `id-token: write` to the caller job. See [enterprise environment controls](/gh-aw/reference/compiler-enterprise-environment-controls/) and the [admission service specification](/gh-aw/specs/admission-service-specification/).

After artifact upload and any retry, the `conclusion` callback uses a fresh OIDC token to post bounded compact metadata and artifact IDs to `/api/conclusion` on the authority's origin. The compact profile excludes conversation and tool content, is bounded to 128 records and 16 KiB of JSONL, and caps the request at 64 KiB. The authority can resolve the full session through authenticated, invocation-verified artifact reads. Failed uploads do not suppress compact delivery, but the request carries no IDs if neither upload produced one. Delivery failures warn without changing workflow results, even under outage policy `block`. The authority owns secure, deduplicated processing and retention.

## OIDC Token Broker

> [!WARNING]
> Token broker authentication is experimental and may change without deprecation. Compiling a workflow that enables a broker capability emits a warning.

> [!WARNING]
> Brokered Copilot inference is supported only in threat-detection and evals jobs. Main-agent inference remains blocked pending a renewable AWF credential provider. Task-only adoption does not change inference authentication.

Administrators can distribute a broker endpoint through an organization Actions secret named `GH_AW_TOKEN_BROKER_URL`, limited to enrolled repositories. A repository secret with the same name takes precedence. Actions variables are not used, so migrate any existing variable value to the secret before recompiling.

Workflows must explicitly opt in:

```aw
token-broker:
  copilot-task: true
```

The compiler emits a runtime reference to the secret, not the endpoint value, so the secret alone does not enable the feature. Endpoint changes require no recompilation.

The broker contract authorizes `copilot-request` (inference) and `copilot-task` (task creation and issue assignment) independently. Each exchange identifies the inference provider ID (currently `github`). Do not combine `copilot-request` with `permissions.copilot-requests: write`. The broker validates GitHub's signature, issuer, expiration, audience (the broker URL), repository, workflow identity, and run claims against its enrollment policy. Broker-enabled consumer jobs run an unconditional post-step that requests invalidation for the verified job identity. Restrict runner egress and protect the configuration that selects this destination.

Broker-enabled jobs require `id-token: write`, and reusable workflow callers must grant it to the caller job. The runner must reach the GitHub OIDC endpoint and the broker over HTTPS. Broker failures, including a missing endpoint, must not fall back to a PAT, GitHub App token, or `GITHUB_TOKEN`. Unrelated GitHub operations keep their existing authentication.

GitHub API consumers can instead set `tools.github.token-broker: true` or `safe-outputs.token-broker: true` in place of `github-app` or `github-token`. These exchange the separate `github-app` capability without distributing App signing credentials. The deployment authorizes installations, repositories, and permissions from verified job identity and enrolled policy; requests supply no scopes or installation selector. Each job acquires its own credentials, and static consumers do not renew them, so credential lifetime must cover the operation.

Rollout hardening:

- **Runners.** Use GitHub-hosted runners, or self-hosted runners that start clean for each job. A persistent runner can keep code from an earlier job, including the agent job, that can steal a later job's credentials. The compiler warns on self-hosted runners, and the broker should deny unenrolled runners.
- **Reusable workflows.** Approve both the calling and reusable workflow, and scope credentials to the caller's repository. Approving only the reusable workflow lets any caller receive credentials.
- **Bot-authored pull requests.** Unlike `GITHUB_TOKEN`, App installation tokens trigger workflows, so a pull request opened with a brokered safe-output credential runs repository CI on agent-proposed code. Require approval before workflows run on bot-authored pull requests, and protect target branches. The broker denies pull-request-run exchanges by default, but that does not protect other repository secrets.
- **Cleanup.** Revoke credentials when the broker sees a job complete, because cleanup does not run if the runner is lost.

See [Token Broker](/gh-aw/experimental/token-broker/) for an illustrated overview and the [Token Broker Specification](/gh-aw/specs/token-broker-specification/) for the server contract, identity validation, authorization, expiration, and conformance requirements. Admission is independent, and its outage policy does not apply to credential exchange.

## Copilot Engine on GHES

For Copilot-specific prerequisites, licensing requirements, and firewall configuration on GHES, see [Copilot Engine Prerequisites on GHES](/gh-aw/troubleshooting/common-issues/#copilot-engine-prerequisites-on-ghes).
