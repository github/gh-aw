# Move GitHub CLI helpers into the ghcli package

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90538](https://github.com/github/gh-aw/pull/90538)
- **Related issue:** [#90348](https://github.com/github/gh-aw/issues/90348) (closing reference in the PR body)

## Context

The helpers that run the `gh` CLI, choose the GitHub host for a request, and apply the public-GitHub token override lived in the workflow compiler package (`pkg/workflow/github_cli.go`). Action pin resolution, action advisory lookups, commit reachability checks, repository feature validation, and CLI commands also call these helpers. Without a separate package, each of them would have to import the whole workflow compiler.

The forces are:

- Code outside the compiler must reuse the `gh` helpers without importing the compiler.
- Host selection and token handling must not change. CLI callers must keep selecting the same host and credentials.
- A request aimed at public github.com must keep its public credentials even if the process-wide CLI default later switches to an enterprise host. The PR body gives a lookup started against public GitHub as the example.
- Concurrent compiler workers share a terminal, so their progress spinners are suppressed while timing and stderr details are kept.
- The WASM build cannot run `gh`, so it needs stubs.

The PR body reports that all 382 workflow locks stayed in sync and 56 raw compiler outputs matched `main`. These results are author-reported and were not re-run for this ADR.

## Decision

Move the `gh` helpers into a new package, `pkg/workflow/ghcli`. The package owns:

- **Command builders and run helpers:** `ExecGH`, `ExecGHContext`, the `RunGH*` family, `SetGHHostEnv`, `ForceGHHostEnv`, `ForceGitHubComGHEnv` and its context variant, and `EnrichGHError`.
- **Host selection:** `DefaultHost`, `SetDefaultGHHost`, `RequestHost`, and `GitHubCLIHost`. `RequestHost` uses `GH_HOST` first, then the request-bound host, then the CLI default.
- **Request host binding:** `WithHost` binds the request's default host in the context, including an empty value. A request bound to public github.com does not inherit a later CLI default.
- **Token override:** the `GH_AW_GITHUB_COM_TOKEN` constant (`GitHubComTokenEnvVar`).
- **WASM stubs:** `ghcli/github_cli_wasm.go`.

The `pkg/workflow` package keeps forwarding functions for every exported helper (`github_cli_compat.go`, `github_cli_compat_native.go`, `github_cli_compat_wasm.go`), so existing CLI callers do not change. The compiler's own `runMetadataGH` wrapper stays in `pkg/workflow`. It uses the no-spinner variant when a worker is attached. Action pin code now calls `ghcli.RequestHost` and disables the hardcoded pin fallback for non-github.com hosts, as before.

## Alternatives Considered

1. **Keep the helpers in `pkg/workflow` and import the compiler from other packages.** Rejected. This is the dependency the PR removes: every consumer would depend on the whole compiler package.
2. **Move the helpers and update every caller to `ghcli`, removing the forwarders.** Not chosen for this PR. It would change every CLI caller, and the PR keeps the existing entry points. Issue #90348 lists caller migration as out of scope, so the forwarders can be removed later.
3. **Keep the process-wide CLI default as the fallback for every request.** This is the behavior before the PR. Rejected for public-host requests. The `TestCompilerPublicHostSurvivesCLIDefaultChange` test in the PR documents that a lookup inheriting the enterprise default would discard the public token.

## Consequences

Positive:

- Action pin resolution, advisory lookups, and commit reachability checks import `pkg/workflow/ghcli` and no longer need the compiler package.
- A public-host lookup keeps its host and token after the CLI default changes, as covered by the new compiler test.
- Existing `pkg/workflow` callers compile unchanged through the forwarding functions.

Negative:

- The forwarding layer duplicates the `gh` API across three `github_cli_compat*.go` files, which must be maintained until callers migrate.
- Several helpers are renamed and exported (for example `getDefaultGHHost` becomes `DefaultHost` and `enrichGHError` becomes `EnrichGHError`). This enlarges the public surface of the new package.
- WASM stubs must stay in sync in `ghcli/github_cli_wasm.go` and `pkg/workflow/github_cli_compat_wasm.go`.
- The lock-file and WASM build results are author-reported and are not verified by this ADR.
