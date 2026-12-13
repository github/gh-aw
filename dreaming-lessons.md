# Git Simulator Lessons

Derived view built from `git-sim-strategies.md` and `git-sim-state.json`. Re-verified 2026-12-13 at commit dc0b1fc; producer hashes unchanged since 2026-12-06. Eight of 13 cited repository files changed after 87000e3, so anchors were re-located and claims depending on moved code re-read.

Classifications: **code-verified** (current code shows it), **measured** (not reproduced), **conflict** (records disagree), **policy** (operational constraint), **correction** (location fix). Only code-verified lessons are actionable. None currently produces a configuration signal.

### Lesson 1

**Title:** create-pull-request allows one successful call per run by default
- **Scope:** create-pull-request without an explicit `max`, in one workflow run. The simulator config (`.github/workflows/daily-safeoutputs-git-simulator.md:147-158`) sets no `max` on create-pull-request. Its `max: 10` (line 144) belongs to create-issue.
- **Evidence:** the compiler sets `max` to 1 when unset (`pkg/workflow/create_pull_request.go:225-226`). The handler config emits it as an integer (`pkg/workflow/safe_outputs_handler_registry_pull_requests.go:279`). `getExplicitMax` reads it (`actions/setup/js/safe_outputs_handlers.cjs:464-478`), and `enforcePerTypeMax` throws `E002 ... limit reached` on the next call (`actions/setup/js/safe_outputs_handlers.cjs:488-495`). The 2026-08-10 simulator run lost three of four parallel calls this way (idx 196, 197, 199).
- **Citations:** `pkg/workflow/create_pull_request.go:225-226`; `pkg/workflow/safe_outputs_handler_registry_pull_requests.go:279`; `actions/setup/js/safe_outputs_handlers.cjs:495`.
- **Caveats:** a quota rejection, not a patch-size or git-size failure. The per-cell fan-out spends the single slot; this does not show the cells' configurations are broken. The 2026-08-10 run's configuration is not recorded.
- **Classification:** code-verified boundary; not a configuration outcome.

### Lesson 2

**Title:** max-patch-files defaults to 100; exactly 100 files is accepted
- **Scope:** create-pull-request patch file count under the default configuration.
- **Evidence:** `MAX_FILES = 100` (`actions/setup/js/create_pull_request.cjs:527`). The check at `:608` rejects only when `fileCount > limit`, so 100 files pass and 101 fail. The config value is read at `:780`. The simulator sets `max-patch-files: 200` (`.github/workflows/daily-safeoutputs-git-simulator.md:157`), so its batch=100 cells are not at the cap.
- **Citations:** `actions/setup/js/create_pull_request.cjs:527`; `actions/setup/js/create_pull_request.cjs:608`; `actions/setup/js/create_pull_request.cjs:780`; `.github/aw/safe-outputs-runtime.md:274`.
- **Caveats:** push-to-pull-request-branch has a separate "exceeds max-patch-files" check. Only its test expectation was re-checked, at `actions/setup/js/push_signed_commits.test.cjs:3069`; the push code was not re-read. This closes the ">" versus ">=" question for create-pull-request only.
- **Classification:** code-verified.

### Lesson 3

**Title:** max-patch-size defaults to 4096 KB; the simulator overrides it to 5120 KB
- **Scope:** create-pull-request and push-to-pull-request-branch size caps.
- **Evidence:** the default is 4096 KB in the global config (`pkg/workflow/safe_outputs_config_global.go:101`) and in the handler registry for both tools (`pkg/workflow/safe_outputs_handler_registry_pull_requests.go:11` for push, `:368` for create-pull-request). The simulator sets `max-patch-size: 5120` on both (`.github/workflows/daily-safeoutputs-git-simulator.md:156` and `:168`).
- **Citations:** `pkg/workflow/safe_outputs_config_global.go:101`; `pkg/workflow/safe_outputs_handler_registry_pull_requests.go:368`; `.github/workflows/daily-safeoutputs-git-simulator.md:156`; `.github/workflows/daily-safeoutputs-git-simulator.md:168`.
- **Caveats:** headroom figures are measured, not reproduced. The 2026-11-30 and 2026-12-01 records compare against the 4096 KB default, not the simulator's 5120 KB cap. Measure format-patch output, not the raw payload.
- **Classification:** code-verified for the default and the override; headroom figures are measured.

