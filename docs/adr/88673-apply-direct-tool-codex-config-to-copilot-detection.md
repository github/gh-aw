# ADR-88673: Apply Copilot direct-tool Codex settings to bundled threat detection

**Date**: 2026-12-14
**Status**: Accepted
**Deciders**: SivaKesava1 (PR author)

---

### Context

On GitHub Copilot, the main Codex agent runs in direct-tool mode. `code_mode` and `code_mode_only` are disabled, the standard `shell_tool` follows the workflow's bash policy, and Codex's bundled model catalog is rewritten for direct tools. This keeps Codex from emitting the code-mode custom `exec` tool, which the Copilot compatibility adapter rejects.

The bundled Codex threat detector did not get this configuration. It wrote a minimal Codex config (`model_provider`, `[history]`, `[model_providers.*]`) with no `[features]` table and no catalog. After its first turn, Codex called the custom `exec` tool, and the adapter returned HTTP 400 `unsupported_custom_tool`. The detector then produced no verdict. Linked issue #88638 reports 46 of 52 `agent_failure` cases with this signature. The detection job stays green because detector failures run in warn mode, so the failure is silent at the job level.

The detector still needs shell access to read the staged prompt and agent output and to invoke `threat_detection_result`.

Native OpenAI, Azure OIDC, and OpenAI WIF detector configs use different provider paths and must not change. ADR-68473 covers the main GitHub-backed Codex agent, not the detector's catalog generation or staging.

The staging regression test covers the compiled detector across sandbox modes. Live detector runs on Copilot have not yet been verified.

### Decision

For bundled Codex threat detection on the GitHub (Copilot) provider only:

1. Emit `model_catalog_json` pointing at a direct-tool catalog, followed by a `[features]` table with `code_mode = false`, `code_mode_only = false`, `plugins = false`, and `shell_tool = true`. Top-level keys precede any table header.
2. Generate the catalog in the continue-on-error execution step from the installed Codex CLI, unsetting `CODEX_HOME` for `codex debug models --bundled` so it does not load the config before the catalog exists. Write the converter output under the managed host home in `/tmp/gh-aw`. A generation failure retains detector warn mode and does not hard-fail the detection job.
3. Stage `models.json` into the final detector `CODEX_HOME` for standard single-host, ARC/DinD, and AWF candidate modes, so the `model_catalog_json` path is readable inside the sandbox.
4. Leave native OpenAI, Azure OIDC, and OpenAI WIF detector configs unchanged, and recompile the affected Codex lock files.

`shell_tool` is hard-set to `true` for the detector because it needs shell access to read staged evidence and submit its verdict in its own sandbox. The workflow's `tools.bash` policy still controls the main agent; it does not control the separate detector.

### Alternatives Considered

#### Alternative 1: Relax the AWF Copilot adapter to accept the custom `exec` tool

Rejected. Issue #88638 lists this as a non-goal. Widening the adapter's accepted tool set would affect every Copilot-routed engine, not only the detector.

#### Alternative 2: Apply the direct-tool settings to every Codex detector provider

Rejected. Native OpenAI, Azure OIDC, and OpenAI WIF detector configs use different provider paths and are expected to keep working unchanged. The implementation gates catalog generation on `LLMProviderGitHub`.

#### Alternative 3: Derive detector `shell_tool` from the workflow bash policy, as ADR-68473 does for the main agent

Rejected for the detector. A workflow with `tools.bash: false` or `[]` would leave the detector without the shell access it needs to read staged evidence and call `threat_detection_result`.

### Consequences

#### Positive

- Copilot-backed bundled detection is configured for function-backed shell calls, which should remove the `unsupported_custom_tool` failure path. Live runs are needed to confirm this.
- The direct-tool catalog comes from the installed Codex CLI, so it tracks that CLI's bundled model metadata.
- Native OpenAI, Azure OIDC, and OpenAI WIF detector configs are unchanged.

#### Negative

- The detector now depends on `codex debug models --bundled` and `convert_gateway_config_codex.cjs` at execution time. If either fails, detection falls back to warn mode, which hides the failure at job level.
- Staging must stay consistent across three home layouts (standard, ARC/DinD, candidate). Drift between them is the kind of gap that produced this bug.

#### Neutral

- The detector's Codex config now includes a `[features]` table, which brings it structurally closer to the main agent's config.

Reviewed by the PR author.
