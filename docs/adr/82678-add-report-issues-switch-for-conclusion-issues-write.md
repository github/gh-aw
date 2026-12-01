# ADR-82678: Add `report-issues` Switch to Remove Conclusion `issues: write`

**Date**: 2026-12-01
**Status**: Draft
**Deciders**: Unknown (not stated in the PR; to be confirmed by a maintainer)

---

### Context

In gh-aw v1.2.2, a diagnostic-only workflow that disables every visible issue-reporting option (`report-failure-as-issue`, `missing-tool`, `report-incomplete`, and `noop` issue reporting) still receives `issues: write` on the compiler-generated `conclusion` job (issue #80520). The cause is that failed-job reporting (`report-failed-jobs`) and threat-detection issue tracking (`threat-detection.report-as-issue`) are enabled by default and are independent of `report-failure-as-issue`. The compiler therefore keeps the grant even when no issue is created. The issue describes this as a least-privilege concern rather than an exploit.

Issue #80520 asks three questions: whether `issues: write` is intentionally required, whether a supported configuration removes it while keeping threat detection, and whether the compiler could omit it automatically. Before this PR, the only way to remove it was to set each default-on source to `false` individually. The compiler already omits the grant when no enabled feature requires it.

PR #82678 provides this evidence:

- `pkg/workflow/safe_outputs_config_types.go` adds `ReportIssues *bool`, parsed in `safe_outputs_config_global.go` and merged in `imports.go`.
- `pkg/workflow/notify_comment.go` adds `validateConclusionIssueReporting` (compile-time errors for incompatible features) and `withoutConclusionIssueReporting` (forces the individual reporting sources off for the conclusion job).
- `pkg/workflow/compiler_builtin_job_augmentation.go` rejects an explicit `jobs.conclusion.permissions` entry with `issues: write` when the switch is `false`.
- `pkg/workflow/jobs.go` annotates the generated `issues: write` line with the features that enable it.
- `pkg/parser/schemas/main_workflow_schema.json`, `docs/src/content/docs/reference/safe-outputs.md`, and `docs/src/content/docs/reference/threat-detection.md` document the new key.

The PR body still describes two per-feature opt-outs (`report-failed-jobs: false` and `threat-detection.report-as-issue: false`) and does not mention `report-issues`. The diff and the PR description therefore disagree on the recommended configuration.

### Decision

We add a boolean `safe-outputs.report-issues`, defaulting to `true`. When it is `false`:

1. The conclusion job forces failed-job reporting, failure-as-issue, missing-tool, incomplete, `noop`, and threat-detection issue reporting off.
2. The conclusion job omits `issues: write`. It keeps `actions: read` for job timing and still runs threat detection.
3. Features that need conclusion issue writes fail compilation with an explicit message: steering, issue-backed work queue workers, issue-writing status comments, reaction cleanup that requires `issues: write`, and explicit `jobs.conclusion.permissions` with `issues: write`. The compiler does not silently keep or drop the grant.

The default stays `true`, so existing workflows compile unchanged. The individual settings remain valid and continue to work as before.

### Alternatives Considered

1. **Document per-feature opt-outs only** (`report-failed-jobs: false` plus `threat-detection.report-as-issue: false`), as the PR body proposes. This adds no configuration surface. It requires users to know every conclusion-level source of issue writes, and a future reporting path would silently reintroduce the grant. This remains available as a documented route, but it is not the primary mechanism.
2. **Omit `issues: write` automatically when no reporting is enabled by default.** This would change behavior for existing workflows that rely on default-on failed-job and threat-detection issue reporting. It also gives users no explicit way to opt out.
3. **Disable threat detection to drop the grant.** This is rejected. Issue #80520 asks for a configuration that keeps threat detection, and removing the security scan would trade a least-privilege concern for a weaker security posture.

### Consequences

**Positive:**
- Diagnostic-only workflows can run a conclusion job with only `actions: read` while threat detection stays active.
- One key replaces several per-feature settings for this goal.
- Incompatible combinations fail at compile time rather than silently keeping or dropping `issues: write`.
- The generated `issues: write` line carries an inline comment that explains why the grant is present, which makes it visible in review.

**Negative:**
- A new public configuration key and schema entry must be kept in sync with the docs and the compiler.
- The aggregate switch overrides the individual settings. A user who sets `report-failed-jobs: true` while `report-issues: false` gets the override, which may be surprising.
- The PR body and the diff disagree about the recommended configuration until the PR description is updated.
- The PR changes 362 generated `.lock.yml` files under `.github/workflows`, which increases review size. Most of these changes are generated output.
