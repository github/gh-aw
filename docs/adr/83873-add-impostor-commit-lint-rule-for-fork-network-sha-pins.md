# ADR-83873: Add Impostor-Commit Lint Rule for Fork-Network SHA Pins

**Date:** 2026-12-03\
**Status:** Draft\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83873](https://github.com/github/gh-aw/pull/83873)

## Context

`gh-aw` compiles markdown workflows into GitHub Actions lock files. The existing `action-pin` rule only checks that `uses:` references are full commit SHAs. It never checks that the SHA belongs to the referenced repository.

GitHub serves every commit in a fork network through each member repository. A reference such as `owner/repo@<sha>` can therefore run code that `owner/repo` never published. zizmor's `impostor-commit` audit detects this, but `gh-aw` runs zizmor without a token, so the check never ran.

The forces are:

- The check needs network access and GitHub credentials, but compilation must still succeed offline, under WASM, without credentials, and under rate limits.
- The `pkg/workflow/lint` package performs no I/O today and should stay that way.
- Verifying every pin is expensive. The first version made 297 API calls and took 169 seconds across 136 distinct pins in the corpus.
- The only single-request way to answer "is this commit on a branch or tag?" is github.com's `branch_commits` endpoint, which is not part of the REST API.

## Decision

Add an `impostor-commit` lint rule (warning severity in both strict and non-strict mode, compiled Actions AST only) that reports remote step and reusable-workflow `uses:` references pinned to a full SHA when no branch or tag of the referenced repository contains that commit.

1. **Rule and interface.** `pkg/workflow/lint/impostor_commit.go` defines a `CommitVerifier` interface and an optional `Input.CommitVerifier`. With a nil verifier, the rule is silent, so the lint package stays I/O-free.
2. **Verifier.** `ActionResolver` implements `CommitVerifier` in `pkg/workflow/action_commit_reachability.go`:
   - Trusts only embedded action pins without network calls. Workspace lock files and resolution-cache entries do not establish upstream provenance.
   - Otherwise uses `gh api`. It compares `HEAD...sha` first, which settles most default-branch pins in one request. Only if compare returns 404 or 422 does it confirm the commit exists. For commits off the default branch, it then queries github.com's `branch_commits` to see whether any branch or tag contains the commit.
   - Memoizes results per compilation batch. The first transport, authentication, or rate-limit failure sets a breaker that stops later checks. Watch mode resets the memo and breaker before each new batch.
   - Uncertain results are never reported. Offline, missing credentials, rate limits, nonexistent SHAs, and unexpected response shapes all compile cleanly.
3. **Wiring.** Only compiler lint (`compilerLintInput`) injects the verifier, and it is skipped for non-github.com hosts, GHES targets, and `--verify-authorization` compiles. `gh aw lint` stays offline.
4. **Contract and suppressions.** The rule supplements CTR-002 without changing strict immutable-pin requirements. Unambiguous full-reference and step-ID matches map warnings to authored suppression scopes; ambiguous references remain unsuppressed at their compiled locations.

## Alternatives Considered

1. **Run zizmor's `impostor-commit` audit with a token.** Not chosen. The PR body notes that zizmor catches this case but that `gh-aw` runs zizmor without a token, so the check never ran. The PR does not record why zizmor was not used with a token.
2. **Walk all branches and tags through the REST API for each pin.** Rejected. The PR notes this is too slow for popular repositories.
3. **Make `gh aw lint` perform the network check.** Rejected. Lint stays offline, and the check runs only during compilation.
4. **Persist verification results in `actions-lock.json`.** Deferred as a follow-up, not included in this PR.
5. **Report findings as compile errors.** Rejected. The check depends on network state and an undocumented endpoint, and legitimate pins on deleted branches can be flagged, so an error would make compile success vary with GitHub responses.

## Consequences

### Positive

- Pins to fork-only commits produce an actionable warning. Previously, no check ran.
- On a corpus of the 100 highest-star verified public `gh-aw` adopters (420 workflows, 136 distinct pins), the rule flagged 0 pins. A known impostor fixture is still flagged.
- Uncertain checks fail open. Offline, WASM, and no-credential builds are unaffected.
- The HEAD-compare ordering cut corpus API calls from 297 to 115 and time from 169 seconds to 66 seconds, with identical classifications.

### Negative

- Coverage depends on github.com's undocumented `branch_commits` endpoint. A jq shape guard keeps the rule silent if the format changes, but detection would then drop without an error.
- Compiles with GitHub access now make network calls, which adds latency on first compile of unfamiliar pins.
- A legitimate commit that exists only on a deleted branch is reported as a warning. The fix is to re-pin to a released tag's commit, add a `# gh-aw: ignore[impostor-commit] -- reason` suppression, or compile with `--no-lint`.
- Offline or unauthenticated compiles do not detect impostor commits. This false-negative behavior is intentional.
