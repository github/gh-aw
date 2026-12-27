# Git Simulator Lessons

Derived view built from `git-sim-strategies.md` and `git-sim-state.json`. Re-verified 2026-12-27 at repository commit 35bed6a (shallow checkout); efdf771 and dc0b1fc anchors are retired. Producer hashes are unchanged.

Classifications: **code-verified** (current code shows it), **measured** (not reproduced), **conflict** (records disagree), **policy** (operational constraint), **correction** (location fix). Only code-verified lessons are actionable. None currently produces a configuration signal.

### Lesson 1

**Title:** create-pull-request allows one successful call per run by default
- **Scope:** create-pull-request without an explicit `max`, in one workflow run. The simulator config (`.github/workflows/daily-safeoutputs-git-simulator.md:147-158`) sets no `max` on create-pull-request. Its `max: 10` (line 144) belongs to create-issue.
- **Evidence:** parsing sets `max` to 1 when it is nil (`pkg/workflow/safeoutputs/create_pull_request.go:135-136`). The handler builder emits it (`pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go:441`; integer path `templatables.go:85-87`). `getExplicitMax` reads it (`actions/setup/js/safe_outputs_handlers.cjs:478-492`), and `enforcePerTypeMax` throws E002 on the next call (`:506-509`). The 2026-08-10 run lost three of four parallel calls this way (idx 196, 197, 199).
- **Citations:** `pkg/workflow/safeoutputs/create_pull_request.go:135-136`; `pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go:441`; `actions/setup/js/safe_outputs_handlers.cjs:506-509`.
- **Caveats:** the chain was read, not executed. This is a quota rejection, not a patch-size or git-size failure. It does not show the cells' configurations are broken. The 2026-08-10 configuration is not recorded.
- **Classification:** code-verified boundary; not a configuration outcome.

### Lesson 2

**Title:** max-patch-files defaults to 100; exactly 100 files is accepted
- **Scope:** create-pull-request patch file count, default configuration.
- **Evidence:** `const MAX_FILES = 100` (`actions/setup/js/create_pull_request.cjs:537`). The check at `:618` rejects only when `fileCount > limit`, so 100 files pass and 101 fail. The config value is read at `:779`. The simulator sets `max-patch-files: 200` (`.github/workflows/daily-safeoutputs-git-simulator.md:157`), so its batch=100 cells are not at the cap.
- **Citations:** `actions/setup/js/create_pull_request.cjs:537`; `actions/setup/js/create_pull_request.cjs:618`; `.github/aw/safe-outputs-runtime.md:274`.
- **Caveats:** push-to-pull-request-branch has a separate E003 "exceeds max-patch-files" message (`actions/setup/js/push_signed_commits.cjs:557`). Its comparison was not re-read; only its test expectation (`actions/setup/js/push_signed_commits.test.cjs:3487`) was. This closes the ">" versus ">=" question for create-pull-request only.
- **Classification:** code-verified.

### Lesson 3

**Title:** max-patch-size defaults to 4096 KB; the simulator overrides it to 5120 KB
- **Scope:** create-pull-request and push-to-pull-request-branch size caps.
- **Evidence:** the default is 4096 KB in the global config (`pkg/workflow/safe_outputs_config_global.go:103`) and in both handler builders: push at `pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go:107`, create-pull-request at `:535`. The simulator sets 5120 on both (`.github/workflows/daily-safeoutputs-git-simulator.md:156` and `:168`).
- **Citations:** `pkg/workflow/safe_outputs_config_global.go:103`; `pkg/workflow/safeoutputs/safe_outputs_handler_registry_pull_requests.go:535`; `.github/workflows/daily-safeoutputs-git-simulator.md:156`; `.github/workflows/daily-safeoutputs-git-simulator.md:168`.
- **Caveats:** headroom figures are measured, not reproduced. The 2026-11-30 and 2026-12-01 records compare against the 4096 KB default, not the simulator's 5120 KB cap. Measure format-patch output.
- **Classification:** code-verified for the default and the override; headroom figures are measured.

### Lesson 4

