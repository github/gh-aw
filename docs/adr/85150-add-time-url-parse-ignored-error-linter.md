# ADR-85150: Add `timeurlparseignorederror` Linter for Discarded Time and URL Parse Errors

**Date:** 2026-12-06\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR opened by a bot from issue #85098)\
**Pull Request:** [#85150](https://github.com/github/gh-aw/pull/85150)

## Context

`time.Parse`, `time.ParseInLocation`, and `url.Parse` return an error when their input is invalid. If the caller discards that error, the function still returns a value: a zero `time.Time` or a nil `*url.URL`. The failure then surfaces later as wrong data or a nil dereference, far from the cause. The PR body describes this as a common source of hard-to-debug bugs.

The linked issue (#85098, closed by this PR) reports the same pattern. The PR body states that running the new analyzer over `./pkg/...` and `./cmd/...` finds real discarded errors, for example in `pkg/cli/forecast_compute.go`, `pkg/cli/logs_episode_coverage.go`, and `pkg/cli/logs_work_queue.go`. No existing linter covers these functions. The PR body says `strconvparseignorederror` covers only `strconv`.

The repository already runs custom `go/analysis` linters from `pkg/linters/`. Each one is registered in `pkg/linters/registry.go`, documented in `pkg/linters/README.md` and `pkg/linters/doc.go`, and has a spec entry in `spec_test.go`. The documentation sync test (`doc_sync_test.go`) tracks analyzers that are present but not yet enforced in CI through a `notYetEnforced` map.

## Decision

Add a new analyzer subpackage, `pkg/linters/timeurlparseignorederror`, and register it in the linter registry. Keep CI enforcement off until the existing call sites are fixed.

- The analyzer inspects `AssignStmt` and `ExprStmt` nodes. It reports a call when the error result is discarded, whether it is assigned to `_` or called as a bare statement.
- It matches only three functions, declared in the `parseFuncs` map: `time.Parse`, `time.ParseInLocation`, and `net/url.Parse`. Other parse functions, such as `time.ParseDuration` and `url.ParseRequestURI`, are outside this check.
- It honors the per-linter `//nolint:timeurlparseignorederror` directive and skips generated files through the shared `analyzerutil` and `filecheck` helpers.
- The analyzer is listed in `notYetEnforced` in `doc_sync_test.go` and is not added to `cgo.yml` `LINTER_FLAGS`. CI does not fail on the existing findings. Enforcement is a follow-up that needs the call sites fixed first.
- The change ships with `analysistest` fixtures covering discarded assignments, bare calls, correctly handled errors, and `nolint` suppression.

## Alternatives Considered

1. **Extend `strconvparseignorederror` to cover `time` and `net/url`.** This would reuse one analyzer for all parse-error-discarding rules. The PR does not record why this was rejected. The diff keeps one analyzer per rule, with its own package, directive name, README and `doc.go` entries, and `notYetEnforced` key. Adding a second package set to an existing analyzer would mix unrelated rules under one name and one suppression directive.
2. **Enable the analyzer in CI in this PR.** This would block merges on the existing discarded errors. The PR instead records them as a known follow-up, so the new check does not depend on unrelated remediation.

## Consequences

**Positive**

- Discarded errors from `time.Parse`, `time.ParseInLocation`, and `url.Parse` become visible to developers running the linter locally, including the call sites reported in the PR body.
- The rule follows the existing linter conventions: a registry entry, a per-rule `nolint` directive, generated-file skipping, and `analysistest` coverage.

**Negative**

- The rule is advisory until the existing call sites are fixed. Until then, CI does not block new discarded parse errors.
- The analyzer count is maintained by hand in several places. The PR updates "All 108 active analyzers" in `doc.go`, the README table, the registry, `spec_test.go`, and `doc_sync_test.go`. Each addition is a multi-file change.
- The check covers three functions only. Other parse functions with a discarded error, such as `time.ParseDuration` and `url.ParseRequestURI`, are not flagged.
- Validation is author-reported: the PR body says `go test ./pkg/linters/...` passes and `go build ./cmd/linters` succeeds. This gate did not re-run them.
