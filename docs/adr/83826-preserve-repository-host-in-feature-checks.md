# ADR-83826: Preserve the Repository Host in Repository Feature Checks

**Date:** 2026-12-03\
**Status:** Draft\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83826](https://github.com/github/gh-aw/pull/83826)

## Context

`validateRepositoryFeatures` in `pkg/workflow/repository_features_validation.go` decides whether discussions and issues are enabled when a workflow configures `create-discussion` or `create-issue`. It determines the target repository with `repository.Current()`, but the previous code kept only `owner/name` and discarded the host.

The REST and GraphQL clients that follow were built with `api.ClientOptions` and no `Host`. On a GitHub Enterprise Server (GHES) remote, the probe could therefore query the default host (`github.com`) instead of the repository's host. The result could be a false "discussions disabled" or "issues disabled" answer, or a lookup against the wrong repository.

The in-process caches (`repositoryFeaturesCache` and `repositoryFeaturesLoggedCache`) were keyed only by `owner/name`. Two repositories with the same name on different hosts would share one cached result.

Issue #83773 (a go-fan review of `go-gh`) flagged this as a possible gap that needed verification.

The forces are:

- Feature probes must query the host that owns the repository.
- Cached results must not cross hosts.
- The change should be small and should not rework the validation flow or the public call signatures used by existing tests.
- The validator must still tolerate environments without a git remote, as it does today.

## Decision

Carry the host from `repository.Current()` through the feature-check path:

- Add a `currentRepository{name, host}` value. `getCurrentRepositoryDetails()` returns it, and the existing `getCurrentRepository()` returns only the name for compatibility.
- Build REST and GraphQL clients through `repositoryFeaturesClientOptions(host)`, which sets `api.ClientOptions.Host` and keeps the existing cache settings.
- Key the in-process feature cache with `repositoryFeaturesCacheKey(repo, host)`, which is `host + "\x00" + repo`.
- Keep the host-less wrappers (`checkRepositoryHasIssues`, `checkRepositoryHasDiscussionsUncached`, and similar) as thin delegates with an empty host. Existing callers and tests keep working, and an empty host keeps the default-host behaviour.
- Cover the change with `repository_features_validation_host_test.go`. The tests use a recording `RoundTripper` to assert the request host and check that cache keys differ across hosts.

## Alternatives Considered

1. **Rely on the ambient default host (`GH_HOST` or the gh config default).** This needs no code change. It is wrong for a multi-host setup in which the compiled workflow's repository is on a different host from the default. It was rejected because it keeps the bug in exactly the case this change targets.
2. **Pass a full resolved repository struct through the whole validation call chain.** This is cleaner in the long run, but it changes several signatures and their tests. It was rejected as too large for a targeted fix. The current approach gets the same host correctness with a narrower diff.
3. **Route feature probes through the shared `githubapi.ClientOptions` helper.** The go-fan review notes that this helper is the intended single source for Host and Timeout. Adopting it here would be consistent, but it would widen the change to a separate consistency refactor. It remains a possible follow-up.
4. **Build explicit `https://{host}/api/...` endpoints by hand.** This would avoid relying on the client's host option. It duplicates the transport logic the go-gh client already provides, and it bypasses the client's auth and cache handling.

## Consequences

Positive:

- Discussion and issue probes query the repository's own host, which fixes the GHES misdirection.
- Cache entries are isolated by host, so same-named repositories on different hosts cannot share a result.
- The host-propagation behaviour now has a regression test that does not need live credentials.
- Existing host-less callers and tests keep their behaviour without modification.

Negative:

- Two code paths now exist: host-aware functions used by production validation, and host-less wrappers that pass an empty host. Future contributors must know which one to call.
- The fix depends on `repository.Current()` returning the correct `Host`. Unusual remote or `GH_REPO` configurations are not covered by the new tests.
- The new tests exercise the client with a stub transport. They do not run an end-to-end check against a live GHES instance.
