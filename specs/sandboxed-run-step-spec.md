---
title: Sandboxed Run Step Specification
description: Normative compilation, placement, isolation and threat model rules for run steps that execute inside the Agent Workflow Firewall (AWF)
sidebar:
  order: 1007
---

# Sandboxed Run Step Specification

**Version**: 0.1.2<br>
**Status**: Working Draft (Experimental feature)<br>
**Date**: 2026-12-06<br>
**Latest Version**: [specs/sandboxed-run-step-spec.md](sandboxed-run-step-spec.md)<br>
**Editors**: GitHub gh-aw Team

---

## Abstract

This specification defines *sandboxed run steps*, an "isolated run" mode for ordinary GitHub Actions `run:` steps in gh-aw workflows. A step that declares step-level `network:` or `sandbox:` is compiled into a GitHub Actions custom shell. The shell executes the step script inside the Agent Workflow Firewall (AWF) with its own domain allowlist, mounts and memory limit. The specification states the compiler's recognition, placement, validation and code-generation requirements. It also states the runtime contract the compiler relies on from AWF, a threat model with its mitigations and residual risks, a bounded TLA+ model, and compliance tests. AWF behavior is specified by the [AWF Configuration Specification][AWF-CONFIG] and related gh-aw-firewall documents. This document references those requirements and does not restate them.

## Status of This Document