**Title:** push-to-pull-request-branch cannot chain to a PR created in the same run
- **Scope:** push-to-pull-request-branch after create-pull-request in the same run (simulator ahead and diverged cells).
- **Evidence:** incremental mode needs a PR-head baseline from before the agent runs. The same-repository fallback looks for a local `origin/<branch>` and fails without fetching (`actions/setup/js/generate_git_patch.cjs:355-361`; message `:39-40`). The push handler's baseline comes from `GH_AW_PR_HEAD_BASE_*` values (`actions/setup/js/safe_outputs_handlers.cjs:116`), is used only when the recorded PR number matches (`:138-142`), and is applied at `:1607`. The create-pull-request success response returns `result`, `patch`, and `bundle` only (`:1358-1368`), with no PR number. The raw `pull_request_number` reads are at `actions/setup/js/push_to_pull_request_branch.cjs:630` and `:896`. The push schema (`actions/setup/js/safe_outputs_tools.json:1564-1608`, property at `:1580`) has no temporary-ID property. The 2026-08-11 (idx 201) and 2026-08-13 (idx 204) failures match this.
- **Citations:** `actions/setup/js/generate_git_patch.cjs:355-361`; `actions/setup/js/safe_outputs_handlers.cjs:116`; `actions/setup/js/safe_outputs_handlers.cjs:1607`; `actions/setup/js/safe_outputs_tools.json:1580`.
- **Caveats:** the "DEFINITIVE" label rests on one run per cell; the code-level reason supports the conclusion. Who sets the `GH_AW_PR_HEAD_BASE_*` values, and when, was not traced. Treat a same-run baseline as unsupported.
- **Classification:** code-verified mechanism. Not a retry target: measure ahead and diverged cells locally, and do not re-attempt same-run chaining.

### Lesson 5

**Title:** create-pull-request responses do not echo temporary_id
- **Scope:** the `temporary_id` field on create-pull-request; replaces the earlier "conflict" framing.
- **Evidence:** create-pull-request is registered to its own handler (`actions/setup/js/safe_outputs_tools_loader.cjs:180` maps to `createPullRequestHandler`, `actions/setup/js/safe_outputs_handlers.cjs:918`), not the generic `defaultHandler`. Its only `temporary_id` use is the `require_temporary_id` check (`:951`), and its success responses (`:1158`, `:1358-1368`) omit the field. The generic echo (`:713`, `:728`, `:738`, driven by `temporary_id_field` from `pkg/workflow/safe_outputs_config_generation.go:196-197`) applies to `defaultHandler` tools. The 2026-08-13 record ("not echoed back") agrees with this code.
- **Citations:** `actions/setup/js/safe_outputs_tools_loader.cjs:180`; `actions/setup/js/safe_outputs_handlers.cjs:951`; `actions/setup/js/safe_outputs_handlers.cjs:1358-1368`.
- **Caveats:** this path does not read `temporary_id_field`, so the unrecorded 2026-08-13 configuration does not change the result. Same-run chaining stays closed (Lesson 4). The generic echo for other tools was not checked.
- **Classification:** code-verified for create-pull-request. The earlier conflict came from applying the generic echo to this tool.

### Lesson 6

**Title:** "No changes to commit" for simulated cells reflects handler workspace visibility
- **Scope:** create-pull-request and bundle generation for simulator repos outside the workspace.
- **Evidence:** cells 216-219 (2026-11-13) and 220-223 (2026-12-01) all returned `No changes to commit - no commits found`; the state file records all eight as `error`. Bundle git commands take an explicit cwd option, then `GITHUB_WORKSPACE`, then `process.cwd()` (`actions/setup/js/generate_git_bundle.cjs:123`). The no-commits return is at `:562-566`. The handler changes process cwd only for a discovered checkout (`actions/setup/js/create_pull_request.cjs:1276`, gated by `repoCwd` at `:1274`; checkout discovery at `:1212-1214`). Simulator commits under `/tmp/gh-aw/agent/git-sim-*` are unreachable from these defaults.
- **Citations:** `actions/setup/js/generate_git_bundle.cjs:123`; `actions/setup/js/generate_git_bundle.cjs:562-566`; `actions/setup/js/create_pull_request.cjs:1276`.
- **Caveats:** the 2026-12-01 record tried the default and a scratch cwd, not which mechanism. The lines above do not tie the agent's shell cwd to the handler.
- **Classification:** harness limitation; consistent with code; not reproduced. None of the eight cells is a configuration outcome.

