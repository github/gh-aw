# ADR-84099: Add Advisory `osexitafterdefer` Analyzer for Process Termination After Defer

**Date:** 2026-12-04\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR opened by the Linter Miner workflow from issue #83967)\
**Pull Request:** [#84099](https://github.com/github/gh-aw/pull/84099)

## Context

Go's `os.Exit` and `log.Fatal`/`log.Fatalf`/`log.Fatalln` terminate the process immediately. Deferred functions in the same goroutine do not run when these calls execute, so cleanup such as closing files, flushing buffers, or removing temporary state can be silently skipped.

The linked issue (#83967) cites a gocritic `exitAfterDefer` hit at `cmd/gh-aw/main.go:1110`. The PR reports that running the new analyzer over `./pkg/...` and `./cmd/...` produces two hits, both in `cmd/gh-aw/main.go` (lines 1110 and 1129). The PR does not fix those hits.

The repository already runs custom `go/analysis` linters from `pkg/linters/`, registered in `pkg/linters/registry.go` and documented in `pkg/linters/README.md` and `pkg/linters/doc.go`. A documentation sync test (`doc_sync_test.go`) tracks analyzers that are present but not yet enforced in CI through a `notYetEnforced` map.

## Decision

Add a new analyzer subpackage, `pkg/linters/osexitafterdefer`, and register it in the fast tier of the linter registry in advisory mode.

- The analyzer checks each `FuncDecl` and `FuncLit` body separately. Nested function literals are analyzed on their own and are not counted toward the enclosing function.
- It reports calls to the package-level functions `os.Exit`, `log.Fatal`, `log.Fatalf`, and `log.Fatalln` whose position is after the end of the first `defer` statement in the same function body. Aliased imports, dot imports, and stable local function aliases are resolved through the shared `astutil.PackageCall` helper. Methods on `*log.Logger`, including `log.Default().Fatal`, are intentionally outside this first version's scope, even though they also skip deferred cleanup.
- The check uses source order, not control-flow analysis. It therefore can report calls on mutually exclusive paths. This trade-off is accepted for a first version.
- It honors the existing `//nolint:osexitafterdefer` directive and skips generated files through the shared `analyzerutil` and `filecheck` helpers.
- The analyzer is listed in `notYetEnforced` in `doc_sync_test.go`, so CI does not fail on the existing findings. Enforcement is a follow-up once the two `cmd/gh-aw/main.go` hits are remediated.

## Alternatives Considered

- **Use the existing gocritic `exitAfterDefer` check.** gocritic already reports this pattern and needs no new code. The repository's custom analyzers exist to encode project-specific rules and to keep results consistent with the local tier and nolint model, so the team would need a separate suppression and reporting path. This PR chose the local analyzer, which fits the existing registry and documentation conventions.
- **Build a control-flow-aware analyzer using the `go/analysis` `ctrlflow` pass.** This would remove the false positives from mutually exclusive branches and align more closely with actual runtime behavior. It is more complex to implement and test, and the PR's stated goal is an advisory signal with low false-positive risk for a first version. The source-order approach is kept for now, and a control-flow version can replace it later without changing the analyzer name or the nolint directive.
- **Enforce the analyzer in CI immediately.** This would block merges on the two existing hits. The PR instead records the known findings and defers enforcement, which avoids mixing a new check with unrelated remediation.

## Consequences

**Positive:**
- Developers get an early signal when a process-terminating call would skip deferred cleanup, which is hard to notice in review.
- The analyzer reuses the established linter framework, nolint handling, generated-file filtering, and documentation sync checks, so it adds little new maintenance cost.
- Enforcement can be turned on later by removing the `notYetEnforced` entry and adding `-osexitafterdefer` to both the native and wasm fast-tier `LINTER_FLAGS` in `.github/workflows/cgo.yml`, without changing the analyzer's behavior.

**Negative:**
- The source-order check can flag `os.Exit` or `log.Fatal` calls on paths where the earlier `defer` never executes, which produces false positives until a control-flow version exists.
- The two known hits in `cmd/gh-aw/main.go` remain, so the analyzer does not yet enforce a clean codebase. Until those are fixed and enforcement is enabled, the signal is advisory only.
- The analyzer adds one more entry to the registry, the README tables, and the documentation sync test, which must be kept in step when the analyzer changes.
