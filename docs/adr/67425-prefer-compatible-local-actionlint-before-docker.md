# ADR-67425: Prefer a Compatible Local actionlint Binary Before Docker

**Date**: 2026-10-10
**Status**: Draft
**Deciders**: pelikhan (PR author); gh-aw maintainers (review pending)

---

### Context

`gh aw compile` runs actionlint over generated `.lock.yml` files as a quality gate. The optional
scanners can use compatible local binaries via `localScannerPath`; otherwise, they use pinned Docker
images. That
made compilation fail or stall on machines without a usable Docker daemon (sandboxes, CI images with
no Docker-in-Docker, developer laptops with Docker stopped), even when a current `actionlint` was
already installed. It also forced Docker image preparation work and blocked the MCP read-only scanning
path when Docker-only tools were unavailable. The constraint is that native and Docker runs must stay
behaviourally identical: the same integration flags (shellcheck/pyflakes), ignore patterns, JSON
output format, strict-mode handling, and context cancellation semantics.

### Decision

Local scanner binaries are disabled by default because resolving a binary from `PATH` and checking its
reported version does not establish that the executable is trusted. Setting
`GH_AW_TRUST_LOCAL_SCANNERS=true` explicitly opts the host process into trusting compatible binaries
on `PATH`. With that policy enabled, `buildActionlintCommand` uses actionlint only when its reported
version is at least the pinned `minActionlintVersion` (1.7.12, the version of the pinned Docker image);
otherwise it falls back to the Docker invocation. Missing, outdated, prerelease-below-minimum, and unparseable
versions all fall back to Docker, so an unrecognized binary is never assumed compatible. Lint arguments
are factored into a shared `buildActionlintArgs` used by both the native and Docker command builders so
the two paths cannot drift, with native execution rooted at the repository root to preserve relative
paths in findings. Docker image preparation is skipped when a compatible local actionlint exists and
the host opt-in is set; local scanning remains available through MCP under the same explicit policy.

### Alternatives Considered

#### Alternative 1: Keep actionlint Docker-only

Docker pinning guarantees one exact actionlint build plus bundled shellcheck/pyflakes, so output is
byte-reproducible across machines. Docker remains the default; the explicit local-scanner opt-in
preserves the Docker-less path for hosts that trust their installed tools without executing PATH
binaries by default.

#### Alternative 2: Prefer local actionlint unconditionally (no version gate)

Simply using any `actionlint` found on `PATH` would be the smallest change and would avoid the
`--version` subprocess on every invocation. It was rejected because older actionlint releases differ in
flags and JSON findings shape, so an old or unidentifiable binary would produce confusing diagnostics or
silent gate weakening. Gating on `>= 1.7.12` with fallback-on-doubt keeps the failure mode conservative.

An explicit host environment opt-in is required before any scanner binary from `PATH` is considered.
This keeps local scanning available while making the host's trust decision explicit and avoids treating
common install directories as trustworthy on every platform.

### Consequences

#### Positive
- `gh aw compile` and MCP-based scanning can use local scanners on Docker-less machines when the host
  explicitly sets `GH_AW_TRUST_LOCAL_SCANNERS=true`.
- Actionlint behaves consistently with other scanners, so there is one mental model (and one helper,
  `localScannerPath`) for scanner resolution.
- Native runs skip image pull/prepare work, which is typically much faster than the Docker path.

#### Negative
- Results are no longer guaranteed to come from one pinned image: a local 1.7.x build may differ in
  minor diagnostics from the Docker image, so findings can vary between developer machines and CI.
- Opting into native actionlint does not bring bundled shellcheck/pyflakes; those integrations silently depend on
  whatever is on `PATH` and are not installed automatically, so integration coverage can be weaker locally.
- Every actionlint invocation now pays a `--version` subprocess (5s-timeout) probe for binary resolution.
- Local scanning requires an explicit host environment setting; pinned Docker images remain the default.

#### Neutral
- `minActionlintVersion` becomes a maintenance point that must be bumped in lockstep with the pinned
  Docker image tag.
- Shared argument construction (`buildActionlintArgs`) is now load-bearing for parity between the two
  execution paths and is covered by the new regression tests in `pkg/cli/actionlint_local_test.go` and
  `pkg/cli/scanner_local_test.go`.
- Scanner documentation under `docs/src/content/docs/reference/` was updated to describe the local opt-in
  behaviour and the `PATH`-dependency of shellcheck/pyflakes.

---

*ADR created by [adr-writer agent]. Review and finalize before changing status from Draft to Accepted.*