### Lesson 7

**Title:** local sizing is measurement, not safe-output verification
- **Scope:** any "pass" that rests only on local git measurement, with no real safe-output response.
- **Evidence:** a 2026-08-10 review found that earlier passes may have been recorded from local measurement alone. The create-pull-request success response carries `result` plus patch and bundle paths and sizes (`actions/setup/js/safe_outputs_handlers.cjs:1358-1368`). It is not proof that a PR exists. The simulator's size laws were not reproduced here.
- **Citations:** `actions/setup/js/safe_outputs_handlers.cjs:1358-1368`.
- **Caveats:** the 2026-08-10 doubt about early cells is unresolved. Treat the size laws as hypotheses to re-measure, not as caps.
- **Classification:** measured (size laws); the evidence rule is code-verified.

### Lesson 8

**Title:** the tested map mixes two conventions
- **Scope:** the `tested` map in `git-sim-state.json` and cell selection in the simulator workflow.
- **Evidence:** the workflow defines `tested` as outcome `pass|fail|error|rejected` (`.github/workflows/daily-safeoutputs-git-simulator.md:261`) and skips listed cells (`:316`). Its Phase 1 result schema lists `timeout` (`:388`), which the `tested` definition omits. The state file keeps only non-pass outcomes (13 entries out of 224 recorded cells) and treats a missing entry below `next_index` as pass. The state file and log label cell 204 differently ("error" versus "push failed").
- **Citations:** `.github/workflows/daily-safeoutputs-git-simulator.md:261`; `.github/workflows/daily-safeoutputs-git-simulator.md:316`; `.github/workflows/daily-safeoutputs-git-simulator.md:388`.
- **Caveats:** a missing entry is not a verified pass for the safe-output dimension (Lesson 7). Regression refill is not near: 224 of 3600 cells are recorded. Eight of the 13 entries are harness errors (Lesson 6).
- **Classification:** conflict in the producer's convention; not product behavior.

### Lesson 9

**Title:** real safe-output probes need explicit authorization
- **Scope:** the simulator's real safe-output calls against github/gh-aw.
- **Evidence:** the producer log records that the simulator halted real probing from 2026-08-16 through 2026-11-08, citing the outer safe-outputs policy against placeholder probes. The 2026-11-13 and 2026-12-01 attempts created no PRs (Lesson 6). Escalation #74693 was recorded as open with no comments on 2026-11-08; not re-checked. The safe-output block sets no `target-repo` (`.github/workflows/daily-safeoutputs-git-simulator.md:139-168`).
- **Citations:** `.github/workflows/daily-safeoutputs-git-simulator.md:139-168`.
- **Caveats:** an operational constraint, not a software behavior. It must not produce cell outcomes or signals. The halt narrative is producer text; the workflow file does not state it.
- **Classification:** policy.

### Lesson 10

**Title:** producer citations are stale; re-locate before use
- **Scope:** file and line references in `git-sim-strategies.md`, in earlier ledger notes, and in this view.
- **Evidence:** Lessons 1-9 were re-located at 35bed6a. Efdf771 anchors are retired (`MAX_FILES` :536 is now :537; ldg-9673b728's registry anchor :440 is now :441). The create-pull-request default and both handler builders live under `pkg/workflow/safeoutputs/`; `pkg/workflow/create_pull_request.go` is a 49-line file without them. Absent at 35bed6a: `pkg/workflow/safe_outputs_handler_registry_pull_requests.go`, `pkg/workflow/handler_registry.go`, `.claude/agents/config-simulator.md`.
- **Citations:** `pkg/workflow/safe_outputs_config_global.go:103`; `.github/aw/safe-outputs-runtime.md:274`.
- **Caveats:** only the paths and lines listed here were checked at 35bed6a. Ledger location notes are time-scoped: each is correct only at its own commit. Anchor strings are more stable than line numbers.
- **Classification:** correction (verified for the listed paths at 35bed6a).
