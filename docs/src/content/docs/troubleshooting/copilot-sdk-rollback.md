---
title: How to roll back the Copilot SDK runtime
description: Restore and verify a paired Copilot SDK and CLI version in a nonproduction workflow.
---

Copilot SDK mode requires a compatible SDK/CLI pair. Do not roll back only the CLI to the CLI-only default or change `engine.version` without restoring the matching SDK package.

## Version pairs

| State | npm SDK | Copilot CLI | Evidence |
|---|---:|---:|---|
| Current | `2.0.16` | `1.0.129` | The defaults in `pkg/constants/version_constants.go`; the CLI checksum is pinned there. |
| Pre-upgrade rollback candidate | `2.0.0` | `1.0.113` | The pair pinned at [`0bb1901`](https://github.com/github/gh-aw/tree/0bb1901d038e35639c79210bc65fca7c7a126752) before [#93539](https://github.com/github/gh-aw/pull/93539); the SDK's [`cliVersion.ts`](https://github.com/microsoft/copilot-sdk/blob/v2.0.0/nodejs/src/cliVersion.ts) also pairs `2.0.0` with `1.0.113`. |

The pre-upgrade pair is a rollback candidate, not evidence that a restore drill has passed. The general CLI-only default (`1.0.115`) is not the SDK companion version.

## Restore the pair

Prepare a reviewed rollback change against the pre-upgrade pins. Restore both SDK npm projects (`actions/setup/copilot-sdk/node` and `actions/setup/copilot-sdk/typescript`), including their lockfiles, and set `DefaultCopilotSDKNPMVersion`, `DefaultCopilotSDKNPMCLIVersion`, and `DefaultCopilotSDKNPMCLIChecksumsSHA256` in `pkg/constants/version_constants.go` to the values from `0bb1901`. Preserve unrelated changes in that constants file. The old CLI checksum is `854036b59b745d4f4b44a169327ffc0eab007f39e74b3dc3670f4d609a6c1072`; keep it paired with CLI `1.0.113`.

Build and recompile the affected workflows, then review the diff to confirm the SDK package, lockfile, CLI version, and checksum all agree. Run the focused constants and driver tests before merging:

```sh
make build && make recompile
go test ./pkg/constants
npm --prefix actions/setup/js run test:js -- copilot_sdk_session.test.cjs copilot_sdk_driver.test.cjs
```

Do not modify a published workflow or runner in place to bypass the reviewed pins.

## Maintainer-approved nonproduction drill

The SDK/CLI upgrade was authored and merged by [@SivaKesava1](https://github.com/SivaKesava1). Ask them to confirm ownership of the SDK runtime drill; this page does not itself assign or record maintainer approval. Escalate to [@dsyme](https://github.com/dsyme) if the restored pair will not start, recovery or terminal output is not observable, or the issue SLA slips.

Use an isolated, nonproduction workflow with no production credentials or write targets. First run the current pair, then run the reviewed rollback change. Record the run URL and elapsed time from the SDK driver's startup attempt to successful session startup for each pair. A startup failure is a failed drill; do not infer success from a successful compile or install step.

For the rollback run, inspect the persisted native Copilot session log (the `usage/aw_session.jsonl` artifact) and confirm any eligible empty, truncated final reply produces at most one `output_token_recovery: attempted` record and one terminal outcome (`completed`, `truncated`, or `failed`). An `attempted` record without an outcome is not a completed recovery. When recovery completes, verify the expected terminal safe output appears once and the workflow succeeds. When recovery is truncated or fails, verify the workflow does not report success without terminal output. If the run does not exercise the eligible truncation condition, record recovery as **not exercised** rather than passing the telemetry check. The Copilot SDK driver specification describes the conditions and automated coverage in [Output-Token Exhaustion Tests](/gh-aw/specs/copilot-sdk-driver-specification/#816-output-token-exhaustion-tests).

Record the drill results in the issue or its linked operational report:

| Pair | Run | Time to successful session startup | Recovery telemetry | Terminal safe output | Result |
|---|---|---:|---|---|---|
| `2.0.16` / `1.0.129` | — | — | — | — | Not run |
| `2.0.0` / `1.0.113` | — | — | — | — | Not run |

No maintainer-approved live restore drill is recorded here. Automated tests and the prior pin history are not substitutes for that operational evidence.
