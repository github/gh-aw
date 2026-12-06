# ADR-84924: Isolate Python Data-Processing Steps with Deny-All Step Network

**Date:** 2026-12-06\
**Status:** Proposed (PR review is separate)\
**Deciders:** [@pelikhan](https://github.com/pelikhan) (PR author; requested deny-all egress and an explicit environment allowlist)\
**Pull Request:** [#84924](https://github.com/github/gh-aw/pull/84924)

## Context

Several workflows use standard-library Python to process local files, such as checking results or writing audit metadata. The selected steps ran on the host with full egress despite needing no network access. The compiler already supports step-level Agent Workflow Firewall (AWF) policies on `run:` steps, so the change can isolate the local processing without affecting adjacent downloads and installs.

The previous sandboxed-step environment inherited host variables through `envAll` and excluded known sensitive names and bindings. That approach could classify workflow and job declarations but not arbitrary values written by earlier steps. The author's decision was to require explicit step-level bindings rather than rely on implicit inheritance and credential filtering.

## Decision

Use AWF for five local-only Python and verification steps. Set `network.allowed` to `[]`, the deny-all egress setting, in each step's `network:` mapping:

- `.github/workflows/daily-geo-optimizer.md`: "Write audit metadata" (`geo_audit` job)
- `.github/workflows/shared/token-telemetry-check.md`: "Assert agent_usage.json has non-zero token counts"
- `.github/workflows/smoke-langgraph.md`: "Verify LangGraph smoke evidence"
- `.github/workflows/smoke-mini-swe-agent.md`: "Verify mini-SWE-agent smoke evidence"
- `.github/workflows/static-analysis-report.md`: "Assert Grype image scan completeness"

For sandboxed `run:` steps, the [compiler](../../pkg/workflow/sandboxed_run_step.go) explicitly emits `environment.envAll: false` and launches AWF with a minimal host environment. In addition to the environment AWF sets up, the script receives `GITHUB_WORKSPACE` and the step's non-null, non-reserved `env:` bindings via a private, NUL-delimited file mounted read-only. Authors must rebind workflow and job values they need, for example `REPORT_ID: ${{ env.REPORT_ID }}`. The audit metadata step binds its run ID and repository explicitly. See the [steps reference](../src/content/docs/reference/steps-jobs.md) for the sandboxed-step contract.

The change leaves package installs and `copilot-session-data-fetch` on the host. It also leaves `super-linter` (writes outside the supported writable paths), `spec-extractor` (mostly Bash, with `git log` failures potentially masked by `|| true`), and `graphify` (requires Docker) unchanged.

## Alternatives Considered

1. **Keep the selected steps on the host (status quo).** This avoids sandbox setup but retains egress the steps do not need.
2. **Apply deny-all more broadly, including to package installs and data fetches.** The PR deliberately excludes `pip` and `uv` installs and `copilot-session-data-fetch` because those steps need network access.
3. **Retain `envAll` with an exclusion list.** This preserves implicit workflow and job bindings, but it cannot reliably classify environment values introduced at run time. The explicit allowlist avoids that gap at the cost of requiring authors to bind each needed value.

## Consequences

- The five steps get a deny-all egress policy, and unrelated workflow and job variables are no longer forwarded by default. The workspace and `/tmp/gh-aw` remain writable, and explicitly bound credentials are still available to the script. This change does not reduce the job's GitHub token permissions.
- The environment change also applies to existing sandboxed steps. Authors must explicitly bind any workflow or job value those steps rely on. Sandboxed steps require AWF v0.29.15 or newer, run sequentially, and start with a fresh home instead of using tools installed in the runner's home.
- The shared token telemetry check adds gh-aw setup and AWF installation to importing custom jobs, increasing setup work and the size of the generated `smoke-*` lock diffs.
- The PR records recompiling all 375 workflows with `make recompile`. Compilation does not verify real AWF execution or PyPy runtime behavior. The selected steps use only the standard library, and the two smoke evidence steps use `python3 -I` inside the sandbox, where `python3` is PyPy. The PR records no GitHub Actions run of the changed steps.
