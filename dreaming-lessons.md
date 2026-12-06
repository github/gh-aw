# Git Simulator Lessons

Derived view built from `git-sim-strategies.md` and `git-sim-state.json`. Re-verified 2026-12-06 at commit 87000e3 after producer hashes changed: cells 220-223 (2026-12-01) are `error` with the 216-219 harness signature. Every citation was re-located; line numbers drift per checkout. Classifications:

- **code-verified**: current repository code shows the behavior.
- **measured**: a simulator measurement that this review did not reproduce.
- **conflict**: records disagree; unresolved.
- **policy**: an operational constraint, not a software behavior.
- **correction**: a location or citation fix.

Only code-verified lessons are actionable. None of them currently produces a configuration signal.

### Lesson 1

**Title:** create-pull-request allows one successful call per run by default
- **Scope:** create-pull-request without an explicit `max`, in one workflow run. The simulator config (`.github/workflows/daily-safeoutputs-git-simulator.md:147-158`) sets no `max` on create-pull-request. Its `max: 10` (line 144) belongs to create-issue.
- **Evidence:** when `max` is unset the compiler sets 1 (`pkg/workflow/create_pull_request.go:224-226`). `enforcePerTypeMax` throws `E002 ... limit reached` once the count reaches the explicit max that `getExplicitMax` reads from the tool config (`actions/setup/js/safe_outputs_handlers.cjs:464-476`, `:488-495`). The simulator recorded three of four parallel create_pull_request calls failing this way on 2026-08-10 (idx 196, 197, 199).
- **Citations:** `pkg/workflow/create_pull_request.go:224-226`; `actions/setup/js/safe_outputs_handlers.cjs:495`.
- **Caveats:** a quota rejection, not a patch-size or git-size failure. The per-cell fan-out spends the single slot; this does not show the cells' configurations are broken. The serialization of the compiled max into the handler's tool config was not traced in this run.
- **Classification:** code-verified boundary; not a configuration outcome.

### Lesson 2

**Title:** max-patch-files defaults to 100; exactly 100 files is accepted
- **Scope:** create-pull-request patch file count under the default configuration.
- **Evidence:** `MAX_FILES = 100` (`actions/setup/js/create_pull_request.cjs:526`). The check at `:607` rejects only when `fileCount > limit`, so 100 files pass and 101 fail. The config value is read at `:776`. The simulator sets `max-patch-files: 200` (`.github/workflows/daily-safeoutputs-git-simulator.md:157`), so its batch=100 cells are not at the cap.
- **Citations:** `actions/setup/js/create_pull_request.cjs:526`; `actions/setup/js/create_pull_request.cjs:607`; `actions/setup/js/create_pull_request.cjs:776`; `.github/aw/safe-outputs-runtime.md:274`.
- **Caveats:** push-to-pull-request-branch has a separate "exceeds max-patch-files" check, whose test expectation is at `actions/setup/js/push_signed_commits.test.cjs:3069` (file hash unchanged since the manifest). That push boundary was not re-read here. This closes the open ">" versus ">=" question for create-pull-request only.
- **Classification:** code-verified.

### Lesson 3

**Title:** max-patch-size defaults to 4096 KB; the simulator overrides it to 5120 KB
- **Scope:** create-pull-request and push-to-pull-request-branch size caps.
- **Evidence:** the default is 4096 KB in the global config (`pkg/workflow/safe_outputs_config_global.go:101`) and in the handler registry for both tools (`pkg/workflow/safe_outputs_handler_registry_pull_requests.go:11` for push, `:366` for create-pull-request). The simulator sets `max-patch-size: 5120` on both (`.github/workflows/daily-safeoutputs-git-simulator.md:156` and `:168`).
- **Citations:** `pkg/workflow/safe_outputs_config_global.go:101`; `pkg/workflow/safe_outputs_handler_registry_pull_requests.go:366`; `.github/workflows/daily-safeoutputs-git-simulator.md:156`; `.github/workflows/daily-safeoutputs-git-simulator.md:168`.
- **Caveats:** headroom figures are measured, not reproduced. The 2026-11-30 and 2026-12-01 records compare against the 4096 KB default, not the simulator's 5120 KB cap. Measure format-patch output, not the raw payload.
- **Classification:** code-verified for the default and the override; headroom figures are measured.

