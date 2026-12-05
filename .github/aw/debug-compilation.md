---
description: Compile gh-aw workflow fixes safely, including without Docker, and report diagnostic results without claiming live execution.
disable-model-invocation: true
---

# Compile a Workflow Fix Without Running It

Route for compile-only validation and diagnostic-lock inspection.
Recommend `gh aw compile WORKFLOW --dry-run` as the first test of workflow changes.
Read the [shared strategy](debug-agentic-workflow.md) before commands or edits.
The [branch-dispatch security gate](debug-security-review.md) is not required
for compile-only validation.
A run URL does not turn compile-only work into an audit or rerun.
Run failures: use [the scenario index](debug-scenarios.md).

## Development Compilation

Agent runs these checks. `--dry-run` must emit locks; it cannot combine with
`--no-emit`. Before compiling in the current checkout, snapshot contents
and existence of compiler-writable files, including user edits and untracked
files. Keep diagnostic outputs in session artifacts. Restore only this
invocation's generated changes and known new files; never reset the worktree or
overwrite concurrent edits. Unclear ownership: stop and report the conflict.
Restoration does not bypass findings.

```bash
gh aw compile WORKFLOW --dry-run
# Only when the user explicitly accepts experimental-feature notices:
gh aw compile WORKFLOW --dry-run --allow-experimental
# Optional reviewed test environment:
gh aw compile WORKFLOW --dry-run --environment gh-aw-debug
# Additional source validation; does not run scanners:
gh aw validate WORKFLOW
# Optional scanners on the emitted dry-run lock file, when Docker is available:
gh aw compile WORKFLOW --dry-run --zizmor --actionlint --poutine
```

Docker-based scanners and `--validate-images` are opt-in, not dry-run gate
requirements. Run zizmor, actionlint and poutine when possible; report unavailable
checks as unverified, not passed. Without Docker, use a native `shellcheck` binary
for required run-step linting. Enabled scanners scan existing on-disk locks
before compilation, then compare finding identities and occurrence counts with
the emitted diagnostic locks under the same result filters. Existing and added
medium-or-higher or unclassified findings fail. Low/informational findings
stay visible, nonblocking. Zizmor's `secrets-outside-env` is excluded from
dry-run results (repository/organization secrets are common in agentic workflows);
ordinary compilation is unchanged. No existing lock: all actionable findings
are added. Baseline = pre-compilation on-disk state, not a Git diff;
never overwrite a baseline to conceal regressions. Execution/parsing failures
in either scan stay fatal.

Built-in experimental-feature notices are low-severity, nonblocking, counted in
the dry-run summary; `--allow-experimental` records explicit acknowledgement.
Fatal: validation errors, unclassified compiler warnings, model-inventory failures,
built-in Actions/AW AST lint findings, scanner execution/parsing failures.
Neither this policy nor acknowledgement grants live execution or
policy-installation authorization.

Built-in AST lint runs on every compile, before zizmor/actionlint/poutine and
before lock emission; it is separate from those opt-in scanners. `--no-lint`
disables it but is rejected with `--dry-run`, so dry-run diagnostics always
include lint findings: fix them, not advisory. `add`, `update`, and `validate`
also lint when they recompile; they do not expose `--no-lint`.

`validate` uses `--no-emit`, which skips zizmor, actionlint and poutine. Only the
scanner-enabled compile command above runs them; a passing `validate` does not
establish scanner coverage.

`--environment` replaces every lock-file job's environment, including approval,
custom and framework jobs. Review changed protections before live testing.
Reusable-workflow caller jobs cannot declare environments, so the override fails
rather than skipping them; review callees separately without it.

`--dry-run` effects:
- Stages safe outputs; disables compiler-managed GitHub mutations: push jobs,
  memory/cache persistence, reusable safe-output calls, work-queue operations,
  reactions, status/failure comments and issues, label removal, issue locking.
