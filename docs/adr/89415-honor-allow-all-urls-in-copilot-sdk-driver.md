# ADR-89415: Honor `--allow-all-urls` through an explicit SDK tool-config opt-in

**Date**: 2026-12-16\
**Status**: Proposed

---

### Context

In Copilot SDK driver mode (`engine.copilot-sdk: true`), the built-in driver answers the CLI's permission requests itself. A `kind: "url"` request was approved only when the compiled tool config granted `web_fetch`. The compiler never emitted that grant, so URLs inside otherwise permitted shell commands (for example `curl https://example.com/`) were denied even when the workflow passed `engine.args: ["--allow-all-urls"]` and the host was in `network.allowed`. The `--allow-all-urls` flag reached the CLI args but did not reach the driver's permission handler.

[Issue #89355](https://github.com/github/gh-aw/issues/89355) reports this. The only workaround it documents is to add `web_fetch` to `permissions.allowedTools` and set `capabilities.webFetch: true`, which also exposes the driver's `web_fetch` tool to the model.

The forces are:

- URL approval should follow an explicit workflow opt-in, not a tool exposure.
- The AWF firewall, when enabled, enforces network policy; SDK approval is not a network control. Setting `sandbox.agent: false` disables the agent firewall.
- Compile-time checks must see the flag, so that conflicting or runtime-injected denials can be rejected before a workflow is compiled.
- Custom SDK drivers and CLI mode must keep their current behavior.

### Proposed Decision

The compiler emits a boolean `permissions.allowAllUrls` in the Copilot SDK tool config, and the driver approves `url` requests when that value is `true`.

- `buildCopilotSDKToolConfig` sets `allowAllUrls` only when `engine.args` explicitly contains `--allow-all-urls` for the built-in driver. The field is omitted otherwise, so the default is `false`.
- `parseCopilotSDKToolConfig` rejects any non-boolean `allowAllUrls` value and fails closed.
- `buildCopilotSDKPermissionHandler` approves `url` requests when `allowAllUrls === true` **or** `allowedTools` contains `web_fetch`. Existing `web_fetch` grants keep working.
- The opt-in does not add `web_fetch` to the exposed tools, does not change shell authorization or MCP-only restrictions, and does not alter AWF enforcement.
- `validateCopilotSDKEngineArgs` rejects `--allow-all-urls` combined with `--deny-url`, because the SDK handler does not evaluate per-URL rules. It rejects the equals form and Actions expressions in either generated JSON contract, including sidecar arguments and tool permissions, regardless of opt-in. Literal values remain JSON data rather than altering the structure.
- Custom SDK drivers and CLI mode are unchanged. The specification (T-CSD-106 and Appendix A) is updated to match.

### Alternatives Considered

- **Expose the native `web_fetch` grant when `--allow-all-urls` is set.** This is the documented workaround and is the smallest code change, but it exposes a `web_fetch` tool to the model. The needed permission is only to approve URLs inside shell commands the workflow already allows.
- **Have the driver parse `--allow-all-urls` from the runtime server args**, mirroring how `parsePermissionConfigFromServerArgs` handles `--allow-all-tools`. Runtime argument injection could otherwise grant URL access without a literal opt-in.
- **Serialize resolved Actions expressions as JSON at runtime.** This could preserve dynamic values, but requires a safe encoding boundary for every interpolated argument and tool-config value. The compiler instead rejects expressions that reach either contract; unrelated expressions remain supported.
- **Evaluate per-URL `--allow-url` and `--deny-url` rules inside the SDK handler.** This would give finer control than a boolean, but the handler has no per-URL rule evaluation today. Rejecting the `--deny-url` combination is the narrower, fail-closed proposal for this change.

### Consequences

**Positive**

- URLs in shell commands that the workflow already permits are approved when the workflow opts in. The `web_fetch` tool is not exposed, and no other capability changes.
- The default stays `false`. Non-boolean config values fail at runtime; conflicting URL flags fail at compile time.
- The compiler and driver agree on one explicit field, covered by unit tests, a compiled-workflow permission test, and a specification test case (T-CSD-106).

**Negative**

- `--allow-all-urls` approves every URL that reaches the SDK permission handler. AWF still blocks destinations outside its policy when enabled; with `sandbox.agent: false`, AWF does not enforce that policy. Without another network control, destinations are not restricted by this opt-in. This trades per-URL SDK enforcement for a separate, operator-managed network boundary; that trade-off remains subject to review.
- Per-URL denial is unavailable in SDK mode with this opt-in. Workflows that need `--deny-url` cannot use `--allow-all-urls` there.
- The Go compiler and the JavaScript driver must keep the `allowAllUrls` contract in sync, which adds a cross-language parity surface.
- Actions expressions in generated SDK sidecar arguments and tool configuration are rejected even without the opt-in. Replace affected `engine.agent`, `engine.args`, shell rules, or `max-tool-calls` with literals. CLI mode may be suitable for other settings, but does not support `max-tool-calls`.
