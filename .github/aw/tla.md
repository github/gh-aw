---
description: Run bounded TLA+/TLC model checks with the checksum-pinned runtime and preserve counterexample evidence.
---

# TLA+/TLC

Read the shared rules in `.github/aw/verification.md` first.

Use TLA+/TLC for concurrency, retries, ordering, fairness, and progress. An
exhausted finite model is not a proof of an unbounded implementation.

## Tooling

Workflows that run TLC in the agent sandbox should import
`shared/tla-plus.md` in their frontmatter. It installs checksum-pinned Temurin
JRE 21 and TLA+ Tools v1.7.4 (TLC 2.19) before the workflow's own setup steps.
Use `JAVA_BIN` and `TLA2TOOLS_JAR` rather than relying on a runner-installed Java
or downloading additional tools. The shared setup supports Linux x64 runners.

The import grants no shell tools, network, or safe outputs; consumers must declare
them. Keep model-specific builds and evidence collection in the consumer.

Custom jobs do not inherit agent setup. Preserve their runtime/TLC pins,
including work-queue's v1.7.4; imports do not migrate custom jobs. Version changes
require reviewed checksums and revalidated model results.

Before installing or updating tooling, read the sections after the prefix marker:
**Install the verified TLA+ runtime** (`.github/scripts/install_tla_runtime.sh`,
`--jar-only`) and **Review runtime updates** (never pin rolling `v1.8.0`). Never
reuse a failed destination or substitute an unreviewed JAR or checksum.

## Establish the model

- Read the model README, `.tla` module, `.cfg` configuration, and evidence matrix.
- Treat `.cfg` as specification input, not just a runner argument. Compare its
  bounds, behavior specification, and selected checks with the requirements and
  module definitions. See **Author and review a TLC configuration** below.
- State finite constants, invariants, fairness assumptions, and temporal
  properties. Report each required property omitted from the configuration as
  unchecked, even when TLC succeeds.
- Require a rationale for changed bounds, removed checks, and
  `CHECK_DEADLOCK FALSE`; explain the resulting coverage and deadlock limitations.

## Run bounded checks

Prefer the model's wrapper. For direct TLC execution, read **Run direct TLC
checks** after the prefix marker. Set time, memory, and worker limits; reserve
time for evidence and use a fresh results directory.

Record model/config hashes, checked properties, and state counts. Distinguish an
exhausted finite search, a property violation, timeout, parse error, missing
tool, and unfinished exploration. A partial search is never a pass.

## Preserve and report evidence

- Preserve counterexamples and minimize the action trace without weakening
  invariants, removing fairness, or excluding troublesome states to make TLC pass.
- Separate intentional negative controls and reachability witnesses from genuine
  property violations. Determine whether a violation is a model error,
  implementation defect, or architectural gap before reporting it.
- After a justified model change, rerun the relevant checks and regression tests;
  regenerate model-derived evidence using the repository's supported commands.

<!-- instruction-prefix-end -->

## Author and review a TLC configuration

The module defines behavior and properties; the TLC `.cfg` binds constants and
selects the behavior and checks for a finite run. For example, save these files
as `Counter.tla` and `Counter.cfg` in the same directory:

```tla
---------------------------- MODULE Counter ----------------------------
EXTENDS Naturals
CONSTANT Limit
VARIABLE x
Init == x = 0
Advance == /\ x < Limit
           /\ x' = x + 1
Next == Advance \/ (x = Limit /\ UNCHANGED x)
Spec == Init /\ [][Next]_x /\ WF_x(Advance)
TypeOK == x \in 0..Limit
EventuallyDone == <> (x = Limit)
========================================================================
```

```cfg
CONSTANTS Limit = 2
SPECIFICATION Spec
INVARIANT TypeOK
PROPERTY EventuallyDone
```

Run the pair with the pinned runtime and the direct TLC command below, replacing
both model paths with these files. TLC checks `TypeOK` and `EventuallyDone` for
the bound `Limit = 2`. `Spec` includes weak fairness for `Advance`: an action
that remains continuously enabled must eventually occur. Without that fairness,
infinite stuttering can invalidate the progress property.

Alternatively, a configuration can select `INIT Init` and `NEXT Next` instead
of `SPECIFICATION Spec`. `INIT`/`NEXT` alone do not add fairness; use a
`SPECIFICATION` that includes the required fairness when checking progress.
Choose one behavior-selection form for a run and review the assumptions it
includes.