- Authored custom jobs and custom safe-output jobs become disabled,
  credential-free placeholders; step-level staging overrides and
  `secrets: inherit` cannot reactivate them. Declared output names remain but
  are empty; dependent jobs may skip. Reusable output bindings and self-hosted
  runner policy stay valid without original executable targets or
  matrix-dependent runner expressions.
- Authored `steps` and `post-steps` are accepted, but their code and credentials
  are omitted before job construction and token wiring; separate dispatch cannot
  execute them. Review reduced setup/cleanup coverage. The agent and
  compiler-owned steps still execute on an authorized live test.
- Rejected, including from imports: other host steps (`pre-steps`,
  `pre-agent-steps`, `on.steps`, safe-output/threat-detection/secret-masking
  steps, unsafe built-in job overrides), custom MCP servers, `mcp-scripts`,
  custom safe-output scripts/actions, authored OIDC permissions (including
  safe-output permissions). Compiler-owned pull-request stack gates stay enabled.
  Remove those declarations from a separate diagnostic workflow; there is no unsafe dry-run override.
- Compiler-generated connector safe-output handlers are accepted with forced
  staging and no connector write credentials, even with `staged: false`. This
  does not permit authored safe-output scripts or custom MCP servers.
- Diagnostics, summaries and run artifacts remain. Omitted: `OTEL_*`,
  `GH_AW_OTLP_*`, `GITHUB_AW_OTEL_*`, `TRACEPARENT`, `TRACESTATE`, `BAGGAGE`,
  `CLAUDE_CODE_ENABLE_TELEMETRY` and automatic telemetry
  configuration/authentication.
- `aw_info.json` records `dry_run: true`.
- Daily credit accounting and ledger/app wiring are removed. Existing per-run
  caps/expressions stay; configured/imported daily limits replace an absent or
  disabled per-run cap, else the normal per-run default applies.
- Manual dispatch is enabled, existing inputs preserved, actor authorization
  narrowed to maintainer/admin roles without bot exemptions.

Review the emitted lock, not the previously published normal lock. If a live
test is permitted, upload and dispatch the exact reviewed revision; restoring
the normal lock before dispatch does not apply dry-run suppression to it.
Mutation logs: `DEBUG=workflow:compiler_development,cli:compile_development`;
they report changed fields/keys and forced flags without configuration values.
Compile text output reports excluded effects and scanner invocation coverage.
Report emitted artifact, outcome, checks run, material missing coverage;
say when no lock was emitted; never imply compilation executed the workflow.

<!-- instruction-prefix-end -->

`--json` adds a batch `workflow: "dry-run"` summary: `dry_run.gate` includes
workflow and batch failures; scanner statuses distinguish `passed`, `failed`
and `not_run`; each scanner's `differential` reports baseline, existing, added,
and ignored low-severity counts. A passed scanner gate is not a claim of zero findings.
The summary records `warning_baseline: "pre_compile_lock_files"`,
`minimum_severity: "medium"`, `ignored_scanner_rules`, and
`ignored_low_severity_warnings`. Model inventory refresh/collection warnings fail the dry-run
gate. Check the exit status and all results; preflight failures may emit no
summary. Passing coverage is not execution approval or per-image/script proof.

This is not a sandbox for arbitrary code. Agent shell commands, custom engine
execution, custom credentials, and compiler-managed OIDC integrations remain
unverified. Rejected declarations are not evidence that all other code is safe.
The runtime explicitly warns about this scope; review remaining side effects before
live testing, even after a successful dry-run compilation.

## User-Visible Dry-Run Result

After every dry-run attempt, always give the user one short result sentence
naming the emitted artifact, passed/failed/blocked/unavailable outcome, checks
actually run, and any material error, warning, or missing coverage. If no lock
was emitted, say so. Never describe unrequested or unavailable scanners as passed,
or imply that compilation executed the workflow or granted execution approval.
Keep this separate from the security-review result and include it in the handoff,
not only in logs or private artifacts.

Example: "Dry-run passed source validation, model checks, and shellcheck for the
telemetry-free emitted lock; no workflow was executed."
