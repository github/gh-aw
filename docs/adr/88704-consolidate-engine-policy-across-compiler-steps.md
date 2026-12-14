# Consolidate built-in engine policy into a compiler-owned table and cap new engine-ID branches

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88704](https://github.com/github/gh-aw/pull/88704)
- **Issue:** [#88698](https://github.com/github/gh-aw/issues/88698)

## Context

Shared compiler phases branched on literal built-in engine IDs (`copilot`, `claude`, `codex`, `gemini`, `pi`, `agy`). The branches sat in threat detection, model routing, step lifecycle, MCP gateway setup, AWF command building, and validators. Each phase repeated engine-specific facts that the engine definitions and `EngineCapabilities` already partly described: model environment variable names, default and catalog-free model fallbacks, harness script names, routing endpoints, and capability-gated behavior.

Constraints from the PR and its parent issue:

- Provider-protocol specifics (Messages API, Responses API, Copilot BYOK routing) stay inside the engine implementations. Every engine difference must not become a synthetic interface method.
- An exact-ID import can replace the workflow runtime without changing the protocol used by the bundled launcher. Keep built-in launcher policy for that exact ID, including Codex detection, Agy release validation, and MCP gating. Prefixed imported IDs remain independent.
- Activation (`GH_AW_INFO_MODEL_FALLBACK`) and the executing harness must use the same model fallback expression, or the activation check validates a model the harness will not launch.
- The Codex direct-tool detection behavior from PR #88673 must survive without bundled detection inheriting main-agent tool grants.

Before this change, the compiler contained 132 literal engine-ID comparisons outside engine files, measured by the ratchet test added in this PR.

## Decision

Add a compiler-owned policy table and a capability-backed lookup, and cap the remaining literal engine-ID branches with a unit-test ratchet.

- `pkg/workflow/engine_builtin_policy.go` defines `builtinEnginePolicies`, keyed by exact built-in engine ID. Each entry holds the harness script name, the agent and default model variables, the display and catalog-free models, routing metadata (`engineRoutingPolicy`), and detection metadata (`engineDetectionPolicy`, including optional `configure` hooks such as `configureCodexDetection` and `configureGeminiDetection`).
- `modelFallbackExpression` on the policy is the single source of the `GH_AW_MODEL_FALLBACK` expression. Activation and the main and detection execution paths all call it.
- `builtinEngineCapabilities(id)` resolves gateway topology and token behavior through the exact engine ID. Three new capabilities carry this behavior: `MCPBootstrapWithFirewall` (Codex), `MCPGatewayTopologyHost` (Gemini), and `RemoteGitHubTokenAlias` (Copilot). Replaces the `engine.GetID() == "copilot"` and `== "gemini"` checks in `mcp_setup_gateway.go`, and the `codex` check in `mcp_setup_generator.go`.
- Lookups use exact map keys only. No prefix matching and no alias resolution happen in the policy table.
- `pkg/workflow/engine_id_ratchet_test.go` counts string-literal engine IDs in `==`, `!=`, and `case` expressions across shared compiler files and fails above a cap of 53. The pre-consolidation count was 132.

Provider-specific protocol code remains in the engine files (`claude_engine.go`, `codex_engine.go`, `copilot_engine*.go`, `gemini_engine.go`).

## Alternatives Considered

1. **Ratchet only, with no policy table.** Keep the switches and cap the count at the current level. This is the cheapest option, but it leaves every shared phase with its own copy of engine facts (model variables, fallbacks, endpoints), so a Codex or Pi routing change still touches several files. It also does nothing to reduce the 132 existing sites.
2. **One interface method per policy on `CodingAgentEngine`.** Each engine would answer questions such as "default model variable", "detection fallback", and "gateway topology host". This gives compile-time checks, but the PR's non-goals reject a synthetic interface for every engine difference, and imported engines would then have to implement policy methods they should not inherit.
3. **Custom AST linter for engine-ID branches.** Rejected by the parent issue as more machinery than one count-based unit test needs.

## Consequences

**Positive**

- Built-in engine facts for model variables, fallbacks, harness names, and detection behavior live in one table. Shared phases read the table instead of repeating switches.
- Activation and execution share one fallback expression, so the model checked during activation matches the model the harness launches.
- Exact-ID keys keep prefixed imports independent and preserve built-in launcher behavior without granting detection the main agent's tools or egress.
- The literal-ID count fell from 132 to a cap of 53, and any new branch above the cap fails the unit test with the site list.

**Negative**

- The table is keyed by string engine ID, so it is still a central registry. A new built-in engine that needs policy must be added to `builtinEnginePolicies`, as well as to its engine file.
- The ratchet checks syntax, not policy semantics. It conservatively counts matching provider names and does not count indirect checks through constants or lookups.
- The cap of 53 still permits up to 53 literal comparisons. It prevents growth but does not enforce the target shape.
- Callback fields (`configure`, `configuredEndpoint`) add indirection, and reading a detection path now means following the table entry into a separate function.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
