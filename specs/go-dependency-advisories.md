# Go dependency advisories without an available fix

This file records OSV advisories for modules in the root `go.mod` graph that
have no verified, eligible fix. It is maintained by the daily Go dependency
security scan. An OSV match does not by itself show that vulnerable code is
reachable or exploitable.

**Checked 2026-12-11**: All five open monitor entries state removal conditions;
the root `go.mod` specifies Go 1.27.4 and `gonum.org/v1/gonum` v0.17.0.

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

## `github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream` v1.6.3

| Field | Value |
| --- | --- |
| Advisories | [GHSA-xmrv-pmrh-hhx2](https://api.osv.dev/v1/vulns/GHSA-xmrv-pmrh-hhx2) / [GO-2026-5764](https://api.osv.dev/v1/vulns/GO-2026-5764) |
| Aliases | CVE-2026-89090 |
| Affected range | `introduced: 0`, `fixed: 1.7.8` |
| Dependency chain | `github.com/anthropics/anthropic-sdk-go@v1.66.0` → `eventstream@v1.6.3` (module graph only; `anthropic-sdk-go` is an indirect requirement of `gosec`) |
| Reachability | Not reachable. `go list -deps` for `./...` (with tests) and for the `tool` entries (`gosec`, `govulncheck`) lists no package from this module. |
| Available fix | `eventstream` v1.7.8 or later exists, but no parent release brings it in: every `anthropic-sdk-go` release up to the latest checked (v1.84.0) still requires `eventstream v1.6.3`, and `gosec` v2.30.0 and `openai-go/v3` v3.111.0 do not require it. |
| Blocker | No parent upgrade supplies a fixed version. Directly pinning the transitive module is not permitted. |
| Status | Open, monitor. Remove this entry when a parent release requiring `eventstream` >= v1.7.8 is published and passes the 72-hour cooldown. |

## `github.com/go-jose/go-jose/v4` v4.1.4

| Field | Value |
| --- | --- |
| Advisories | [GHSA-4w3g-jfj2-cw2q](https://api.osv.dev/v1/vulns/GHSA-4w3g-jfj2-cw2q) (fixed 4.1.5), [GHSA-vvm8-gf78-28g4](https://api.osv.dev/v1/vulns/GHSA-vvm8-gf78-28g4) (fixed 4.1.5), [GHSA-mgcc-cww5-fp2q](https://api.osv.dev/v1/vulns/GHSA-mgcc-cww5-fp2q) (fixed 4.1.6) |
| Aliases | CVE-2026-116585, CVE-2026-116586, CVE-2026-116587 |
| Affected range | `introduced: 0`; the highest fixed version is 4.1.6 |
| Dependency chain | `google.golang.org/grpc@v1.83.2` → `go-jose/v4@v4.1.4` (module graph only) |
| Reachability | Not reachable. `go list -deps` for `./...` (with tests) and for the `tool` entries lists no package from this module. |
| Available fix | `go-jose/v4` v4.1.6 and later exist. No eligible parent release requires them: `grpc` v1.84.0 and v1.85.0 require v4.1.4, and only the pre-release `grpc` v1.87.0-dev requires v4.1.5, which is still affected by GHSA-mgcc-cww5-fp2q. |
| Blocker | No stable parent release brings in v4.1.6 or later. Directly pinning the transitive module is not permitted. |
| Status | Open, monitor. Remove this entry when a stable `grpc` (or other parent) release requiring `go-jose/v4` >= v4.1.6 is published and passes the 72-hour cooldown. |

## `golang.org/x/image` v0.25.0

| Field | Value |
| --- | --- |
| Advisories | [GO-2026-4815](https://api.osv.dev/v1/vulns/GO-2026-4815) (fixed 0.38.0), [GO-2026-4962](https://api.osv.dev/v1/vulns/GO-2026-4962) (0.39.0), [GO-2026-5031](https://api.osv.dev/v1/vulns/GO-2026-5031) (0.41.0), [GO-2026-5032](https://api.osv.dev/v1/vulns/GO-2026-5032) (0.41.0), [GO-2026-4961](https://api.osv.dev/v1/vulns/GO-2026-4961) (0.42.0), [GO-2026-5061](https://api.osv.dev/v1/vulns/GO-2026-5061) (0.43.0), [GO-2026-5062](https://api.osv.dev/v1/vulns/GO-2026-5062) (0.43.0), [GO-2026-5066](https://api.osv.dev/v1/vulns/GO-2026-5066) (0.43.0), [GO-2026-6222](https://api.osv.dev/v1/vulns/GO-2026-6222) (0.45.0), [GHSA-44p7-9xx4-hf2g](https://api.osv.dev/v1/vulns/GHSA-44p7-9xx4-hf2g), [GHSA-q675-qj96-32m9](https://api.osv.dev/v1/vulns/GHSA-q675-qj96-32m9) |
| Aliases | CVE-2026-33809, CVE-2026-33812, CVE-2026-33813, CVE-2026-42500, CVE-2026-46599, CVE-2026-46601, CVE-2026-46602, CVE-2026-46603, CVE-2026-46604 |
| Affected range | `introduced: 0`; the highest fixed version is 0.45.0 |
| Dependency chain | `gonum.org/v1/gonum@v0.17.0` → `golang.org/x/image@v0.25.0`; `gonum` is a direct requirement of the root module |
| Reachability | Not reachable. `go list -deps` for `./...` (with tests) and for the `tool` entries lists no package from this module. |
| Available fix | `x/image` v0.45.0 and later exist. The latest `gonum` release, v0.17.0 (already in use), still requires v0.25.0. |
| Blocker | No `gonum` release brings in a fixed `x/image`. Directly pinning the transitive module is not permitted. |
| Status | Open, monitor. Remove this entry when a `gonum` release requiring `x/image` >= v0.45.0 is published and passes the 72-hour cooldown. |

## `golang.org/x/net` v0.63.0

| Field | Value |
| --- | --- |
| Advisories | [GO-2026-7051](https://api.osv.dev/v1/vulns/GO-2026-7051) (`x/net/idna`), [GO-2026-7052](https://api.osv.dev/v1/vulns/GO-2026-7052) |
| Aliases | CVE-2026-97044, CVE-2026-97047 |
| Affected range | `introduced: 0`, `fixed: 0.64.0` (both advisories) |
| References | <https://go.dev/issue/82374>, <https://go.dev/issue/82948>, <https://groups.google.com/g/golang-announce/c/m-SiZ8ZdQyI> |
| Dependency chain | Direct requirement of the root `go.mod` (`golang.org/x/net v0.63.0`) |
| Reachability | Uncertain. `go list -deps -test ./...` lists `golang.org/x/net/idna`, `golang.org/x/net/html` and `golang.org/x/net/http/httpguts`, so the affected `idna` package is built. Symbol-level reachability was not assessed. |
| Available fix | `v0.64.0` (Go proxy time 2026-12-08T21:49:24Z) and `v0.65.0` (2026-12-09T17:49:23Z) exist. |
| Blocker | 72-hour cooldown. The cutoff for this run was 2026-12-08T07:04Z (run time 2026-12-11T07:04Z); both versions are newer than the cutoff, and the Go proxy `Time` is the only publication evidence. |
| Status | Open. `v0.64.0` becomes eligible after 2026-12-11T21:49Z; the next scan can then run `go get golang.org/x/net@v0.64.0`. Remove this entry once upgraded. |

## Cross-path replacement

`go.yaml.in/yaml/v4` is replaced by the same module path at `v4.0.0-rc.3` (see the comment in `go.mod`). Same-path replacements inherit upstream OSV records, so this is not an unassessed cross-path fork. OSV reported no finding for the effective version.
