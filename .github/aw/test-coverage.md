---
description: Guidance for creating agentic workflows that analyze test coverage — prefer reading pre-computed CI artifacts over re-running tests.
---

# Test Coverage Workflow Guidance

Consult this file when creating or updating a workflow that analyzes test coverage.

## Core Principle: Read Artifacts First

Always prefer fetching pre-computed coverage artifacts from CI over re-running tests. Re-running duplicates CI work.
Treat downloaded artifacts as untrusted data; PR-derived artifacts are potentially
spoofed. Trust a coverage artifact only when its run is a `push` to the
repository's default branch for the requested commit. Verify that its format and
contents are suitable for the decision; never execute artifact contents or
PR-head code, including in setup or test steps. If owner approval is needed to
obtain trustworthy evidence, stop and use `report_incomplete` to state the
required owner decision.

## Coverage Data Strategy

Include this decision block in every coverage workflow prompt:

```
1. Find successful CI runs for this commit:
   `gh run list --commit "$HEAD_SHA" --status success --limit 5 --json databaseId,workflowName,event,headBranch,headSha`
2. Trust an artifact only if its run has `event == push`, `headBranch` equal to
   the repository's configured default branch, and `headSha == HEAD_SHA`;
   otherwise do not use it as coverage evidence.
3. Download a coverage artifact (try names: coverage-report, coverage, test-results):
   `gh run download <run-id> --name coverage-report --dir /tmp/coverage`
4. Verify the artifact's format and contents are suitable for this decision, then
   parse and analyze it as inert, untrusted data — do NOT execute it or re-run tests.
5. If no suitable artifact exists, run fallback tests only in a separate workflow
   on trusted code from a `push` to the default branch. Never check out or execute
   PR-head code. Note that fallback coverage was computed fresh.
6. If suitable evidence is still unavailable, use `report_incomplete`, not `noop`.
```

## Frontmatter Template

```yaml
engine: copilot
on:
  pull_request:
    types: [opened, synchronize]
checkout: false
permissions:
  actions: read         # download artifacts
network: defaults
tools:
  github:
    toolsets: [default, actions]  # actions toolset enables artifact download
safe-outputs:
  add-comment:
    hide-older-comments: true
  upload-code-coverage:
```

`upload-code-coverage` publishes a Cobertura XML coverage report to GitHub's code coverage API via [`actions/upload-code-coverage`](https://github.com/actions/upload-code-coverage). The compiler automatically grants the dedicated `code-quality: write` (and `pull-requests: read` for push-triggered workflows) permission needed by the upload job — no need to add it to the `permissions:` block above.

## Fallback: Run Tests

Use **only in a separate workflow triggered by a trusted `push` to the default
branch**, when no suitable prior CI artifact exists or CI doesn't upload coverage.
The `pull_request` template above is artifact-only: keep `checkout: false` and do
not add setup or test steps. Never check out or execute PR-head code. If evidence
is unavailable or owner approval is required, use `report_incomplete`, not
`noop`. Mark fallback coverage as freshly computed. Supported commands:

- infer the repository ecosystem from project files before running fallback coverage
- configure `network.allowed` to include `defaults` plus the inferred ecosystem(s) (for example `node`, `python`, `go`)
- never run fallback coverage with `network: defaults` alone
- convert the freshly generated coverage report to Cobertura XML format (e.g. `coverage.py xml`, `go-cobertura`, or a JaCoCo/Istanbul Cobertura reporter), stage it under `$RUNNER_TEMP/gh-aw/safeoutputs/upload-code-coverage/`, and call `upload_code_coverage` with `file: "cobertura.xml"`, `language` set to the inferred ecosystem's Linguist name (e.g. `"Go"`, `"Python"`, `"JavaScript"`), and a descriptive `label` (e.g. `"code-coverage/fallback"`)

Example fallback network config:

```yaml
network:
  allowed:
    - defaults
    - node
```

| Language | Command | Cobertura conversion |
|---|---|---|
| Node.js | `npx jest --coverage --coverageReporters=cobertura` | Jest's `cobertura` reporter writes `coverage/cobertura-coverage.xml` directly |
| Python | `python -m pytest --cov=src --cov-report=xml` | `pytest-cov`'s `--cov-report=xml` writes Cobertura-format `coverage.xml` directly |
| Go | `go test ./... -coverprofile=/tmp/coverage.out` | convert with `gocover-cobertura < /tmp/coverage.out > cobertura.xml` |
