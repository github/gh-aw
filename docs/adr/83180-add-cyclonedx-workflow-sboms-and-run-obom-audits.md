# ADR-83180: Add CycloneDX Workflow SBOMs and Run-Specific Audit OBOMs

**Date:** 2026-12-02\
**Status:** Draft\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83180](https://github.com/github/gh-aw/pull/83180)

## Context

`gh-aw` compiles markdown workflows into GitHub Actions lock files. A workflow's dependencies (actions, container images, runtimes, engines, skills, MCP servers, models, package references, and imports) are recorded in the lock file and compiler metadata. A run's effective environment (engine version, container digests, inference endpoints, model aliases, and runner image) is only partly recorded in run artifacts. Consumers need a machine-readable inventory in a standard format, aligned with emerging ASBOM concepts.

The forces are:

- Inventories must be deterministic and reproducible from the lock bytes, so the same lock always yields the same output.
- Declared dependencies (what the workflow requests) and observed dependencies (what a run used) differ and must not be conflated. Some evidence cannot be resolved and must be marked as incomplete.
- Runner telemetry is not attestation. Image IDs identify configuration blobs, while RepoDigests identify registry manifests, and the two must be labelled separately.
- The change must not add workflow jobs or AI calls, and default compilation must stay unchanged.
- Audits of historical runs need the lock that actually ran, not the output of the current compiler.

## Decision

Add two opt-in inventories in CycloneDX 1.7 JSON. They are implemented in `pkg/bom`, `pkg/workflow/sbom*.go`, `pkg/cli/compile_sbom.go`, and `pkg/cli/audit_bom*.go`, and they reuse compiler metadata and unified session (UAS) artifacts.

1. **Compile-time workflow SBOM.** `gh aw compile --sbom` writes a deterministic `<workflow>.lock.cdx.json` companion for each lock file. The companion is bound to the lock's SHA-256 and to the workflow body and frontmatter hashes recorded in lock metadata. Validation reports a stale companion when the source no longer matches those hashes. Default compilation is unchanged.
2. **Run-specific audit OBOM.** A full-run `gh aw audit RUN_ID` writes `run.obom.cdx.json`. It records versions, container digests, inference endpoints, model aliases, and execution environment. The audit retrieves the exact historical lock, regenerates the SBOM if it is missing or stale, and links the two inventories with CycloneDX BOM-Link.
3. **Evidence contract.** Every entry is marked `declared`, `observed`, or `unresolved`. Incomplete inventories carry explicit `Missing` entries. Runner-reported container evidence (`runtime.container`) is recorded with `evidenceIntegrity: "unverified"`. `imageId` is labelled as a configuration digest, and `repoDigests` as registry repository digests. `workflow.info` gains `workflowSha` (the executing workflow commit, never the caller's SHA) and an allowlisted `executionEnvironment`.
4. **Shared offline exporter.** One Go exporter in `pkg/bom` validates output against the bundled CycloneDX 1.7 schema. It uses native CycloneDX fields, and gh-aw-specific data is namespaced under `gh-aw` properties.

## Alternatives Considered

- **Use external scanners (Syft/Grype-style) as the primary inventory.** The compiler already offers `--syft` and `--grype` for container images. Those tools inspect images and file systems. They cannot read gh-aw lock metadata (engines, skills, MCP servers, models) or produce the declared/observed split. They remain complementary, not a replacement.
- **Generate inventories at audit time from the current compiler and a checkout.** This is simpler, but it would substitute the current compiler's versions and mutable references, so a historical run could be described incorrectly. The chosen design retrieves the exact historical lock instead.
- **Emit SBOMs by default on every compile.** This changes the output of every existing compilation and adds files to every workflow directory. The opt-in flag keeps default behaviour unchanged.
- **Add a separate CI job or an AI-assisted inventory.** This would add workflow jobs or model calls, which the PR explicitly avoids, and would make output less deterministic.
- **Treat runner telemetry as attestation.** This would overstate what runners report. Records are labelled `unverified` instead. Signed provenance is out of scope.

## Consequences

**Positive**

- Lock-bound, deterministic SBOMs let consumers check that an inventory matches the lock that was compiled.
- Audit OBOMs describe what a run recorded and link to the exact historical lock, so the inventory can be reproduced.
- Declared and observed evidence are kept apart, and unresolved items are explicit rather than silently omitted.
- Default compilation and workflow behaviour are unchanged. No jobs or AI calls are added.

**Negative**

- Inventories are only as complete as their evidence. Action transitive dependencies, container package contents, script-installed dependencies, and the recursive import graph are not resolved. These gaps are listed in `Missing`, and consumers must read those markers.
- Runner telemetry is unverified, so consumers cannot treat it as authenticated provenance.
- Audits may need to fetch historical lock files from the GitHub API. This adds a network dependency and failure modes.
- Users must re-run `gh aw compile --sbom` after source changes to keep companions current.
- The change is large (roughly 10,800 added lines in business-logic directories, including a bundled CycloneDX schema of about 6,100 lines). Its maintenance cost is correspondingly high.

---

*Draft generated by the Design Decision Gate from PR evidence. The PR author should review and complete the context, alternatives, and consequences before merging.*
