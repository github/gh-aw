# ADR-83554: Add a Report-Only Instruction Auditor Workflow

**Date:** 2026-12-03\
**Status:** Draft\
**Deciders:** pelikhan (PR author)\
**Pull Request:** [#83554](https://github.com/github/gh-aw/pull/83554)

## Context

Agent instructions in this repository are executable policy. They include workflow Markdown, `AGENTS.md`, `CLAUDE.md`, `.github/copilot-instructions.md`, `.github/instructions/`, skill `SKILL.md` files, and the `.github/aw/` guidance. Contradictions, ambiguous rules, references to unavailable tools, missing validation, and missing stop conditions in these files currently surface only when an agent run misbehaves.

The PR adds `.github/workflows/instruction-auditor.md` with the audit contract as an inline `instruction-auditor` skill, its compiled lock file, Go boundary tests, and a scenario fixture. The forces are:

- Audited files and their examples are untrusted data. The auditor must not execute them or the candidate checks it generates.
- The reSHARMA/InstructGuard (ContextCov) project offers a useful mapping shape for candidate checks. Its generator executes generated Python during validation, and its AST and import-graph analyzers cover JS, TS, and Python but not Go. This repository is primarily Go.
- Findings are advisory. They must not gate merges or edit instructions automatically.
- Each PR open or ready-for-review event runs an agent and consumes AI credits. Repeated runs for the same revision must not create repeated issues.
- Coverage is bounded by document count and input size. Large changes can only be partly audited.
- Live workflow behavior and the scenario evaluations have not been run yet, according to the PR body.

## Decision

Add a report-only agentic workflow that runs on PR `opened` and `ready_for_review` events, and on manual dispatch with an optional `pr_number`.

- **Read-only execution.** The workflow has `contents`, `issues`, and `pull-requests` set to `read`, with no checkout (`checkout: false`) and `network.allowed: []`. Repository reads go through `gh-proxy`. Bash is limited to `gh api`, `gh pr view`, `gh issue list`, `gh issue view`, `jq`, `sha256sum`, and `safeoutputs`.
- **Engine and inference.** Uses Pi with GitHub inference (`model-provider: github` and `copilot-requests: write`).
- **ContextCov shape, no ContextCov runtime.** Candidate checks are exported as inert JSON strings in `candidate.mapping.json`, with `audit.json` and a `README.md`. Every candidate is labelled `UNEXECUTED / NOT VALIDATED / NOT ENFORCING`. Unsupported or insufficient-context candidates have empty strategies.
- **Bounded scope.** Each run covers at most 40 documents, 2 MiB of input, 20 findings, and 10 candidates. Omitted or unreadable paths are recorded, and coverage is marked `partial`.
- **Deduplicated publication through safe outputs.** The scope key is `pr:<number>` or `repository`. The workflow searches for an existing issue with a `[instruction-audit] ` title prefix, the exact `instruction-auditor:<scope-key>` marker, a `github-actions[bot]` author, and the `gh-aw-workflow-id: instruction-auditor` marker. It creates at most one issue or updates that issue's island with `replace-island`. It uploads at most one artifact (1 MiB, 7-day retention, restricted to `output/instruction-audit/**`). It does `noop` when the revision and fingerprint match a verified report, and `report_incomplete` when required evidence is unavailable.
- **Go boundary tests.** `pkg/workflow/instruction_auditor_workflow_test.go` asserts the tool allowlist, the publication limits, the compiled concurrency and permissions, and that the scenario fixture covers every eval.

Go structural checks stay with the native Go analyzers. The PR does not promise Go import-graph checks.

## Alternatives Considered

1. **Adopt the upstream ContextCov runtime directly.** Rejected. Its generator executes generated Python during validation, which conflicts with the contract's no-execution boundary. Its analyzers also do not cover Go.
2. **Make the audit a blocking merge gate.** Rejected. The contract states that findings are not enforcement gates and do not modify instructions. Blocking would also turn model-generated, nondeterministic output into a merge condition before its accuracy is measured.
3. **Deterministic-only checks (no agent).** Not chosen in this PR. Deterministic checks are cheaper and repeatable, but they cannot detect semantic contradictions or ambiguity in prose. Not evidenced in the PR: whether this option was evaluated in detail.

## Consequences

**Positive:**

- Instruction conflicts surface on PRs with exact quotes, blob SHAs, and line ranges, so reviewers can check them quickly.
- Audited content and candidate checks are never executed. The agent job holds no write permissions, and the network allowlist is empty.
- Deduplication and the revision/fingerprint check keep one issue per scope and prevent repeat runs for identical audits.
- The Go boundary tests lock in the tool, publication, and concurrency settings, so a regression in those boundaries fails the build.

**Negative:**

- Findings come from a model and are nondeterministic. Each finding needs human review.
- Candidate checks are unvalidated. Moving any of them toward enforcement needs a separate decision.
- The coverage caps mean large PRs get only partial audits. The workflow discloses this, but it does not fix it.
- Each eligible PR event consumes AI credits, and the path filter covers only the listed globs.
- Live runs and the six scenario evaluations have not been executed, so the behavior is unverified.
- The generated lock file adds review burden.
- Artifacts expire after 7 days.

**Open items (not inferable from current evidence):**

- The planned timeline for any enforcement mode.
- Results from the first live dispatch and from the scenario evaluations.
