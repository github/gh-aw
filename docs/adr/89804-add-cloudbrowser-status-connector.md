# ADR-89804: Add Cloudbrowser Browser Status Connector

- **Status:** Draft
- **Deciders:** Not recorded (PR author: pelikhan)
- **Date:** 2026-12-17
- **PR:** [#89804](https://github.com/github/gh-aw/pull/89804)
- **Issue:** [#88752](https://github.com/github/gh-aw/issues/88752)

## Context

UI smoke-test operators own cloud browsers and need to know whether an approved Cloudbrowser browser is `running` or `paused` before investigating a failed test. The PR body and the linked issue both state that `running` does not establish CDP connectivity, Chrome acceptance, or test-site health, so the read must not be treated as a health signal.

The existing declarative connector framework already supplies the pieces this read needs: an agent-phase bearer credential, an import-time resource grant, a fixed request shape, response projection, and an untrusted-result marker. Cloudbrowser's API token scope (`rest:read`) covers the whole provider workspace, not individual browsers, so any browser-level restriction has to be enforced by this repository's workflow grant. The PR does not include a live provider request, so the provider response contract is taken from the documentation and mocked tests only.

## Decision

Add an experimental, declarative Cloudbrowser connector that exposes one read-only tool, `get_browser_status`, backed by a single HTTPS `GET https://cloudbrowser.tv/api/v1/browsers/{browser}`.

1. Importing the connector selects nothing. A workflow must select `get-browser-status` explicitly and list the exact approved browser IDs in its `browsers` grant.
2. The host validates the `br_` plus 32 lowercase hex shape and the exact grant before it resolves the token or sends any request.
3. The response must contain a string `id` equal to the requested ID and a string `status`. Otherwise the call fails. Only `browser-id` and `status` are projected to the agent, with a response cap of 32 KiB.
4. No browser listing, start, stop, attach, or other provider write is exposed. The example workflow uses `noop` as its only safe output and disables the generic GitHub, bash, edit, and CLI tools.

## Alternatives Considered

- **Native per-provider integration (Go or JavaScript adapter).** Rejected for this read. It would duplicate the credential, grant, and projection logic that the declarative connector framework already provides, and it would move this provider out of the shared contract that the other connectors use.
- **Expose a broader Cloudbrowser surface (browser listing, lifecycle actions, or attach).** Rejected. The smoke-test preflight only needs the status of one known browser. Listing or lifecycle actions would add provider write paths and wider data exposure that the PR does not need.
- **Rely on provider-side per-browser token scoping.** Not available from the current evidence. The PR states that `rest:read` covers the provider workspace, so the only browser-level restriction is the local grant. If Cloudbrowser later offers narrower token scopes, this decision should be revisited.

## Consequences

**Positive**

- The reader has one fixed GET, one exact grant, one response-identity check, and a two-field projection. Invalid IDs and ungranted IDs fail before credential resolution or HTTP, which the mocked tests cover.
- The example workflow has no provider write path, and the shared connector fixtures assert that it selects no write effect.
- The connector reuses the shared declarative framework, so other connectors and the documentation follow the same review path.

**Negative**

- The stored token has workspace-wide `rest:read` scope. Only the local grant limits which browsers the workflow can query, so the token itself carries more reach than the workflow needs.
- The connector is experimental. Live provider behavior, token validity, and the real response shape are unverified because the PR contains no live request.
- A `running` status is not evidence of a usable browser, so consumers may misread it as a health pass. The documentation and example body say this, but the connector cannot enforce it.
- The workflow must add `cloudbrowser.tv` to `network.allowed`, which widens the egress allowlist for each consumer that adopts the connector.

---

*Drafted by the Design Decision Gate from PR #89804 evidence. Status remains Draft until the PR author reviews it.*