To see why selection matters, copy the configuration, remove only
`PROPERTY EventuallyDone`, and run TLC with that copy. TLC can still succeed,
but it has not checked `EventuallyDone`, even though the operator remains in the
module. Compare the configured checks against the requirements or evidence
matrix and mark `EventuallyDone` **unchecked** for that run; do not infer it
from the exit status or from the module definition. Record the modified
configuration hash and the removed-check rationale alongside the result.

## Run direct TLC checks

Use the installed runtime, or the model-specific wrapper when available:

```bash
"$JAVA_BIN" -cp "$TLA2TOOLS_JAR" tla2sany.SANY path/to/Model.tla
timeout 5m "$JAVA_BIN" -cp "$TLA2TOOLS_JAR" tlc2.TLC \
  -workers 2 -config path/to/Model.cfg \
  -metadir /tmp/gh-aw/agent/tla-results/states path/to/Model.tla
```

Choose time, memory, and worker limits appropriate to the workflow budget,
leaving time to retain evidence. Use a new results directory for each run.
Follow model-specific commands when they differ from this example.


## Install the verified TLA+ runtime

Both paths use the repository-owned `.github/scripts/install_tla_runtime.sh`,
which contains the reviewed TLA+ and JRE SHA-256 pins and reuses
`actions/setup/sh/release_integrity.sh` for digest verification. The installer
and its tests are not part of the distributed setup action. The workflow setup
copies both files into an isolated temporary directory and verifies their bytes
against SHA-256 pins in the trusted workflow before executing either file. A
different checkout therefore fails closed, even if it supplies different pins.
Preserve the repository layout so the installer can resolve the integrity helper.

From an independently trusted, verified checkout on Linux x64, install the complete runtime into a fresh directory:

```bash
bash "$GITHUB_WORKSPACE/.github/scripts/install_tla_runtime.sh" "$RUNNER_TEMP/tla-tools"
export JAVA_BIN="$RUNNER_TEMP/tla-tools/jre/bin/java"
export TLA2TOOLS_JAR="$RUNNER_TEMP/tla-tools/tla2tools.jar"
```

For a custom job with Java 21 already installed, append `--jar-only` to the
installer command and set `JAVA_BIN` to that Java executable. This mode installs
the same verified JAR without downloading the Linux x64 JRE. It does not install
or validate the separately supplied Java runtime. To share paths across Actions
steps, write them to `$GITHUB_ENV`; `export` applies only to the current shell.

The destination must not exist. Do not reuse a failed or cached installation.
Downloads are staged, verified before extraction or execution, and published
only after successful setup; failures remove staging files and fail the step.
On download, checksum, extraction, or startup failure, stop verification and
report a tooling/setup failure, not a model verdict. Never bypass verification,
run a partial runtime, delete an unrelated directory to retry, or substitute an
unreviewed JAR. A retry must retain the reviewed pins and use a fresh destination.

## Review runtime updates

Do not pin the apparent `v1.8.0` release: it is a rolling build.
[Upstream publishing code](https://github.com/tlaplus/tlaplus/blob/c058b21a5013c31281312d3f029bcbb5c98e3748/.github/workflows/main.yml)
deletes/replaces its assets and force-moves its tag. This caused checksum failures
on November 6, 2026; refreshing its digest would not provide a stable installation.
The v1.7.4 SHA-256 matches the pre-existing work-queue pin and the publisher's
[release notes](https://github.com/tlaplus/tlaplus/releases/tag/v1.7.4) SHA-1
`bee4a54f3ee3d4afc347c3240ec2d9e93b075104` for asset `184694200`.
SHA-1 is historical provenance evidence, not the installation integrity check.
The JRE SHA-256 matches GitHub's publisher asset digest for asset `521122088`.
GitHub reports these releases as non-immutable, so replacement must still fail
closed rather than automatically accepting a new checksum.

For updates, independently verify publisher release/asset identity and digest,
update the pins and literal URLs in `.github/scripts/install_tla_runtime.sh`
together, update the installer and helper hashes in both workflow setup steps,
run `bash .github/scripts/install_tla_runtime_test.sh`, revalidate bounded models,
and recompile every consumer. Never derive a trusted pin solely from downloaded
bytes or a checksum fetched beside them; do not change prior verification results.
