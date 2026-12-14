# Pin compiler output across file, string, and verification hosts with an offline golden contract

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88374](https://github.com/github/gh-aw/pull/88374)
- **Issue:** [#88366](https://github.com/github/gh-aw/issues/88366)

## Context

The compiler has three entry points, and each applies a different output policy:

- file compilation (`CompileWorkflow`) writes the `.lock.yml` file;
- in-memory string compilation (`ParseWorkflowString` followed by `CompileToYAML`) writes nothing;
- protected verification (`CompileAuthorizationSnapshot`) returns output without writing a lock file.

Existing checks each cover only part of this surface, as issue #88366 describes:

- repository-wide recompilation covers only the CLI file path;
- browser and Wasm golden tests normalize firewall configuration payloads, container digests, and compiler versions;
- Actions YAML round-trip tests re-emit existing lock files instead of regenerating bytes from source workflows.

No single offline check compares the three entry points on fixed inputs or verifies which of them write to disk.

Constraints:

- The hosts intentionally differ in policy, so their outputs cannot be required to match byte for byte.
- Firewall payloads and container digests must be compared without normalization.
- The suite must run offline and deterministically.

## Decision

1. **Fixed corpus.** `pkg/workflow/compiler_host_contract_test.go` defines four fixtures: an imported custom engine, a reusable `workflow_call` with a required secret, staged safe outputs, and an invalid `dispatch-workflow` configuration.
2. **Per-host contracts.** Each fixture runs through the file, string, and verification hosts. For each host, the golden file `pkg/workflow/testdata/TestCompilerHostContract.golden` records stderr, ordered diagnostics, and error text, plus a SHA-256 of the emitted YAML.
3. **Filesystem contract.** The test snapshots the workflow tree before and after each compile. Only a successful file compilation may add a lock file, and the test checks the resulting tree exactly.
4. **Pinned, offline inputs.** The clock is fixed to 2026-01-01 UTC, the repository slug is `example/project`, the shared action resolver and import cache are local-only, and prior manifests are seeded. The file host receives a fixed release metadata response; the other hosts skip that lookup. The test re-executes itself with a cleared environment (empty `PATH`, `TZ=UTC`, `NO_COLOR=1`, `GH_HOST=github.com`) and replaces `http.DefaultTransport` so that any unexpected network request fails.
5. **Refresh rule.** The golden file is refreshed only with `-update`, and only after a reviewer has checked that the compiler change is intended.

## Alternatives Considered

- **Extend the normalized browser and Wasm goldens.** Rejected. Normalizing firewall payloads and digests is the gap this decision closes, so adding fields there would keep the same blind spot.
- **Require identical output on all three hosts.** Rejected. Issue #88366 lists this as a non-goal, and the hosts' policies differ. Only the file host writes a lock file.
- **Store full YAML snapshots inline.** Rejected. Full snapshots would be impractical to review, so the golden stores hashes.
- **Rely on `make recompile` lock-file diffs.** Rejected. That check covers only the file path and does not exercise the string or verification hosts.

## Consequences

Positive:

- Byte-level changes to firewall configuration, container digests, inline prompts, and runtime pins fail the test. Reordered diagnostics for the invalid fixture also fail it.
- Unexpected filesystem writes and unexpected network requests fail the test on every host.
- The suite runs offline with pinned inputs, so results do not depend on the developer's machine or network.

Negative:

- Each intentional compiler change that alters emitted YAML requires a `-update` refresh and a review of the golden diff.
- The golden stores only SHA-256 digests of the YAML. A changed hash shows that bytes changed but not what changed, so a reviewer must regenerate the output locally to inspect it.
- Engine release metadata is stubbed. The golden records the offline `engine.cooldown` warning for the copilot fixtures on the string and verification hosts, so the online cooldown validation path is not exercised here.
- The child-process wrapper's environment list must stay in sync with any new environment variable that affects compilation.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
