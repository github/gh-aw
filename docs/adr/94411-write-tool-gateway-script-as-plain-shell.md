# ADR-94411: Write the Tool Gateway Script as Plain Shell

**Date**: 2026-12-29
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Pull Request**: [#94411](https://github.com/github/gh-aw/pull/94411)
**Related Issue**: [#94407](https://github.com/github/gh-aw/issues/94407)

## Context

The tool gateway startup script is assembled in `pkg/workflow/mcp_setup_gateway.go`. Before this change, the bootstrap lines (`set -eo pipefail`, `mkdir -p "${RUNNER_TEMP}/gh-aw/mcp-config"`, the gateway exports, and so on) were written into a `strings.Builder` named `yaml`, each prefixed with ten spaces of run-block indentation. `generateMCPGatewaySetupWithPins` then removed that prefix from every line of the combined output.

Two problems follow from this:

- The shell script reads as if it were part of a YAML file. Issue #94407 notes that a reader may copy the pattern.
- The same builder also received engine-provided MCP configuration from `RenderMCPConfig`, so the single trim pass applied to content with different indentation rules.

Forces that constrain the change:

- Generated workflows and lock files must stay byte-for-byte unchanged.
- Warnings and errors must stay unchanged.
- Engines registered from outside the repository implement `RenderMCPConfig` and must keep their current output contract, which uses the ten-space run-block indent.

## Decision

Write the gateway bootstrap as plain shell, and confine indentation handling to the one place that needs it:

1. `writeGatewayBootstrap` and `writeMCPGatewayExports` write to a `script *strings.Builder` with no leading indentation.
2. Engine MCP configuration is rendered into a separate `engineConfig` builder. `generateMCPGatewaySetupWithPins` removes the ten-space run-block prefix from those lines only, then appends them to `script`. A comment at that site states why.
3. The `yaml *strings.Builder` parameter is renamed to `out` in the MCP renderers (`RenderMCPConfig`, `renderMCPConfig`, `RenderJSONMCPConfig`, `renderSharedMCPConfig`, `renderCustomMCPTOML`, and related helpers). The rename changes names only; it does not change the output those functions write.
4. The `writeFormattedYAML` helper is removed. Call sites use `fmt.Fprintf` directly.

## Alternatives Considered

1. **Keep the `yaml` builder and the global prefix trim (status quo).** Rejected. It keeps the misleading naming and the pattern that issue #94407 asks to remove.
2. **Trim the prefix from the whole combined output, conditionally.** Rejected. Once the bootstrap is unindented, the trim cannot tell bootstrap lines from engine lines that still carry the prefix, so the rule becomes fragile.
3. **Change the `RenderMCPConfig` contract so engines emit unindented text and the caller adds indentation.** Rejected for this change. It alters the interface that external engines implement, and the issue requires their tool configuration to stay unchanged.

## Consequences

Positive:

- The gateway script is written in the form it runs in, so the next author is less likely to copy YAML-style indentation into shell.
- Indentation removal for engine-supplied text happens in one documented place.
- Parameter names (`out`, `script`) describe what each builder holds.

Negative:

- The change touches about 20 files under `pkg/workflow/`, which makes review and rebase conflicts more likely even though behavior is unchanged.
- Two indentation conventions now coexist in one generation pass. Maintainers must know that engine output keeps the run-block indent and the bootstrap does not.
- The exported method signatures change parameter names. This is not a compile-breaking change for callers, but external code that reads these signatures will see different names.

Verification: recompiling all 384 workflows produced no file changes and the same 255 warnings as the baseline.

Reviewed by the PR author.