### Lesson 4

**Title:** push-to-pull-request-branch cannot chain to a PR created in the same run
- **Scope:** push-to-pull-request-branch after create-pull-request in the same run (simulator ahead and diverged cells).
- **Evidence:** incremental patch generation needs a PR-head baseline present before the agent runs. The same-repository fallback uses only a pre-fetched local tracking ref and fails without fetching (`actions/setup/js/generate_git_patch.cjs:37`, `:327`; error text `:518`). The raw `pull_request_number` read is at `actions/setup/js/push_to_pull_request_branch.cjs:629` and `:897`. The push tool schema declares `pull_request_number` at `actions/setup/js/safe_outputs_tools.json:1537` (entry starts at `:1521`) with no temporary-ID property. The simulator's failures on 2026-08-11 (idx 201) and 2026-08-13 (idx 204) match this mechanism.
- **Citations:** `actions/setup/js/generate_git_patch.cjs:37`; `actions/setup/js/generate_git_patch.cjs:327`; `actions/setup/js/generate_git_patch.cjs:518`; `actions/setup/js/push_to_pull_request_branch.cjs:629`; `actions/setup/js/safe_outputs_tools.json:1537`.
- **Caveats:** the 2026-08-13 error text differs from current wording. The "DEFINITIVE" label rests on one run per cell; the code-level reason supports the conclusion. This is not a regression.
- **Classification:** code-verified mechanism. Not a retry target: measure ahead and diverged cells locally, and do not re-attempt same-run chaining.

### Lesson 5

**Title:** temporary_id echo: the recorded run conflicts with current code
- **Scope:** the `temporary_id` field on create-pull-request.
- **Evidence:** the simulator recorded on 2026-08-13 that `temporary_id` was not echoed back. Current generic handler code generates the ID and returns it in the success response when `temporary_id_field` is configured (`actions/setup/js/safe_outputs_handlers.cjs:695-696`, `:709`). Config generation copies the connector's `x-gh-aw-temporary-id` marker into `temporary_id_field` (`pkg/workflow/safe_outputs_config_generation.go:261-262`). Whether the 2026-08-13 run had it configured is not recorded.
- **Citations:** `actions/setup/js/safe_outputs_handlers.cjs:709`; `pkg/workflow/safe_outputs_config_generation.go:261-262`.
- **Caveats:** unresolved. Lesson 4 still blocks same-run chaining under either version. Do not act on either version until a run records its configuration.
- **Classification:** conflict.

### Lesson 6

**Title:** "No changes to commit" for simulated cells reflects handler workspace visibility
- **Scope:** create-pull-request and bundle generation for simulator repos outside the workspace.
- **Evidence:** cells 216-219 (2026-11-13) and 220-223 (2026-12-01) all returned `No changes to commit - no commits found`, and the state file records all eight as `error`. Bundle git commands take an explicit cwd option, then `GITHUB_WORKSPACE`, then `process.cwd()` (`actions/setup/js/generate_git_bundle.cjs:123`). The no-commits error is at `:576`. The handler changes process cwd only for a discovered checkout (`actions/setup/js/create_pull_request.cjs:1214-1216`). The simulator's commits live under `/tmp/gh-aw/agent/git-sim-*`, which none of these defaults reach.
- **Citations:** `actions/setup/js/generate_git_bundle.cjs:123`; `actions/setup/js/generate_git_bundle.cjs:576`; `actions/setup/js/create_pull_request.cjs:1214-1216`.
- **Caveats:** the 2026-12-01 record says it tried the default and a scratch working directory, but not which mechanism. The lines above do not tie the agent's shell cwd to the handler. Attribution is consistent with code, not reproduced; the producer's re-test advice is not a requirement.
- **Classification:** harness limitation; consistent with code; not reproduced. None of the eight cells is a configuration outcome.

### Lesson 7

