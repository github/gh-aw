# ADR-90932: Share Markdown and Resource Content Scanning Through a Standalone Package

**Date**: 2026-12-20
**Status**: Draft
**PR**: [#90932](https://github.com/github/gh-aw/pull/90932)
**Issue**: [#90921](https://github.com/github/gh-aw/issues/90921)

## Context

Markdown and resource security checks lived in `pkg/workflow`, next to the workflow compiler. The CLI paths that add, try, and update workflows (`pkg/cli/add_workflow_content.go`, `pkg/cli/trial_repository.go`, `pkg/cli/update_manifest.go`, `pkg/cli/update_workflows.go`) reached these checks only through the compiler package. Testing a scanning rule therefore required loading workflow settings and compiler code.

The issue asks for the same checks to be reusable by the CLI and compiler, testable without a workflow build, and unchanged in behavior. Finding order, categories, severity, line numbers, and excerpts must not change. A Markdown finding after a header must still point to the original file line. A JavaScript resource must still get Unicode checks without being treated as rendered Markdown.

Unknown: this ADR does not record a prior design discussion beyond the linked issue.

## Decision

Move the content scanning logic into a new package, `pkg/workflow/contentscan`. The package accepts supplied Markdown text or resource bytes and returns ordered findings. It does not read files and does not decide whether content is accepted.

- `contentscan.ScanMarkdownSecurity` scans Markdown, skipping frontmatter while keeping original line numbers.
- `contentscan.ScanResourceSecurity` applies only Unicode checks to non-Markdown resources. Invalid UTF-8 returns no findings.
- `SecurityFinding.ToFinding` converts a finding to the shared `scanfindings.Finding` type at high severity, column 1.
- File access, rejection decisions, and message formatting stay with the callers (the compiler and CLI).
- The `pkg/workflow` package keeps its original Go API as wrappers that delegate to `contentscan`.

The PR body and `pkg/workflow/README.md` describe these contracts. The change does not alter which content is allowed.

## Alternatives Considered

1. **Keep scanners in `pkg/workflow` and have the CLI import the compiler package.** This is the status quo. It keeps the code in one place but requires loading compiler code to test a scanning rule, which the issue rules out.
2. **Duplicate the checks in the CLI.** This would give the CLI its own package without touching the compiler. It was rejected because the two copies would drift and the same content could be accepted by one path and rejected by the other.
3. **Move file reading and accept/reject decisions into the scanner package.** This would make the scanner a complete gate. It was rejected because the issue requires file access and rejection decisions to stay with the callers.

## Consequences

### Positive

- The scanner can be tested with supplied bytes or strings, without loading the compiler or workflow settings.
- The CLI and the compiler call one implementation, so rules cannot drift between them.
- The input and output contracts are explicit and documented in `pkg/workflow/README.md`.

### Negative

- During the transition, two Go surfaces exist: the original `pkg/workflow` wrappers and the new `contentscan` API. Both must be maintained until the wrappers are removed.
- The new package adds an import path and a moved set of roughly 850 lines plus tests. Reviewers must confirm that the moved logic is unchanged, which relies on the moved tests.
- Whether every call site outside the changed files has been migrated is not verified from the PR evidence alone.
