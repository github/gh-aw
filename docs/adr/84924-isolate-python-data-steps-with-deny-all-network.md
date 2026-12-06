# ADR-84924: Isolate Python Data-Processing Steps with Deny-All Step Network

**Date:** 2026-12-06\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84924](https://github.com/github/gh-aw/pull/84924)

## Context

Several workflows run Python scripts that use only the standard library to process local files, such as checking results or writing audit metadata. These scripts never need network access, but before this PR they ran directly on the runner with full egress.

The repository already supports step-level `network:` and `sandbox:` on `run:` steps. The compiler (`pkg/workflow/sandboxed_run_step.go`) compiles such a step into an AWF-sandboxed run that uses the step's own network policy. Sandboxed steps have constraints: they need AWF v0.29.15 or newer, run sequentially, reject `background:` and `parallel:` groups, and see only a fresh, empty `HOME`.

Forces:

- Local-only scripts should not have outbound network access.
- Steps that install packages (`pip`, `uv`) or fetch data need network access and must stay on the host.
- Sandboxed steps must not receive ambient job environment values. Under `envAll`, AWF's credential filtering is not a guarantee that secrets are absent.
- Inside the sandbox, `python3` is PyPy, not the runner's Python. The changed scripts must work under PyPy with the `-I` flag used by the smoke steps.
- The lock-file diffs are large, and compilation is the only verification so far. No changed step has run in GitHub Actions yet.

## Decision

Mark five local-only Python and verification steps as sandboxed with a deny-all network policy (`network: allowed: []`):

- `.github/workflows/daily-geo-optimizer.md`: "Write audit metadata" (`geo_audit` job)
- `.github/workflows/shared/token-telemetry-check.md`: "Assert agent_usage.json has non-zero token counts"
- `.github/workflows/smoke-langgraph.md`: "Verify LangGraph smoke evidence"
- `.github/workflows/smoke-mini-swe-agent.md`: "Verify mini-SWE-agent smoke evidence"
- `.github/workflows/static-analysis-report.md`: "Assert Grype image scan completeness"

Regenerate the compiled `.lock.yml` files with `make recompile`.

Alongside the workflow change, the sandboxed-step environment contract is tightened:

- The sandboxed script receives `GITHUB_WORKSPACE` and only the variables the step binds in its own `env:`. Values are passed through a private, read-only, NUL-delimited env file. AWF is launched through `/usr/bin/env -i` with a minimal host environment.
- The compiled AWF config always emits `environment.envAll` (`AWFEnvironmentConfig.EnvAll` drops `omitempty`), so `envAll: false` is explicit.
- Workflow- and job-level values are no longer inherited implicitly. A sandboxed step must rebind them under a step-level name, for example `REPORT_ID: ${{ env.REPORT_ID }}`.
- `docs/src/content/docs/reference/steps-jobs.md` is updated to describe this contract.

Steps that need network access stay on the host and are not changed: package installs (`pip`/`uv` in `python-dataviz`, `python-nlp`, `trending-charts-simple`, AgentRx, DataFlow, PageIndex, yamllint) and `copilot-session-data-fetch`. The PR also leaves out `super-linter` (it writes to `/tmp/super-linter-*`, which is not writable in the sandbox), `spec-extractor` (mostly bash, where `|| true` would hide `git log` failures), and `graphify` (it uses docker).

## Alternatives Considered

1. **Keep the steps on the host with full runner egress (status quo).** Rejected. The scripts never need network access, so full egress is unnecessary exposure. This is the PR's stated driver.
2. **Sandbox every Python step, including package installs and data fetches.** Rejected. `pip`/`uv` installs and `copilot-session-data-fetch` need network access, and a deny-all policy would break them.
3. **Keep the previous implicit environment forwarding and exclusion list.** Rejected in favor of an explicit allowlist. The earlier design classified workflow and job `env` by inspecting YAML, and values added at runtime by earlier steps could not be classified. An explicit per-step binding avoids that gap.
4. **Tolerate sandbox failures with `|| true`.** Rejected for `spec-extractor`, where it would hide `git log` failures inside the sandbox.

## Consequences

Positive:

- The five local-only steps cannot open outbound network connections, which limits what a faulty or compromised script can reach.
- Sandboxed steps get an explicit allowlist of environment variables, so unrelated workflow and job values no longer reach them by default.
- Steps that need network stay on the host and are unchanged, so their behavior does not regress.

Negative:

- Sandboxed steps require AWF v0.29.15 or newer, run one at a time, cannot be `background:` or inside `parallel:` groups, and cannot use tools installed in the runner's home directory.
- Under the sandbox `python3` is PyPy. The scripts were checked to use only the standard library, but PyPy-specific behavior is unverified in Actions.
- No changed step has run in GitHub Actions yet. Compilation of all 375 workflows is the only verification recorded in the PR.
- Authors of existing sandboxed steps must rebind workflow- or job-level values explicitly. This is a behavior change.
- Custom jobs with sandboxed steps get the gh-aw setup and AWF install steps injected, which adds runtime and review surface. The `smoke-*` lock diffs are large for this reason.
