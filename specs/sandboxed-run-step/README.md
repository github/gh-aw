---
title: Sandboxed run step threat model
description: Experimental TLA+ model of the sandboxed run step threat model, used to discover attack vectors.
---

# Sandboxed run step threat model

> [!WARNING]
> **Experimental.** This model is informative and bounded. It is not a
> conformance artifact, does not replace the compiler tests, and may change
> without deprecation.

`SandboxedRunStep.tla` models the threat model (§12) of the
[Sandboxed Run Step Specification](../sandboxed-run-step-spec.md). TLC explores
every interleaving of the host job and the adversaries, and reports any
reachable breach as a counterexample.

## Model

- **Host job.** `compile`, then a sandboxed pre-step (`preRun`), the agent's
  AWF launch on the host (`agentLaunch`, which holds the engine secrets), the
  agent (`agentRun`), staging of a sandboxed post-step (`postStage`), its host
  AWF launch (`postLaunch`) and the post-step itself (`postRun`).
- **Adversaries.** `step` is code inside a sandboxed step. `agent` is the
  agent, when `AgentAdversary` holds. With `Lingering`, an adversary keeps
  acting after its step ends, for example through a background process or a
  concurrent job.
- **Adversary actions.** Plant a helper such as `docker` in runner
  `~/.local/bin`, tamper with the AWF install, and overwrite the post-step's
  staged script or config between staging and launch.
- **Host launches.** A launch executes a tampered AWF, a planted helper
  resolved through `PATH` when the system `PATH` is not fixed, and, for the
  post-step, a poisoned staging directory. Each such execution is recorded in
  `compromised`.

| Constant | Mitigation | Spec |
| --- | --- | --- |
| `FixPlacement` | Unsupported placements fail compilation. | SRS-020, SRS-021 |
| `FixInstall` | AWF is installed outside sandbox-writable paths, called by absolute path, and not shared through install dedup. | SRS-070 to SRS-072 |
| `FixHome` | Sandboxed steps run with `--home`. | SRS-064, SRS-065 |
| `FixStaging` | Per-step staging outside every live share. | SRS-060 |
| `FixHostPath` | The sandboxed-run shell launches AWF with a fixed system `PATH`. | SRS-067 (SHOULD) |

| Property | Meaning |
| --- | --- |
| `IsolationHonored` | A step that requested AWF never runs on the host. |
| `NoStepToHost` | Code in a sandboxed step never executes in a host launch. |
| `NoAgentToHost` | Agent code never executes in a sandboxed step's host launch. |
| `Terminates` | Temporal: the job ends or compilation rejects it. |

## Discovered attack vectors

Each configuration removes one mitigation from the hardened profile and
reproduces a breach.

| Config | Breach | Counterexample | Threat |
| --- | --- | --- | --- |
| `DiscoverPlacement` | `IsolationHonored` | `network:` in `on.steps` or a built-in job override is dropped and the step runs on the host. | SRS-T5 |
| `DiscoverSharedInstall` | `NoStepToHost` | The pre-step overwrites `awf` in `$HOME/.local`; the agent's launch runs it. | SRS-T1 |
| `DiscoverPathPlant` | `NoStepToHost` | Without `--home`, the pre-step plants `~/.local/bin/docker`; the agent's AWF resolves it. | SRS-T2 |
| `DiscoverStaging` | `NoStepToHost` | Lingering pre-step code swaps the post-step's script at the fixed staging path after staging. | SRS-T3 |
| `BrokenInstallAgentReuse` | `NoAgentToHost` | With `--home` but a shared writable install, the agent tampers with `awf` and the post-step's launch runs it. | SRS-T10 (counterfactual: `FixInstall` off) |
| `DiscoverAgentPathPlant` | `NoAgentToHost` | The agent plants `~/.local/bin/docker`; the post-step's host AWF launch resolves it when `FixHostPath` is off. | SRS-T10 (counterfactual: `FixHostPath` off) |
| `Broken` | `NoStepToHost` | No mitigations. | All |

`WitnessSequentialStaging` passes: without lingering code, the fixed staging
path is wiped before each launch, so SRS-T3 needs a step that outlives itself.

`Hardened` enables every mitigation except `FixHostPath` and passes
`IsolationHonored`, `NoStepToHost` and `Terminates`. `HardenedHostPath` also
enables `FixHostPath` and passes `NoAgentToHost`.

`Implemented` matches the current compiler: placement checks, `--home`,
per-step staging, and a dedicated AWF install under
`$RUNNER_TEMP/gh-aw-sandboxed-run-awf`, invoked by absolute path with a fixed
system `PATH` (`FixInstall` and `FixHostPath` on). It passes
`IsolationHonored`, `NoStepToHost`, `NoAgentToHost` and `Terminates`.
`BrokenInstallAgentReuse` and `DiscoverAgentPathPlant` show the
counterfactual SRS-T10 breaches when either protection is disabled.

## Limits

The model has one sandboxed pre-step, one post-step and one helper slot. It
abstracts the AWF firewall itself, egress, environment filtering (SRS-050 to
SRS-054), mount validation (SRS-062) and residual risks R1 to R6. R1 to R5
remain accepted; R6 is open because user mounts are rejected, but AWF implicit
mounts have not been verified free of Docker socket exposure or aliases. This
open question was reviewed on 2026-12-27 and remains open; owner: AWF sandbox
maintainers. Do not rely on this sandbox as an isolation boundary or use it
with untrusted code until resolved. Passing the model does not show that a
deployment is secure; it shows that the modelled controls block the modelled
attacks.

## Running the checks

```sh
export TLA2TOOLS_JAR=/path/to/tla2tools.jar
specs/sandboxed-run-step/check.sh
```

Set `JAVA_BIN` to choose a Java runtime, `TLC_WORKERS` for parallelism,
`TLC_CONFIG_FILTER` to run one configuration, and `TLC_RESULTS_DIR` to keep
logs. Every configuration must give its expected result; the full run takes
a few seconds.

Check attempt (2026-12-27): **blocked** before TLC because `TLA2TOOLS_JAR` was
unset. `specs/sandboxed-run-step/check.sh` exited 1 with
`Set TLA2TOOLS_JAR to an official tla2tools.jar`; no configuration result is
claimed. Set the variable to the existing official JAR and rerun the command
above.