### Lesson 4

**Title:** push-to-pull-request-branch cannot chain to a PR created in the same run
- **Scope:** push-to-pull-request-branch after create-pull-request in the same run (simulator ahead and diverged cells).
- **Evidence:** incremental patch generation needs a PR-head baseline present before the agent runs. The same-repository fallback uses only a pre-fetched local tracking ref and fails without fetching (`actions/setup/js/generate_git_patch.cjs:322-330`). The missing-baseline message is at `actions/setup/js/generate_git_patch.cjs:36-37` and is returned at `:519`. The raw `pull_request_number` read is at `actions/setup/js/push_to_pull_request_branch.cjs:629` and `:898`. The push schema's `pull_request_number` (`actions/setup/js/safe_outputs_tools.json:1537`) has no temporary-ID property. The simulator's failures on 2026-08-11 (idx 201) and 2026-08-13 (idx 204) match this mechanism.
- **Citations:** `actions/setup/js/generate_git_patch.cjs:36-37`; `actions/setup/js/generate_git_patch.cjs:322-330`; `actions/setup/js/generate_git_patch.cjs:519`; `actions/setup/js/push_to_pull_request_branch.cjs:629`; `actions/setup/js/push_to_pull_request_branch.cjs:898`; `actions/setup/js/safe_outputs_tools.json:1537`.
- **Caveats:** the 2026-08-13 error text differs from current wording. The "DEFINITIVE" label rests on one run per cell; the code-level reason supports the conclusion. A newer explicit PR-head baseline (`actions/setup/js/generate_git_patch.cjs:300-313`) is set up before the agent runs; this review did not trace whether it can see a PR created during the run.
- **Classification:** code-verified mechanism. Not a retry target: measure ahead and diverged cells locally, and do not re-attempt same-run chaining.

### Lesson 5

**Title:** temporary_id echo: the recorded run conflicts with current code
- **Scope:** the `temporary_id` field on create-pull-request.
- **Evidence:** the simulator recorded on 2026-08-13 that `temporary_id` was not echoed back. Current generic handler code generates the ID when `temporary_id_field` is configured (`actions/setup/js/safe_outputs_handlers.cjs:699-700`) and returns it in the success response (`actions/setup/js/safe_outputs_handlers.cjs:713`). Config generation copies the connector's `x-gh-aw-temporary-id` marker into `temporary_id_field` (`pkg/workflow/safe_outputs_config_generation.go:261-262`). Whether the 2026-08-13 run had it configured is not recorded.
- **Citations:** `actions/setup/js/safe_outputs_handlers.cjs:699-700`; `actions/setup/js/safe_outputs_handlers.cjs:713`; `pkg/workflow/safe_outputs_config_generation.go:261-262`.
- **Caveats:** unresolved. Lesson 4 still blocks same-run chaining under either version. Do not act on either version until a run records its configuration.
- **Classification:** conflict.

### Lesson 6

**Title:** "No changes to commit" for simulated cells reflects handler workspace visibility
- **Scope:** create-pull-request and bundle generation for simulator repos outside the workspace.
- **Evidence:** cells 216-219 (2026-11-13) and 220-223 (2026-12-01) all returned `No changes to commit - no commits found`, and the state file records all eight as `error`. Bundle git commands take an explicit cwd option, then `GITHUB_WORKSPACE`, then `process.cwd()` (`actions/setup/js/generate_git_bundle.cjs:122`). The no-commits return is at `:575`. The handler changes process cwd only for a discovered checkout (`actions/setup/js/create_pull_request.cjs:1221-1225`). Simulator commits under `/tmp/gh-aw/agent/git-sim-*` are unreachable from these defaults.
- **Citations:** `actions/setup/js/generate_git_bundle.cjs:122`; `actions/setup/js/generate_git_bundle.cjs:575`; `actions/setup/js/create_pull_request.cjs:1221-1225`.
- **Caveats:** the 2026-12-01 record tried the default and a scratch cwd, not which mechanism. The lines above do not tie the agent's shell cwd to the handler.
- **Classification:** harness limitation; consistent with code; not reproduced. None of the eight cells is a configuration outcome.