This section describes the status of this document at the time of publication. This is a working draft for an **experimental** feature and may be updated, replaced or made obsolete at any time. The feature was introduced in [github/gh-aw#83551](https://github.com/github/gh-aw/pull/83551). Requirements are checked against the implementation at that pull request's head. Any requirements the implementation does not yet meet are listed in §12.4 as open threats.

This document is governed by the gh-aw repository. When this document and [AWF-CONFIG] disagree about AWF behavior, AWF-CONFIG is authoritative. When this document and the reference documentation in `docs/src/content/docs/reference/steps-jobs.md` disagree, this document is authoritative for conformance.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Terminology](#3-terminology)
4. [Step Model](#4-step-model)
5. [Placement Rules](#5-placement-rules)
6. [Network Policy](#6-network-policy)
7. [AWF Invocation](#7-awf-invocation)
8. [Environment and Credentials](#8-environment-and-credentials)
9. [Filesystem Model](#9-filesystem-model)
10. [AWF Installation Integrity](#10-awf-installation-integrity)
11. [Custom Jobs](#11-custom-jobs)
12. [Threat Model](#12-threat-model)
13. [Formal Model](#13-formal-model)
14. [Compliance Testing](#14-compliance-testing)
- [Appendix A: Examples](#appendix-a-examples)
- [Appendix B: Error Catalog](#appendix-b-error-catalog)
- [Appendix C: AWF Specification Review](#appendix-c-awf-specification-review)
- [References](#references)
- [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

Deterministic workflow steps (`pre-steps`, `steps`, `post-steps` and custom jobs) normally run on the runner host with unrestricted network egress. Steps that install dependencies or run untrusted build scripts can exfiltrate data or fetch unreviewed code. Sandboxed run steps let workflow authors apply the same egress and filesystem boundary the agent runs under to individual steps. They do not require a separate job.

### 1.2 Scope

In scope:

- Recognition and validation of step-level `network:` and `sandbox:` on `run:` steps.
- The workflow sections where sandboxed steps are supported, and the rejection rules everywhere else.
- The compiled step: AWF config generation, the custom shell, the staging directory, the environment allowlist and the AWF install.
- The threat model and residual risks of the feature.

Out of scope:

- AWF's internal enforcement (Squid, iptables, container hardening), specified by [AWF-CONFIG] and [AWF-SECURITY].
- The agent step's AWF invocation, specified by [SEC-ARCH] §6.
- `uses:` steps, which cannot be sandboxed (§4.3).

### 1.3 Design Goals

1. **Fail closed.** A step that asks for isolation MUST either run inside AWF or fail compilation. It MUST NOT silently run on the host.
2. **Single source of AWF semantics.** The compiler emits a conforming AWF configuration document ([AWF-CONFIG] §1). It MUST NOT re-implement firewall behavior in shell.
3. **No authority amplification.** A sandboxed step MUST NOT gain authority over the agent's AWF launch, the AWF binary, or another step's staged inputs.
4. **Least surprise.** Script, shell, working directory and step env behave as in an ordinary `run:` step, except where isolation requires a difference. Each such difference MUST be documented (§8.4).

### 1.4 Relationship to AWF Specifications

The compiler is a *tool generating AWF configurations* in the sense of [AWF-CONFIG] §9.4. It relies on these AWF requirements:

| AWF requirement | Used for |
| --- | --- |
| [AWF-CONFIG] §1 closed-world schema | Generated config contains only schema properties (§7.1) |
| [AWF-CONFIG] §2 processing model, §7 error reporting | Invalid config aborts with no partial execution (§7.3) |
| [AWF-CONFIG] §3 precedence | `--mount` replaces config mounts, so every mount is passed as a flag (§7.2) |
| [AWF-CONFIG] §5 CLI mapping | `network.allowDomains`, `network.blockDomains`, `container.mounts`, `container.memoryLimit`, `environment.envAll` |
| [AWF-CONFIG] §8.2 reserved, §8.3 excluded variables | AWF runtime environment, separate from the compiler's explicit step bindings (§8) |
| [AWF-SECURITY] host runtime IPC boundary | Private `/tmp`; live shares are not an IPC boundary (§12.5) |
| [AWF-ENV] `--home`, unmounted `RUNNER_TEMP` | Home isolation (§9.3) and loss of `GITHUB_ENV`/`GITHUB_OUTPUT` (§8.4) |
| [AWF-MOUNT], [AWF-FSC] | Default home-directory binds and credential masks (§9.3, §12) |

[AWF-SOURCES] lists the canonical locations of these documents. Implementations MUST review the referenced sections when changing the AWF version floor or the generated config.

---

## 2. Conformance

### 2.1 Conformance Classes

- **Conforming compiler.** A gh-aw compiler that satisfies every MUST in §4 to §11 for the compliance level it claims.
- **Conforming runtime.** An AWF implementation that conforms to [AWF-CONFIG] at or above the version floor in §10.3.
- **Conforming workflow.** A workflow whose sandboxed steps compile without error under a conforming compiler.

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "MAY" and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119].

### 2.3 Compliance Levels

| Level | Name | Requirements |
| --- | --- | --- |
| 1 | Basic | §4 Step model, §5 Placement (fail closed) |
| 2 | Standard | Level 1 plus §6 Network, §7 Invocation, §8 Environment, §9.1 and §9.2 Filesystem |
| 3 | Complete | Level 2 plus §9.3 Home isolation, §10 Installation integrity, §11 Custom jobs |

A compiler that emits sandboxed steps for production use MUST conform at Level 3.

---

## 3. Terminology

- **Sandboxed run step**: a step mapping that contains a `network` or `sandbox` key (§4.1).
- **Supported section**: a step list in which sandboxed run steps are compiled (§5.1).
- **Host step**: any step that runs directly on the runner, outside AWF.
- **Staging directory**: the host directory holding the copied step script, selected environment entries, and AWF config for one sandboxed step (§9.1).
- **Live share**: a host path that is bind-mounted read-write into the sandbox, so writes are visible to later host steps ([AWF-SECURITY]).
- **AWF install**: the AWF CLI binary and bundle installed on the runner by a compiler-generated step (§10).

---

## 4. Step Model

### 4.1 Recognition

**SRS-001**: A compiler MUST treat a step mapping as a sandboxed run step if and only if it contains the key `network` or the key `sandbox`, whatever the value.

**SRS-002**: A compiler MUST evaluate SRS-001 for steps nested in `parallel:` groups at any depth.

### 4.2 Fields

| Field | Type | Meaning |
| --- | --- | --- |
| `network.allowed` | string[] | Domains or ecosystem identifiers the step may reach |
| `network.blocked` | string[] | Domains or ecosystem identifiers to deny |
| `network.firewall.log-level` | string | AWF log level |
| `sandbox.mounts` | string[] | `host:container[:ro\|rw]` bind mounts |
| `sandbox.memory` | string | Container memory limit, such as `4g` |

**SRS-003**: A compiler MUST reject unknown keys under `network`, `network.firewall` and `sandbox`.

### 4.3 Step Validation

A compiler MUST reject a sandboxed run step when any of the following holds:

- **SRS-010**: the step has `uses:` instead of `run:`, or has no `run:` script.
- **SRS-011**: the step sets `background: true`.
- **SRS-012**: the step is inside a `parallel:` group (§9.1 isolates staging, but sequential execution is still REQUIRED so that steps can't observe each other's live staging).
- **SRS-013**: `shell` is `pwsh`, `powershell` or `cmd`. A custom shell template that is multi-line, lacks `{0}`, or is not a literal executable and optional unquoted arguments separated by spaces or tabs. Operators, redirections, quoting, expansions and expressions are not permitted in the template.
- **SRS-014**: `working-directory` contains an expression, quotes, `$`, a backtick or a backslash.
- **SRS-015**: any generated env value would contain a GitHub Actions expression (`${{`).
- **SRS-016**: the step's `env:` defines `GH_AW_AWF_CONFIG` or `GH_AW_AWF_RUN`.
- **SRS-017**: `sandbox.memory` does not match `^[0-9]+[bkmgBKMG]?$`.

**SRS-018**: Validation failures MUST be compile errors that name the section, the step index and the field (for example `steps[2]: network.allowed[0]`).

---

## 5. Placement Rules

### 5.1 Supported Sections

| Section | Job | Notes |
| --- | --- | --- |
| `pre-steps` | agent | Before checkout |
| `steps` | agent | After checkout, before the engine |
| `pre-agent-steps` | agent | Immediately before the engine |
| `post-steps` | agent | After the engine |
| `jobs.<custom>.pre-steps` | custom | §11 |
| `jobs.<custom>.steps` | custom | §11 |

### 5.2 Unsupported Sections (Fail Closed)

**SRS-020**: A compiler MUST reject a sandboxed run step in any step list other than those in §5.1. This includes:

- `on.steps` (pre-activation gating steps);
- `jobs.<custom>.setup-steps`, which run before the AWF install;
- built-in job overrides: `jobs.<builtin>.setup-steps`, `jobs.<builtin>.pre-steps` and `jobs.<builtin>.steps` for `pre-activation`, `activation`, `agent`, `detection`, `safe-outputs` and every other name in the compiler's known built-in job set;
- `safe-outputs.steps`, `safe-outputs.jobs.*.steps`, `safe-outputs.threat-detection.steps`, `safe-outputs.threat-detection.post-steps` and `secret-masking.steps`.

**SRS-021**: A compiler MUST NOT drop `network` or `sandbox` from a step and emit the remaining step. Removing the keys without compiling them into AWF turns an isolation request into unrestricted host execution.

**SRS-022**: SRS-020 MAY be enforced by the frontmatter schema or by the compiler. Either way, the error MUST name the section and SHOULD list the supported sections.

> **Note:** Before version 0.1.0 of this document, `on.steps` and built-in job overrides accepted `network:`/`sandbox:` and dropped them silently (threat **SRS-T5**, §12.4).

---

## 6. Network Policy

**SRS-030**: The compiler MUST resolve `network.allowed` with the same ecosystem and domain resolution as the top-level `network:` field, and emit the result as `network.allowDomains` ([AWF-CONFIG] §5).

**SRS-031**: When the step has `sandbox:` but no `network:`, the compiler MUST use the `defaults` ecosystem. A step MUST NOT inherit the workflow's top-level `network:`.

**SRS-032**: The compiler MUST reject the allow-all wildcard `*`, unknown ecosystem identifiers, invalid domain patterns, and domains containing shell-significant characters.

**SRS-033**: `network.blocked` MUST be emitted as `network.blockDomains`.

---

## 7. AWF Invocation

### 7.1 Configuration Document

**SRS-040**: For each sandboxed step the compiler MUST generate one conforming AWF configuration document ([AWF-CONFIG] §1). Its `$schema` MUST point to the configured AWF version, and it MUST contain:

- `network.allowDomains` (and `network.blockDomains` when non-empty);
- `container.imageTag` and `container.images`, resolved exactly as for the agent step;
- no `container.mounts`: mounts are passed as `--mount` flags (SRS-043);
- `container.memoryLimit` when `sandbox.memory` is set;
- `environment.envAll: false`; the compiler MUST NOT emit `environment.excludeEnv` for sandboxed steps (§8).

**SRS-041**: The compiler MUST pass the document to the runtime through the `GH_AW_AWF_CONFIG` step env. It MUST NOT interpolate the document into the shell template.

### 7.2 Custom Shell

**SRS-042**: The compiler MUST set the step's `shell:` to a fixed template that, in order:

1. registers an `EXIT` trap that removes the staging directory if it was created;
2. creates a private staging directory and an empty home directory in it (§9.1, §9.3);
3. copies the runner-provided script `{0}` and writes the selected environment entries (§8) into a private input subdirectory;
4. writes `GH_AW_AWF_CONFIG` to a config file outside that input directory;
5. runs AWF as `awf --config <file> --home <dir> --mount <staging>/input:/tmp/gh-aw-sandboxed-run:ro $GH_AW_AWF_MOUNTS -- "$GH_AW_AWF_RUN"`, with globbing disabled and a restricted host environment (§8.2).

AWF is not `exec`'d, so that the trap runs. Each command is chained with `&&`, so a failed command skips the launch.

**SRS-043**: Besides `--config`, the template MAY pass only `--home` and `--mount`. Neither `--home` nor the staging mount has a config-file equivalent that survives a CLI `--mount` ([AWF-CONFIG] §3, [AWF-ENV]). Because one `--mount` flag replaces all config mounts, every mount, including the validated user mounts, MUST be passed as a flag. User mounts MUST come from the step-level `GH_AW_AWF_MOUNTS` env, which the compiler always sets (empty when there are none), so that a job-level or `GITHUB_ENV` value cannot add mounts. The template MUST NOT pass `--allow-domains` or any other flag that overrides a config property.

**SRS-044**: `GH_AW_AWF_RUN` MUST load the selected environment entries, change to the step's working directory (default `$GITHUB_WORKSPACE`) and `exec` the inner shell on the staged script at `/tmp/gh-aw-sandboxed-run/step`. The default inner shell MUST be `bash -e {0}`, matching the runner default.

### 7.3 Failure Semantics

**SRS-045**: Because AWF aborts without partial execution on invalid config ([AWF-CONFIG] §2, §7), and the shell returns AWF's exit status, a step whose config is rejected or whose sandbox fails to start MUST fail. The script MUST NOT run on the host.

**SRS-046**: The step's exit status MUST be the script's exit status as reported by AWF.

---

## 8. Environment and Credentials

### 8.1 Forwarded Environment

**SRS-050**: The compiler MUST set `environment.envAll: false` and forward only `GITHUB_WORKSPACE` and non-null bindings explicitly declared in the sandboxed step's `env:`, subject to SRS-051. Workflow-level, job-level, runner-provided and earlier-step environment values MUST NOT be automatically forwarded. To use such a value, explicitly bind it in the step's `env:` through an available GitHub Actions context. AWF still supplies its own runtime environment, including container `PATH`, `HOME` and proxy settings.

### 8.2 Reserved Bindings and Host Environment

**SRS-051**: The compiler MUST reject step `env:` names that are not shell identifiers or are reserved for the launcher, host and container runtime, or firewall policy. Reserved bindings include AWF control variables, runtime temp paths, proxy and endpoint settings (including OTLP), shell startup controls, and Actions runtime and OIDC variables.

**SRS-052**: The launcher MUST start AWF with a minimal host environment containing only the paths needed to launch it. Ambient endpoint and proxy settings MUST NOT influence AWF's network policy. Selected step values MUST be staged as NUL-delimited `NAME=value` records in the private read-only input mount, not interpolated into shell source or exposed on AWF's command line.

### 8.3 Secrets

**SRS-053**: Secrets and other credential-bearing values MAY be forwarded through an explicit, non-reserved step `env:` binding. Inherited credentials MUST NOT be forwarded automatically. Egress is limited to the step's allowlist. Authors SHOULD NOT give a sandboxed step secrets that the allowlisted domains could receive.

### 8.4 Documented Differences From Host Steps

**SRS-054**: The reference documentation MUST state that:

- inherited runner, job and workflow variables are not automatically forwarded, and the script cannot write to the runner's `GITHUB_ENV`, `GITHUB_OUTPUT`, `GITHUB_PATH` or `GITHUB_STEP_SUMMARY` files because they are not mounted;
- tools installed on the host must be on the container `PATH` or in an allowlisted home tool directory;
- with an isolated home (§9.3), the runner's `~/.npm`, `~/.cache` and similar caches are not shared.

**SRS-055**: For each sandboxed step in the agent job whose runner shell is invoked, the compiler MUST record an `execution.result` event containing only the outcome, exit code and duration. It MUST NOT record the script, stdout/stderr, environment, AWF configuration, or credentials in this event. A skipped step has no event.

**SRS-056**: The metadata-only activity record MUST be included in the agent artifact and collected into the unified agent session. This record describes invocation outcomes only; it is not an AWF request or firewall audit log. Sandboxed steps in custom jobs are outside this collection.

---

## 9. Filesystem Model

### 9.1 Staging Directory

**SRS-060**: Each sandboxed step MUST stage its script, selected environment entries and config in a fresh directory created with `mktemp -d` under `umask 077`. The directory MUST be removed when the shell exits. It MUST NOT be created under a path that is mounted into any sandbox, such as `/tmp/gh-aw`, `$RUNNER_TEMP/gh-aw`, the workspace or the runner's `$HOME`, because a sandbox that lingers or runs concurrently could otherwise swap the files between staging and launch. A fixed, predictable path that the sandbox can write MUST NOT be used, because a previous sandboxed step or the agent could pre-plant a symlink or swap the script (threat **SRS-T3**). The reference implementation uses `$RUNNER_TEMP/gh-aw-sandboxed-run.XXXXXX`. AWF mounts only `$RUNNER_TEMP/gh-aw` from `RUNNER_TEMP` ([AWF-ENV]).

**SRS-061**: The staged input directory containing only the script (`step`) and selected environment entries (`env`) MUST be mounted into the sandbox read-only at `/tmp/gh-aw-sandboxed-run`. The config and host scratch directories MUST NOT be mounted as script inputs. No user mount may overlap `/tmp/gh-aw-sandboxed-run`.

### 9.2 User Mounts

**SRS-062**: A compiler MUST reject any non-empty `sandbox.mounts` list. Lexical validation cannot reliably rule out symlink, bind-mount or concurrent-change aliases of the host Docker socket. User-supplied bind mounts MUST remain unsupported until the sandbox runtime can prevent those aliases. This fail-closed restriction does not establish that AWF's implicit mounts cannot expose the Docker socket; that residual risk remains open (§12.4).

If user mounts are re-enabled, the compiler MUST additionally reject entries that are not `host:container[:ro|rw]`, use non-canonical or non-absolute paths or `/`, contain wildcards, expressions, quotes or whitespace, expose a Docker socket, or overlap `/tmp/gh-aw-sandboxed-run`.

**SRS-063**: Read-write user mounts are live shares (§12.5). The documentation SHOULD recommend `:ro` unless the step must produce output.

### 9.3 Home Isolation

AWF Compose bind-mounts allowlisted directories under the runner's `$HOME` read-write ([AWF-FSC]: `compose/default`, including `$HOME/.local/bin`, `$HOME/.cargo`, `$HOME/.config` and `$HOME/.cache`). On hosted runners `~/.local/bin` and `~/.cargo/bin` precede `/usr/bin` on the host `PATH`, and AWF itself resolves helpers such as `docker` through `PATH`.

**SRS-064**: Each sandboxed step MUST run AWF with `--home <dir>`, where `<dir>` is a fresh, empty directory owned by the runner user with mode `0700` ([AWF-ENV]). The reference implementation uses `home` in the per-step staging directory. Without it, a sandboxed step can plant an executable in a live home tool directory, and the agent's later AWF launch, which holds the engine secrets, runs it on the host (threat **SRS-T2**).

**SRS-065**: `--home` was introduced in AWF v0.29.15. A compiler MUST fail compilation when a workflow has sandboxed steps and its pinned AWF version is older.

**SRS-066**: `--home` is Compose-only. External microVM runtimes and ARC/DinD sysroot staging reject it ([AWF-ENV]). Sandboxed steps MUST use the Compose (Docker) runtime, whatever runtime the agent uses. A compiler MUST reject sandboxed steps on ARC/DinD runner topologies. Where AWF rejects `--home` at runtime, the step MUST fail (SRS-045). It MUST NOT be retried without home isolation.

**SRS-067**: `--home` protects later launches from sandboxed steps, but the agent's AWF still mounts the runner's home tool directories read-write. The agent can therefore plant an executable in `~/.local/bin`, such as `docker` or `awf` itself, that a later sandboxed step's host AWF launch could resolve through an inherited `PATH` (threat **SRS-T10**). The sandboxed-run shell SHOULD invoke AWF by absolute path with a fixed system `PATH` (for example `/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`) instead of the inherited one. AWF reserves the container `PATH` ([AWF-CONFIG] §8.2), so this does not change the step's own environment. The reference implementation does both.

---

## 10. AWF Installation Integrity

### 10.1 Install Location

**SRS-070**: A sandboxed step MUST NOT be able to write the AWF binary or bundle used to launch it. The reference implementation installs a dedicated copy under `$RUNNER_TEMP/gh-aw-sandboxed-run-awf/{bin,lib/awf}`. This is outside the agent mount at `$RUNNER_TEMP/gh-aw` and is not mounted into sandboxed steps. A shared install in `$HOME/.local/{bin,lib/awf}` would require SRS-064 because AWF otherwise mounts those directories read-write ([AWF-FSC] `compose/default`).

**SRS-071**: The AWF install used by sandboxed steps SHOULD be outside every path the agent's sandbox can write, including `$HOME`, `/tmp/gh-aw`, the workspace and allowlisted home directories ([AWF-FSC]). The installer MUST set a fixed system `PATH` before invoking external commands. Sandboxed steps SHOULD invoke AWF by absolute path rather than through `PATH`. The reference implementation installs it under `$RUNNER_TEMP/gh-aw-sandboxed-run-awf`, separate from the agent mount at `$RUNNER_TEMP/gh-aw`, and invokes `$RUNNER_TEMP/gh-aw-sandboxed-run-awf/bin/awf` directly.

### 10.2 Shared Install

**SRS-072**: The agent MAY reuse an AWF install made for sandboxed steps earlier in the same job, instead of installing again, only if every sandbox that runs between the install and the agent's launch satisfies SRS-064. The reference implementation instead keeps the sandbox-step install separate from the agent's AWF install. Without `--home`, reusing a shared install would let a sandboxed pre-step replace the `awf` that the agent's launch runs with secrets (threat **SRS-T1**).

**SRS-073**: The install MUST verify release checksums when `checksums-sha256` is configured, in line with [SEC-ARCH] §6.8 (TT-02).

### 10.3 Version Floor

**SRS-074**: The minimum AWF version for sandboxed steps is v0.29.15 (SRS-065).

---

## 11. Custom Jobs

**SRS-080**: When a custom job has sandboxed steps in `pre-steps` or `steps`, the compiler MUST inject the gh-aw setup action and an AWF install step into that job. The install MUST run before the first sandboxed step and satisfy §10.

**SRS-081**: Sandboxed steps in a custom job's `setup-steps` MUST be rejected (SRS-020).

**SRS-082**: A custom job's AWF install MUST NOT change how the agent job installs AWF.

---

## 12. Threat Model

### 12.1 Assets

| ID | Asset |
| --- | --- |
| A1 | Engine and GitHub secrets available to the agent's AWF launch on the host |
| A2 | Integrity of the AWF binary and bundle |
| A3 | Integrity of each sandboxed step's script and config |
| A4 | The egress boundary: only allowlisted domains are reachable |
| A5 | Integrity of inputs consumed by later host steps (workspace, `/tmp/gh-aw`) |

### 12.2 Adversary

The adversary controls the code that runs inside a sandboxed step. Examples are a malicious dependency installed by `npm ci`, a compromised build script, or prompt-influenced content from an earlier agent run. The adversary cannot edit the workflow source or its lock file, and has no runner root access. The agent (inside AWF) is a second adversary with the same capabilities. Steps a workflow author runs on the host are trusted.

### 12.3 Trust Boundaries

```mermaid
flowchart LR
  subgraph Host["Runner host (trusted)"]
    Shell["Custom shell"]
   StepAWF["Sandbox-step AWF install<br/>$RUNNER_TEMP/gh-aw-sandboxed-run-awf"]
   AgentAWF["Agent AWF install"]
    AgentLaunch["Agent AWF launch (holds secrets)"]
    Later["Later host steps"]
  end
  subgraph Sandbox["AWF sandbox (untrusted)"]
    Script["Step script"]
  end
 Shell -->|"absolute path, fixed PATH (SRS-067, SRS-071)"| StepAWF --> Script
 AgentAWF --> AgentLaunch
  Script -.->|"live shares: workspace, /tmp/gh-aw, rw mounts"| Later
```

The only permitted flow from the sandbox to the host is through live shares (dashed). A sandboxed step MUST NOT be able to write the AWF install, the staging directory of another step, or any file the agent's host launch executes. The agent cannot write the sandbox-step AWF install or redirect its host launch through a helper on the inherited `PATH` (SRS-T10).

### 12.4 Threats

| ID | Threat | Vector | Mitigation | Status |
| --- | --- | --- | --- | --- |
| SRS-T1 | AWF binary tampering by a step | The rootless install in `$HOME/.local/{bin,lib/awf}` was mounted read-write into sandboxed steps; the agent reused it through install dedup | SRS-064, SRS-070, SRS-072 | Fixed |
| SRS-T2 | Host `PATH` planting | Write `docker` (or another helper) to the live `~/.local/bin` or `~/.cargo/bin`; the agent's AWF launch executes it on the host with secrets | SRS-064, SRS-065 | Fixed |
| SRS-T3 | Staging race or symlink | Pre-plant a symlink or file at the fixed `/tmp/gh-aw/sandboxed-run` path from an earlier sandboxed step or the agent | SRS-060 | Fixed |
| SRS-T4 | Config injection | Expressions or shell metacharacters in domains, mounts, shell or working directory reach the custom shell | SRS-013 to SRS-015, SRS-032, SRS-041, SRS-062 | Fixed |
| SRS-T5 | Silent isolation loss | `network:`/`sandbox:` in `on.steps` or built-in job overrides is dropped; the step runs on the host with full egress | SRS-020, SRS-021 | Fixed (0.1.0) |
| SRS-T6 | Firewall bypass via Docker socket | A user or implicit AWF mount exposes the host Docker socket, including through an alias | SRS-062 rejects user mounts, but implicit AWF mounts and aliases remain unverified | Open |
| SRS-T7 | OIDC or runtime token theft | Inherited runtime or OIDC variables forwarded into the sandbox | SRS-050 to SRS-052 | Fixed |
| SRS-T8 | Staging or user mounts overridden | `--mount` on the command line replaces config mounts; a job-level `GH_AW_AWF_MOUNTS` adds mounts | SRS-043 | Fixed |
| SRS-T9 | Unsupported shell runs unsandboxed | `pwsh` or `cmd` | SRS-013 | Fixed |
| SRS-T10 | Agent-to-step host tampering | The agent replaces a shared AWF install or writes `docker` to the live `~/.local/bin`; a sandboxed post-step's host AWF launch executes it | SRS-067, SRS-070, SRS-071 | Fixed (0.1.0) |

### 12.5 Residual Risks

These risks are accepted. Documentation MUST describe them.

- **R1, workspace and `/tmp/gh-aw` live shares.** A sandboxed step can write the workspace, including `.git/config` and `.git/hooks`, and `/tmp/gh-aw`. Later host steps consume both. A sandboxed step therefore has at most agent-equivalent authority over these paths. It does not have authority over the AWF install or the agent's host launch. Authors MUST treat outputs of sandboxed steps as untrusted, exactly like agent outputs.
- **R2, author read-write mounts.** `sandbox.mounts` entries with `:rw` extend R1 to those paths.
- **R3, IPC through live shares.** [AWF-SECURITY] states that the IPC boundary is not a guarantee against pathname sockets or FIFOs in shared directories. Host services MUST NOT expose IPC endpoints in the workspace, `/tmp/gh-aw` or mounted paths.
- **R4, allowlisted exfiltration.** Data, including secrets the author forwards, can leave through any allowlisted domain.
- **R5, runtime coverage.** Home isolation depends on Compose `--home` (SRS-066).
- **R6, Docker socket exposure.** User mounts are currently rejected, but AWF's implicit mounts have not been proven free of Docker socket exposure or aliases. Do not rely on this sandbox as an isolation boundary or use it with untrusted code until this is resolved.

---

## 13. Formal Model

[`specs/sandboxed-run-step/`](sandboxed-run-step/README.md) contains a bounded TLA+ model, `SandboxedRunStep.tla`. It models compile-time placement, the AWF install, the staging directory, live home tool directories and the agent's host launch. An attacker inside any sandboxed step (or the agent) interleaves with them, and can optionally keep acting after its step ends (`Lingering`). Configuration profiles:

- `Hardened.cfg` enables SRS-020, SRS-060, SRS-064 and SRS-070 to SRS-072. It checks `IsolationHonored`, `NoStepToHost` and termination. It intentionally leaves `FixHostPath` false to isolate step-to-host protections; `Implemented.cfg` enables it and also checks agent-to-host protection.
- `HardenedHostPath.cfg` also enables SRS-067 and additionally checks `NoAgentToHost`.
- `Implemented.cfg` matches the reference implementation: placement checks, per-step staging and `--home`, plus the private runner-temp AWF install invoked by absolute path with a fixed host `PATH` (SRS-067, SRS-070, SRS-071). It checks `IsolationHonored`, `NoStepToHost`, `NoAgentToHost` and termination. `BrokenInstallAgentReuse.cfg` and `DiscoverAgentPathPlant.cfg` are counterfactuals with the corresponding install or `PATH` mitigation disabled; they show why SRS-T10 needs both protections.
- `Discover*.cfg` and `BrokenInstallAgentReuse.cfg` disable one mitigation at a time. Each MUST produce a counterexample for threat SRS-T1, SRS-T2, SRS-T3, SRS-T5 or SRS-T10.
- `WitnessSequentialStaging.cfg` shows that the fixed staging path is only exploitable by code that outlives its step.

On 2026-12-24, TLC 2.19 (TLA+ Tools v1.7.4) exhausted the current `Implemented.cfg` state space: 18 states generated, 15 distinct, none remaining, with no errors in `TypeOK`, `IsolationHonored`, `NoStepToHost`, `NoAgentToHost` or `Terminates`. The model SHA-256 was `530f9984d25c100f5c3d61fdee923a0a9af5daad03b6d1aa796671702e5b39a2` and the configuration SHA-256 was `4dab69d8c312a14c903ecf5e92f83d79d7156fad8f0491305e50a9ed51402808`. Deadlock checking was disabled by the wrapper. The prior TLC 1.8.0 run on 2026-12-02 covered the then-current profiles. These bounded results are informative and do not replace the compliance tests in §14.

---

## 14. Compliance Testing

### 14.1 Test Suite Requirements

#### 14.1.1 Recognition and Placement

- **T-SRS-001**: A `run:` step with `network:` in `steps` compiles to the AWF custom shell. (`TestSandboxedRunStepsCompile`)
- **T-SRS-002**: `network:`/`sandbox:` in `on.steps`, including inside `parallel:`, is a compile error. (`TestValidateNoSandboxedRunSteps`, `TestSandboxedRunStepsRejectedInUnsupportedSections`)
- **T-SRS-003**: `network:`/`sandbox:` in `jobs.activation.steps`, `jobs.pre-activation.steps` and `jobs.agent.pre-steps` is a compile error. (`TestSandboxedRunStepsRejectedInUnsupportedSections`)
- **T-SRS-004**: Sandboxed steps in a custom job's `setup-steps` are rejected. (`TestSandboxedRunStepsRejectedInCustomJobSetupSteps`)
- **T-SRS-005**: Sandboxed steps in a `parallel:` group are rejected. (`TestExpandSandboxedRunStepsRejectsInvalidConfig`)

#### 14.1.2 Validation

- **T-SRS-010**: `uses:`, `background`, missing `run`, Windows shells, unsafe custom shells, expressions, reserved env names, `*`, unknown ecosystems, bad memory and unsafe mounts are rejected. (`TestExpandSandboxedRunStepsRejectsInvalidConfig`, `TestExpandSandboxedRunStepRejectsExpressionsInGeneratedEnv`)

#### 14.1.3 Invocation and Environment

- **T-SRS-020**: The generated config sets `envAll: false` without exclusions; the launcher mounts staged inputs read-only first. (`TestExpandSandboxedRunSteps`)
- **T-SRS-021**: Ambient variables do not reach the launcher or sandbox; selected values retain their exact contents. (`TestSandboxedRunStepsRunnerEmulation`)
- **T-SRS-022**: Non-null step bindings are included and inherited bindings are not. (`TestSandboxedRunStepOnlyIncludesExplicitStepEnv`)

#### 14.1.4 Installation and Isolation

- **T-SRS-030**: Each sandboxed step uses a fresh `mktemp` staging directory under `$RUNNER_TEMP`, passes `--home`, and mounts the script read-only; non-empty user mounts are rejected. (`TestExpandSandboxedRunSteps`, `TestExpandSandboxedRunStepsRejectsCustomMounts`, `TestSandboxedRunStepsRunnerEmulation`)
- **T-SRS-031**: A custom job with sandboxed steps gets its own AWF install. (`TestSandboxedRunStepsCompileInCustomJob`)
- **T-SRS-032**: AWF versions older than v0.29.15 and ARC/DinD runners are rejected when sandboxed steps are present. (`TestExpandSandboxedRunStepRequiresAWFHomeSupport`, `TestExpandSandboxedRunStepRejectsArcDind`)
- **T-SRS-033**: The sandboxed-run AWF install uses `$RUNNER_TEMP/gh-aw-sandboxed-run-awf` and is not added to `PATH`. The installer and launcher use a fixed host `PATH`, and the launcher invokes AWF by absolute path. (`TestSandboxedRunInstallerClearsShellStartupEnvironment`, `TestSandboxedRunStepShell`, `TestSandboxedRunStepsCompile`, `install_awf_binary_test.sh`)

#### 14.1.5 Formal Model

- **T-SRS-040**: Running `specs/sandboxed-run-step/check.sh` verifies that `Hardened` holds its configured invariants; `HardenedHostPath` and `Implemented` also hold `NoAgentToHost`; and each `Discover*` and `Broken*` profile violates its target invariant.

### 14.2 Compliance Checklist

| Requirement | Level | Tests |
| --- | --- | --- |
| SRS-001, SRS-002 | 1 | T-SRS-001, T-SRS-002 |
| SRS-020 to SRS-022 | 1 | T-SRS-002 to T-SRS-004 |
| SRS-010 to SRS-018 | 1 | T-SRS-005, T-SRS-010 |
| SRS-030 to SRS-046 | 2 | T-SRS-020 |
| SRS-050 to SRS-054 | 2 | T-SRS-020 to T-SRS-022 |
| SRS-060 to SRS-063 | 2 | T-SRS-010, T-SRS-030 |
| SRS-064 to SRS-066 | 3 | T-SRS-030, T-SRS-032 |
| SRS-067, SRS-071 | 3 | T-SRS-033, T-SRS-040 (`Implemented`, `HardenedHostPath`) |
| SRS-070, SRS-072 to SRS-074 | 3 | T-SRS-030 to T-SRS-033, T-SRS-040 (`Implemented`) |
| SRS-080 to SRS-082 | 3 | `TestSandboxedRunStepsCompileInCustomJob` |

---

## Appendix A: Examples

### A.1 Supported

```yaml
steps:
  - name: Install dependencies
    run: npm ci
    network:
      allowed: [node]
    sandbox:
      memory: 4g
```

### A.2 Rejected User Mounts (SRS-062)

```yaml
steps:
  - name: Process mounted data
    run: ./process.sh
    sandbox:
      mounts:
        - /opt/cache:/opt/cache:ro # error: sandbox.mounts is temporarily unsupported
```

### A.3 Rejected (SRS-020)

```yaml
on:
  workflow_dispatch:
  steps:
    - run: ./gate.sh
      network:
        allowed: [defaults]   # error: on.steps[0]: ... the step would run without AWF
```

## Appendix B: Error Catalog

| Condition | Message fragment |
| --- | --- |
| Unsupported section | `step-level 'network'/'sandbox' is not supported in '<section>'; the step would run without AWF` |
| Custom `setup-steps` | `sandboxed run steps are not supported in 'setup-steps' because they run before AWF is installed` |
| `parallel:` group | `sandboxed run steps cannot run inside a 'parallel' group` |
| `uses:` step | `step-level 'network' and 'sandbox' are only supported on 'run' steps` |
| Wildcard | `step-level network does not support the allow-all wildcard '*'` |
| Non-empty `sandbox.mounts` | `custom sandbox mounts are temporarily disabled because path-based checks cannot reliably rule out Docker socket aliases` |
| Reserved container path | `mount overlaps /tmp/gh-aw-sandboxed-run, which is reserved for the sandboxed step script` |
| AWF too old | `sandboxed run steps require AWF v0.29.15 or newer (for --home)` |
| ARC/DinD runner | `sandboxed run steps are not supported on ARC/DinD runners` |

## Appendix C: AWF Specification Review

The gh-aw-firewall documents at tag `v0.29.22` were reviewed for this version. Findings:

1. [AWF-CONFIG] §5 lists `--home` as CLI-only, and §3 makes a CLI `--mount` replace config mounts. The generated config therefore cannot express home isolation, and SRS-043 passes `--home` and every mount as flags.
2. [AWF-CONFIG] §4.1 defines `filesystem.allowWrite` as a narrowing write boundary. gh-aw emits it only for Cloud Hypervisor today. A future revision SHOULD use it to make the workspace read-only for sandboxed steps that don't need writes, which would reduce R1.
3. [AWF-CONFIG] §8.2 reserves `HOME` as "host user's home", while [AWF-ENV] lets `--home` override it. SRS-064 depends on the [AWF-ENV] behavior. This should be reconciled upstream in [AWF-CONFIG] §8.2.
4. [AWF-SECURITY] scopes the IPC guarantee to private `/tmp` and states that live shares are not covered. This is recorded as R3.
5. [AWF-FSC] `compose/default` rows confirm that `$HOME/.local/bin` and related directories are read-write live shares without `--home`. This supports the SRS-T1 and SRS-T2 vectors, and the agent's ability to plant host helpers in SRS-T10. The private sandbox-step install and fixed host `PATH` mitigate SRS-T10.
6. [AWF-MOUNT]: with an alternate `--home`, Compose rejects some binds that would expose forbidden runner-home paths. This does not establish safety against Docker socket aliases or implicit mounts; user mounts therefore remain disabled under SRS-062.

---

## References

### Normative References

- **[RFC 2119]** Key words for use in RFCs to Indicate Requirement Levels. <https://www.rfc-editor.org/rfc/rfc2119>
- **[AWF-CONFIG]** AWF Configuration Specification, gh-aw-firewall `docs/awf-config-spec.md` (§1, §2, §3, §4.1, §5, §7, §8, §9.4). <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/awf-config-spec.md>
- **[AWF-SCHEMA]** AWF configuration JSON Schema, gh-aw-firewall `docs/awf-config.schema.json`. <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/awf-config.schema.json>
- **[AWF-SOURCES]** AWF Config Canonical Sources Specification. [specs/awf-config-sources-spec.md](awf-config-sources-spec.md)
- **[SEC-ARCH]** gh-aw Security Architecture Specification, §6 Network Isolation and §6.8 (TT-02). [specs/security-architecture-spec.md](security-architecture-spec.md)

### Informative References

- **[AWF-SECURITY]** gh-aw-firewall `docs/security.md`, "Host runtime IPC boundary". <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/security.md>
- **[AWF-ENV]** gh-aw-firewall `docs/environment.md`, "Self-hosted runner home directory support", "Security Warning: `--env-all`". <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/environment.md>
- **[AWF-MOUNT]** gh-aw-firewall `docs/mount-policy.md` and `src/config/sandbox-mount-policy.json`. <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/mount-policy.md>
- **[AWF-FSC]** gh-aw-firewall `docs/filesystem-sharing-contract.md`. <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/filesystem-sharing-contract.md>
- **[AWF-AUTH]** gh-aw-firewall `docs/authentication-architecture.md`. <https://github.com/github/gh-aw-firewall/blob/v0.29.22/docs/authentication-architecture.md>
- **[STEPS-JOBS]** gh-aw reference, "Sandboxed Run Steps (Experimental)". `docs/src/content/docs/reference/steps-jobs.md`
- **[TLA-MODEL]** [specs/sandboxed-run-step/](sandboxed-run-step/README.md)

## Change Log

### Version 0.1.2 (Working Draft)

- **Changed**: Replaced inherited environment forwarding and exclusion lists with an explicit allowlist and restricted the AWF host environment.
- **Changed**: Required literal custom shell commands and a fixed system `PATH` for the dedicated AWF installer.

### Version 0.1.1 (Working Draft)

- **Changed**: Clarified SRS-050 and SRS-053 to require exclusion of credential-bearing workflow-level and custom-job-level environment values unless explicitly rebound in the sandboxed step, while preserving forwarding of step-level environment values and reserved exclusions.
- **Changed**: Documented that runtime environment values added by earlier steps cannot be classified from workflow YAML.

### Version 0.1.0 (Working Draft)

- **Added**: Initial specification for sandboxed run steps, covering placement, invocation, environment, filesystem and installation requirements.
- **Added**: Threat model SRS-T1 to SRS-T10 with residual risks R1 to R6, and review of the AWF specifications at v0.29.22.
- **Fixed**: SRS-T5. `network:`/`sandbox:` in `on.steps` and built-in job overrides now fail compilation instead of being dropped.
- **Changed**: Aligned §7, §9 and §10 with the reference implementation: `$RUNNER_TEMP` staging, a per-step `--home`, `--mount` flags and a private `$RUNNER_TEMP/gh-aw-sandboxed-run-awf` install invoked by absolute path. SRS-067 and SRS-071 are met; the model and threat status reflect the fixed host `PATH` and private install (SRS-T10).
- **Hardened**: Reject all non-empty `sandbox.mounts` lists because lexical checks cannot rule out socket aliases; document that AWF implicit mounts remain an open Docker-socket risk.
- **Added**: Privacy-preserving agent-job activity records containing only sandboxed step outcome, exit code and duration; scripts, environment and firewall request details are not collected.
- **Added**: Bounded TLA+ model in `specs/sandboxed-run-step/`, checked with TLC 1.8.0.
