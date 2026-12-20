# Decode built-in tool settings without the compiler

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-20
- **PR:** [#90881](https://github.com/github/gh-aw/pull/90881)
- **Issue:** [#90876](https://github.com/github/gh-aw/issues/90876)
- **Related:** [ADR-90847](90847-built-in-tool-readers.md) (per-tool readers for GitHub, Bash and Playwright), [ADR-90850](90850-decode-individual-engine-settings-without-compiler.md) (engine settings reader)

## Context

The tools map from workflow frontmatter was decoded by `NewTools` in `pkg/workflow/tools_parser.go`, a compiler-package function. Two compiler paths read it with different needs:

- Engine validation (`validateEngineToolRequirements`) must see authored restrictions before unsupported tools are removed.
- Workflow preparation (`buildEffectiveTools`) needs the effective map after feature-owned entries are removed, plus resolved timeout, startup timeout and LSP settings.

The explicit-disable collector `collectExplicitlyDisabledTools` was also private to the compiler package. Issue #90876 asks that the built-in tools package turn tool declarations into the existing typed settings so that both paths share one interpretation. It also requires that:

- a custom server named `lsp` is not treated as a request for built-in language servers;
- an explicit refusal of Bash stays distinct from an omitted setting;
- authored refusals remain available after imports, without changing the source.

Per-tool readers already live in `pkg/workflow/toolconfig` (ADR-90847). This PR is the first to decode the whole tools map there.

## Decision

Move tools-map decoding into `toolconfig`:

- `toolconfig.Decode(map[string]any) *model.Tools` decodes built-in declarations, feature-owned memory and ledger settings, timeouts, `cli-proxy`, and custom MCP declarations into the existing `model` types. It does not apply compiler defaults or engine adjustments.
- `toolconfig.Disabled` replaces `collectExplicitlyDisabledTools`. `toolconfig.AddShadowedMCPServer` keeps custom servers that share a built-in or feature name, so they do not select built-in behavior.
- `workflow.NewTools` remains as a compatibility wrapper that calls `toolconfig.Decode`.
- The compiler calls the package at three points:
  - `processToolsAndMarkdown` records authored refusals with `toolconfig.Disabled` before resolution;
  - `validateEngineToolRequirements` checks engine support with `toolconfig.Decode`;
  - `buildEffectiveTools` decodes the effective map after removing feature-owned entries, then attaches LSP settings, resolved timeouts, `ExplicitlyDisabledTools` and `Disabled`.

Import ordering, defaults, engine capability checks and server validation stay in the compiler.

## Alternatives Considered

- **Keep `NewTools` in `pkg/workflow` and export it.** The compiler package would remain the only reader, so callers such as engine checks would still depend on the compiler to interpret a declaration. Issue #90876 asks to avoid this.
- **Keep two readers, one for engine validation and one for preparation.** Separate readers could disagree about custom servers, explicit refusals or shorthand. The issue requires the same interpretation in both paths.
- **Move defaults and import resolution into `toolconfig`.** Those steps need compiler context and are listed as non-goals in issue #90876. Defaults still run in the compiler after decoding.

## Consequences

**Positive**

- One decoder defines built-in tool interpretation for engine validation and workflow preparation.
- Missing, explicitly disabled and invalid settings are tested in `toolconfig` (`decode_test.go`) without compiler initialization.
- Custom servers named after built-ins or features (for example `lsp` or `playwright`) keep their declarations and do not select built-in behavior.
- The author reports that the old and new compilers produced identical diagnostics and 383 matching workflow files with one and four workers.

**Negative**

- `NewTools` and `toolconfig.Decode` are two entry points for the same decoding until remaining callers migrate.
- `buildEffectiveTools` and `validateEngineToolRequirements` pass different input maps to the same decoder. A future caller that picks the wrong map would reintroduce drift.
- `Decode` is a large function (suppressed with `//nolint:largefunc`), so changes to one tool's parsing still touch shared code.
