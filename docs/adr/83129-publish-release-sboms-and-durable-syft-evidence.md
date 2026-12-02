# ADR-83129: Publish Release SBOMs and Add Durable Syft Evidence

**Date:** 2026-12-02\
**Status:** Draft\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83129](https://github.com/github/gh-aw/pull/83129)\
**Related Issue:** None linked in the PR body\
**Related ADRs:** None identified

## Context

The release workflow (`.github/workflows/release.md`) generated SPDX and CycloneDX SBOMs and uploaded them only as workflow artifacts. Its retention comment ("Long retention since SBOMs are not attached to the release") confirms they were not on the release. `SECURITY.md` nonetheless said they were attached to GitHub releases.

The compiler's opt-in Syft scan (`--syft`, `pkg/cli/syft.go`) wrote Syft JSON into a private temporary `gh-aw-syft-sboms-*` directory and removed that directory when no scan succeeded. It produced no standard-format SBOM and no machine-readable record of which images were scanned, which failed, or which lock files could not be read.

The forces are:

- Consumers need SBOMs reachable from the release, and each SBOM must be bound to the release binaries by an attestation that is separate from build provenance.
- Downstream analysis needs durable, standard-format output and an index that records incomplete scans.
- Syft sees only container images declared in compiled workflow manifests. It does not observe packages installed dynamically by workflow steps, runner contents outside those containers, or external services. Output must not imply full coverage.
- Existing compile behaviour must not change. Files should be written only when the author asks for them.

## Decision

1. **Release SBOMs.** The release workflow generates SPDX and CycloneDX SBOMs, scans them for secrets, and attests each SBOM against the `dist/*` release subjects with `actions/attest`. It uploads both SBOMs to the GitHub release with `gh release upload --clobber` and keeps a 90-day workflow-artifact copy. Build provenance and container attestations remain separate records.
2. **Opt-in durable output.** `aw compile` gains `--syft-output-dir <dir>`, which requires `--syft` and is rejected with `--no-emit`, `--read-only`, or `--dry-run`. When set, each scan writes SPDX JSON and CycloneDX JSON beside its Syft JSON in a private `gh-aw-syft-sboms-*` directory created under `<dir>`, plus an `index.json`. Without the flag, Syft JSON stays in a temporary directory that is removed when no scan succeeds.
3. **MCP parity.** The MCP `compile` tool accepts `syft_output_dir`. The path must be workspace-relative. Absolute paths, parent traversal, option-like values, and symlink escapes are rejected.
4. **Index contents.** `index.json` (`schema_version` 1) records each subject's image, digest, platform, scanner version, status (`complete` or `failed`), relative output paths, and source-file issues. Its `runtime_coverage.status` is always `partial` and lists what is and is not observed. The scan status is `incomplete` when any lock file or image scan failed.

## Alternatives Considered

- **Keep SBOMs as workflow artifacts only.** This is the existing state. Artifacts expire, consumers cannot fetch them from the release, and nothing binds them to the release binaries. It also contradicts the existing `SECURITY.md` wording.
- **Attach SBOMs to the release without attestations.** Uploading files is simpler, but consumers would have no verifiable link between an SBOM and the release subject. This PR adds attestations for each SBOM and keeps build provenance separate.
- **Make durable Syft output the default for every compile.** This would write files to a location the author did not request and change cleanup behaviour for every compile run. The PR keeps the feature opt-in.
- **Persist Syft JSON only, with no index.** Per-image Syft JSON files carry no record of failed images or unreadable lock files, so a reader cannot tell a complete scan from a partial one. The index exists to make that distinction.

## Consequences

**Positive**

- Release consumers can download SPDX and CycloneDX SBOMs from the release and verify their attestations against the release subjects.
- The compiler can write a per-run, machine-readable index that records completed and failed image scans and lock-file problems.
- Default compile output and temporary-directory cleanup are unchanged.

**Negative**

- Runtime coverage is partial by design. Packages installed by workflow steps, runner contents outside declared containers, and external services appear in no SBOM or index. Release notes and docs must not present the output as complete coverage.
- The release workflow gains steps, a newly pinned action (`actions/attest`), and a `gh release upload --clobber` step, each of which is a new failure point at release time.
- The PR notes that attestations and release upload were not exercised in a live workflow run, so the first release run is the first real test.
- `index.json` with `schema_version` 1 becomes a compatibility surface that downstream tools will depend on.

---

*Draft ADR generated from PR evidence. The author should review it, confirm the deciders, and change the status to Accepted before merging.*
