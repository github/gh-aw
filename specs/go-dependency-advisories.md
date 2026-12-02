# Go dependency advisories without an available fix

This file records OSV advisories for modules in the root `go.mod` graph that
have no verified, eligible fix. It is maintained by the daily Go dependency
security scan. An OSV match does not by itself show that vulnerable code is
reachable or exploitable.

## `rsc.io/pdf` v0.1.1

| Field | Value |
| --- | --- |
| Advisory | [GO-2026-5781](https://api.osv.dev/v1/vulns/GO-2026-5781) |
| Aliases | none listed |
| Affected range | all versions (`introduced: 0`, no `fixed` event) |
| References | <https://github.com/golang/vulndb/issues/5781>, <https://github.com/rsc/pdf> |
| Dependency chain | `gonum.org/v1/gonum@v0.17.0` → `rsc.io/pdf@v0.1.1` (module graph only) |
| Reachability | Not reachable from this repository. `go list -deps -test ./...` lists no package from `rsc.io/pdf`, so no package or test in this module builds it. Tool dependencies (`tool` directive) are not covered by `./...`. |
| Available fix | None. The Go proxy lists only `v0.1.0` and `v0.1.1`, and OSV reports no fixed version. |
| Blocker | No upstream fix exists, so no upgrade can be selected. |
| Status | Open, monitor. Remove this entry when a fixed version is published and passes the 72-hour cooldown. |