**Title:** local sizing is measurement, not safe-output verification
- **Scope:** any "pass" that rests only on local git measurement, with no real safe-output response.
- **Evidence:** a 2026-08-10 review found that earlier passes may have been recorded from local measurement alone. The tool response carries `result` plus patch and bundle metadata (`actions/setup/js/safe_outputs_handlers.cjs:1297-1306`). The simulator's size laws (header per file, same-file re-append up to about 3x, merge-message topic leak, two- versus three-dot polarity) were not reproduced here. The 2026-11-30 record has local measurements only.
- **Citations:** `actions/setup/js/safe_outputs_handlers.cjs:1297-1306`.
- **Caveats:** the 2026-08-10 doubt about early cells is unresolved. Treat the size laws as hypotheses to re-measure, not as caps.
- **Classification:** measured (size laws); the evidence rule is code-verified.

### Lesson 8

**Title:** the tested map mixes two conventions
- **Scope:** the `tested` map in `git-sim-state.json` and cell selection in the simulator workflow.
- **Evidence:** the workflow defines `tested` as outcome `pass|fail|error|rejected` (`.github/workflows/daily-safeoutputs-git-simulator.md:261`) and skips listed cells (`:316`). Its Phase 1 result schema lists `timeout` (`:388`), which the `tested` definition omits. The state file keeps only non-pass outcomes (13 entries out of 224 recorded cells) and treats a missing entry below `next_index` as pass. The state file and the strategy log label cell 204 differently ("error" versus "push failed"). Both describe the same failed push; not re-checked this run.
- **Citations:** `.github/workflows/daily-safeoutputs-git-simulator.md:261`; `.github/workflows/daily-safeoutputs-git-simulator.md:316`; `.github/workflows/daily-safeoutputs-git-simulator.md:388`.
- **Caveats:** a missing entry is not a verified pass for the safe-output dimension (Lesson 7). The regression refill (fewer than four untested cells) is not near: 224 of 3600 cells are recorded. Eight of the 13 entries are harness errors (Lesson 6).
- **Classification:** conflict in the producer's convention; not product behavior.

### Lesson 9

**Title:** real safe-output probes need explicit authorization
- **Scope:** the simulator's real create-pull-request, push, and create-issue calls against github/gh-aw.
- **Evidence:** the producer log records that the simulator halted real probing from 2026-08-16 through 2026-11-08, citing the outer safe-outputs policy against placeholder probes. The 2026-11-11 run withheld safe outputs. The 2026-11-13 and 2026-12-01 create_pull_request attempts returned no-change errors without creating PRs (Lesson 6). Escalation #74693 was recorded as open with no comments on 2026-11-08; not re-checked. The safe-output block sets no `target-repo` (`.github/workflows/daily-safeoutputs-git-simulator.md:139-168`).
- **Citations:** `.github/workflows/daily-safeoutputs-git-simulator.md:139-168`.
- **Caveats:** an operational constraint, not a software behavior. It must not produce cell outcomes or signals. The halt narrative is producer text; the workflow file does not state it.
- **Classification:** policy.

### Lesson 10

**Title:** producer citations are stale; re-locate before use
- **Scope:** file and line references in `git-sim-strategies.md`, in the locations recorded by earlier ledger notes, and in this view.
- **Evidence:** re-checked 2026-12-06 at commit 87000e3. Since 2026-11-29 the E002 text moved from :491 to :495, the default max from :218 to :224-226, the temporary-ID echo from :705 to :709, the simulator's `max-patch-files` from :153-155 to :157, and `compiler_types.go` grew from 111 to 112 lines. `safe_outputs_config.go`, `handler_registry.go`, and `.claude/agents/config-simulator.md` remain absent. Anchor strings are more stable than line numbers.
- **Citations:** `pkg/workflow/compiler_types.go:1-112`; `.github/aw/safe-outputs-runtime.md:274`; `pkg/workflow/safe_outputs_config_global.go:101`.
- **Caveats:** only the paths and lines listed here were checked at 87000e3. Ledger location notes are time-scoped: each is correct only at its own commit.
- **Classification:** correction (verified for the listed paths at 87000e3).