### Lesson 7

**Title:** local sizing is measurement, not safe-output verification
- **Scope:** any "pass" that rests only on local git measurement, with no real safe-output response.
- **Evidence:** a 2026-08-10 review found that earlier passes may have been recorded from local measurement alone. The success response carries `result` plus patch and bundle metadata (`actions/setup/js/safe_outputs_handlers.cjs:1326-1335`). The simulator's size laws were not reproduced here. The 2026-11-30 record has local measurements only.
- **Citations:** `actions/setup/js/safe_outputs_handlers.cjs:1326-1335`.
- **Caveats:** the 2026-08-10 doubt about early cells is unresolved. Treat the size laws as hypotheses to re-measure, not as caps.
- **Classification:** measured (size laws); the evidence rule is code-verified.

### Lesson 8

**Title:** the tested map mixes two conventions
- **Scope:** the `tested` map in `git-sim-state.json` and cell selection in the simulator workflow.
- **Evidence:** the workflow defines `tested` as outcome `pass|fail|error|rejected` (`.github/workflows/daily-safeoutputs-git-simulator.md:262`) and skips listed cells (`:317`). Its Phase 1 result schema lists `timeout` (`:389`), which the `tested` definition omits. The state file keeps only non-pass outcomes (13 entries out of 224 recorded cells) and treats a missing entry below `next_index` as pass. The state file and the strategy log label cell 204 differently ("error" versus "push failed"); both describe the same failed push, not re-checked this run.
- **Citations:** `.github/workflows/daily-safeoutputs-git-simulator.md:262`; `.github/workflows/daily-safeoutputs-git-simulator.md:317`; `.github/workflows/daily-safeoutputs-git-simulator.md:389`.
- **Caveats:** a missing entry is not a verified pass for the safe-output dimension (Lesson 7). Regression refill is not near: 224 of 3600 cells are recorded. Eight of the 13 entries are harness errors (Lesson 6).
- **Classification:** conflict in the producer's convention; not product behavior.

### Lesson 9

**Title:** real safe-output probes need explicit authorization
- **Scope:** the simulator's real create-pull-request, push, and create-issue calls against github/gh-aw.
- **Evidence:** the producer log records that the simulator halted real probing from 2026-08-16 through 2026-11-08, citing the outer safe-outputs policy against placeholder probes. The 2026-11-13 and 2026-12-01 create_pull_request attempts returned no-change errors without creating PRs (Lesson 6). Escalation #74693 was recorded as open with no comments on 2026-11-08; not re-checked. The safe-output block sets no `target-repo` (`.github/workflows/daily-safeoutputs-git-simulator.md:139-168`).
- **Citations:** `.github/workflows/daily-safeoutputs-git-simulator.md:139-168`.
- **Caveats:** an operational constraint, not a software behavior. It must not produce cell outcomes or signals. The halt narrative is producer text; the workflow file does not state it.
- **Classification:** policy.

### Lesson 10

**Title:** producer citations are stale; re-locate before use
- **Scope:** file and line references in `git-sim-strategies.md`, in earlier ledger notes, and in this view.
- **Evidence:** re-checked 2026-12-13 at dc0b1fc. Lessons 1-9 use dc0b1fc locations; 87000e3 locations are retired. `safe_outputs_handlers.cjs:1297-1306`, cited earlier for response metadata, is an error path; the metadata is at `:1326-1335`. The `compiler_types.go:1-112` anchor is retired (now 178 lines; unused). Absent at dc0b1fc: `pkg/workflow/safe_outputs_config.go`, `pkg/workflow/handler_registry.go`, `.claude/agents/config-simulator.md`.
- **Citations:** `pkg/workflow/safe_outputs_config_global.go:101`; `.github/aw/safe-outputs-runtime.md:274`.
- **Caveats:** only the paths and lines listed here were checked at dc0b1fc. Ledger location notes are time-scoped: each is correct only at its own commit. Anchor strings are more stable than line numbers.
- **Classification:** correction (verified for the listed paths at dc0b1fc).
