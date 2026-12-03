# ADR-83875: Add known-vulnerable-actions Lint Rule

**Date:** 2026-12-03\
**Status:** Accepted\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83875](https://github.com/github/gh-aw/pull/83875)

## Context

gh-aw compiles markdown workflows into GitHub Actions lock files that pin `uses:` references to versions or commit SHAs. Nothing in gh-aw compares those pins against GitHub Security Advisories. zizmor's online `known-vulnerable-actions` audit would cover this, but it runs without a token and therefore never runs. A workflow that pins a compromised release, such as `tj-actions/changed-files` <= 45.0.7 (GHSA-mrrh-fwg8-r2c3), compiles without any warning.

The forces are:

- Advisory data exists only in the github.com Advisory Database. An accurate check needs network access and authentication, but compilation must still work offline and in air-gapped environments.
- SHA-pinned references carry no version in the `uses:` line. The version must come from a `# vX.Y.Z` comment or the `actions-lock.json` cache, and floating tags cannot be matched precisely.
- Per-repository REST lookups are slow and rate-limit sensitive. A self-scan made 27 REST calls over about 10 seconds, and a public corpus run made 31.
- On GHE.com, `GH_TOKEN` and `GITHUB_TOKEN` are tenant credentials. On GHES, `gh` reads `GH_ENTERPRISE_TOKEN` for the instance, but the Actions runner's `GITHUB_TOKEN` is an instance token. Enterprise credentials should not be sent to github.com.
- Lint rules run over both the Actions and AW ASTs and must stay deterministic and testable without network access.

## Decision

Add an opt-in built-in lint rule, `known-vulnerable-actions`, that flags `uses:` references whose resolved version falls inside an active advisory range.

1. **The rule is pure.** The rule in `pkg/workflow/lint/known_vulnerable_actions.go` reads a precomputed `Input.ActionAdvisories` index and makes no network calls. It does nothing when no index is supplied.
2. **The index is built separately.** `ActionAdvisoryChecker` in `pkg/workflow/action_advisories.go` builds the index. It issues one batched GraphQL `securityVulnerabilities(ecosystem: ACTIONS)` query per 100 packages (`action_advisories_graphql.go`) and falls back to `gh api /advisories?ecosystem=actions&affects=<owner/repo>` per repository. Results are cached in memory for the process.
3. **The check is opt-in.** It runs only with `gh aw compile --validate` and `gh aw lint --advisories`. A failed lookup prints one warning, skips the remaining lookups, and lets compilation succeed. A connectivity failure (timeout, DNS, refused connection) in the batched query stops lookups immediately instead of retrying over REST; authentication and GraphQL-specific failures fall back to REST.
4. **Version resolution is conservative.** A precise `vX.Y.Z` ref is used directly. A SHA pin uses a precise `# vX.Y.Z` comment on any occurrence, or the `actions-lock.json` entry. Floating tags, branches, and SHAs without a known version are skipped rather than guessed.
5. **Severity and output.** Critical and high advisories are errors, and medium and low advisories are warnings. Each `uses` site gets one finding that names every affecting advisory and recommends the lowest first patched version that no active advisory range for the action contains; when none exists, the finding asks the user to review the advisories. Ranges that cannot be evaluated are reported as incomplete checks rather than silently skipped. Ownership is decided per use site: compiled sites that match an authored reference keep their severity, and the remaining sites that gh-aw recorded or that match its built-in pins are warnings that ask the user to upgrade gh-aw.
6. **Enterprise hosts.** Advisory lookups and action pin resolution go through `ForceGitHubComGHEnv`. `GH_AW_GITHUB_COM_TOKEN` takes precedence on every host. On `*.ghe.com` and GHES hosts, `GH_TOKEN` and `GITHUB_TOKEN` are treated as enterprise credentials and are not sent to github.com. Otherwise users supply github.com credentials with `gh auth login --hostname github.com`. Without github.com credentials, lookups are anonymous: REST advisory lookups still work, and GraphQL batching falls back to REST.

## Alternatives Considered

1. **Rely on zizmor's online `known-vulnerable-actions` audit.** Rejected. It runs without a token, so the check never runs, and gh-aw would keep compiling vulnerable pins silently.
2. **Let the lint rule query advisories directly.** Rejected. A rule that performs network calls is harder to test and breaks the offline lint path. Injecting a precomputed index keeps the rule deterministic, and tests can exercise matching without the network.
3. **Run the check on every compile by default.** Not chosen. Default compilation would then depend on network access and github.com authentication. The opt-in `--validate` gate already covers action SHA validation, so the advisory check joins it there.
4. **Per-repository REST lookups only.** Kept only as the fallback. GraphQL batching reduced the self-scan from 27 REST calls taking about 10 seconds to one GraphQL call taking about 0.5 seconds. GraphQL requires authentication, so REST remains the anonymous path.

## Consequences

Positive:

- Compromised pins such as `tj-actions/changed-files` <= 45.0.7 are reported at compile or lint time, with the first patched version and an advisory link.
- The rule stays offline and deterministic, and its tests run against a precomputed index.
- Batched lookups make about one advisory request per compile or lint run for a typical repository, which keeps rate-limit exposure low.
- Air-gapped and unauthenticated runs still complete, with a single warning.

Negative:

- Coverage is partial. Floating tags, branches, and SHA pins without a precise version are skipped and receive no advisory check.
- GraphQL requires authentication. Unauthenticated runs use the slower REST fallback, which is limited to 60 requests per hour.
- The cache is in memory only, so every run queries again.
- On GHE.com and GHES, `GH_TOKEN` and `GITHUB_TOKEN` are no longer sent to github.com. This changes pin-resolution behavior for anyone who relied on it, and those users may need to set `GH_AW_GITHUB_COM_TOKEN`.
- An instance-local action that shares an `owner/repo` name with a github.com action inherits that action's advisories.
- `--no-lint` also disables the check, because it runs in the compiled-workflow lint step.
- Ownership of compiled sites is a heuristic. When an authored step and a generated step resolve to the same pin, both keep error severity, and generated pins introduced by a newer `actions-lock.json` entry are not recognized as generated.
- Not yet tested against a real GHES or GHE.com instance.
