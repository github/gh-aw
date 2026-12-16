---
title: Bundled Detection Engine Specification
spec: true
description: Engine selection, compile-time compatibility, and extension requirements for bundled threat detection
sidebar:
  order: 1369
---

# Bundled Detection Engine Specification

**Version**: 2.0.2\
**Status**: Working Draft

## Scope

This contract applies to all newly compiled detection jobs. The deprecated `features.gh-aw-detection` flag is ignored: omitted, `true`, and `false` MUST select the same bundled path, with a compiler warning whenever the flag is present. Disabling detection through `safe-outputs.threat-detection: false` or `enabled: false`, and skipping through the runtime guard, MUST retain their existing behavior. Existing locks pinned to older actions are not retroactively migrated. Detection keeps its own prompt, fresh session, tool policy, and result-validation lifecycle. Engine parity does not require sharing main-agent task state.

## Selection and validation

1. Without `safe-outputs.threat-detection.engine`, the compiler MUST select the main agent's engine. It MUST NOT substitute a different engine based on provider or an imported definition's `detection-engine` field.
2. A workflow-level engine override MUST select that exact supported engine. An engine object without an ID retains the main engine. `engine: false` disables AI detection; custom detection steps can still run.
3. Copilot, Claude, Codex, Pi, Gemini, and Agy MUST support same-engine bundled detection. Gemini remains deprecated; Agy retains its experimental, Linux x64, verified-version restrictions. Bundled Claude, Codex, Gemini, and Agy detection MUST reject a nonempty effective `engine.command` until those adapters can stage custom executables. A custom main executable may be retained by explicitly clearing the same-engine detector command or selecting a supported replacement.
4. Cross-engine replacements are supported for Copilot, Claude, Codex, and compatible imported harnesses. Pi, Gemini, or Agy selected for a different main engine MUST fail compilation. Adding a replacement combination requires explicit capability validation and tests.
5. Unknown engines and incomplete imported capabilities MUST fail compilation, with the selected engine and a corrective configuration named in the error. A warning followed by fallback is not conforming.
6. Disabled AI detection MUST NOT require detector capabilities or credentials, install the detector, replay engine prerequisites, or grant engine-derived OIDC permissions. Independent observability requirements still apply.

Exact imported engine IDs MUST take precedence over built-in prefix aliases. Resolving a built-in alias MUST preserve its version and runtime configuration.

Same-engine detection inherits provider environment, API target, model aliases, and applicable authentication configuration. Cross-engine execution MUST NOT inherit unrelated provider secrets, environment, or custom aliases. Same-engine partial overrides inherit omitted provider/runtime fields; explicitly authored values, including `false`, take precedence. Pi preserves provider-facing model metadata and context-window settings while resetting task/session settings.

## Imported engine contract

An imported detector MUST provide:

- `behaviors.execution.command-name` and `behaviors.harness-script`.
- `behaviors.secret-strategy: universal-llm-consumer`, without direct-auth bindings.
- An imported definition from which runtimes and setup prerequisites can be captured, with valid job dependencies.
- A provider-qualified model, or an execution definition supplying the provider prefix.

The harness receives its executable and declared arguments, reads the assessment file from `GH_AW_PROMPT`, and invokes `threat_detection_result` from `PATH`. Configuration files and the working directory are private to detection. Setup must not replay the consuming main workflow's arbitrary pre-agent steps. The existing host publication step validates the candidate report.

Imported harnesses that opt into the shared automatic model selector MUST apply it during detection for an explicit or inherited, unshadowed `auto`, subject to their declared provider, endpoint, and effort constraints. Disabling main-agent task routing does not disable this tier selection. Selection MUST use the detector's effective provider and configuration, identify `role=detection` in diagnostics, and leave main-agent model-resolution records unchanged. Terminal selector failures MUST stop launch; the proxy's model-policy enforcement remains in place. Concrete pins, shadowed aliases, disabled catalogues, and older proxies without a selector retain their existing compatibility behavior.

The definition-level `detection-engine` field is accepted for compatibility and ignored. Detector capability is determined by the requirements above. No inline fallback is generated.

## Adding an engine

1. Reuse the main engine's installer, provider/authentication configuration, and execution harness. Add only the detector-specific launch/context adapter.
2. Add a built-in to `bundledDetectionEngineIDs` and the runtime adapter registry in `actions/setup/js/threat_engines.cjs`. Imported definitions use the existing `imported` adapter instead.
3. Add launch behavior in `threat_harness.cjs`, preserving prompt arguments, selected model, bounded execution, and reporting. Stage downloads and prerequisites before sandbox inference. Do not grant detector writes to the checkout or final host verdict directory.
4. Select the actual engine execution environment, not a preceding setup step. Cover provider secrets, model metadata, context limits, and ARC/DinD path visibility.
5. Add compile tests for default selection, supported and rejected overrides, and missing prerequisites. Keep the built-in registry parity test passing.
6. Exercise the shared harness with a fake executable: verify literal prompt delivery, private configuration, reporting, exit behavior, and unchanged main-agent behavior. Run Linux CI for process lifecycle and sandbox integration; do not infer live provider compatibility from mocked tests.
7. Update this support contract, the threat-detection reference, and a user-facing changeset. Document migration whenever selection or compile-time acceptance changes.

The compiler tests are in `threat_detection_parity_test.go`, `threat_detection_custom_engine_test.go`, and the imported prerequisite integration suite. Runtime tests are alongside `threat_harness.cjs`, `threat_google.cjs`, and `threat_pi.cjs`.

`TestImportedOpenCodeRunsInDetection` compiles the real OpenCode definition and executes its generated detector harness through candidate publication and conclusion. Offline CLI, installation, and AWF stand-ins make this deterministic; live provider behavior and container isolation require a separate live test.

## Migration

Recompile workflows to adopt same-engine detection. To keep a previous replacement, set `safe-outputs.threat-detection.engine` explicitly and supply that engine's credentials/provider settings. Move bundled selection out of imported definitions' `detection-engine` fields. Direct-auth imported engines must select a compatible detector explicitly or disable AI detection. A compile failure must not be bypassed by silently choosing Copilot.

## Change Log

### Version 2.0.2 — 2026-12-15

Clarified automatic model selection for opted-in imported detector harnesses, including detector provider constraints and separation from main-agent routing and model-resolution records.

### Version 2.0.1 — 2026-12-14

Removed the unreachable inline AI implementation without changing compiled detector selection. Custom-only scanners retain structured/log verdict support, bundled detection retains local failure-status diagnostics, and audit readers retain historical artifact compatibility.

### Version 2.0.0 — 2026-12-11

Deprecated `features.gh-aw-detection` and made bundled detection mandatory for newly compiled detection jobs, including workflows that previously selected inline detection with `false`. The compiler warns whenever the flag is present. Recompile to migrate, then remove the flag; removing it does not change the generated detection job. Existing locks pinned to older actions retain their previous behavior until recompiled. Explicit detection disablement, custom-only detection, and the runtime skip guard retain their existing behavior. Workflows formerly using inline detection must now satisfy the bundled engine requirements above.
