# ADR-92508: Build Language Server, Browser, Skill, Sub-Agent and Connector Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92508, issue #92448, ADR-92449 (same approach for the maintenance workflow)

## Context

Setup steps for language servers (`pkg/workflow/lsp_*.go`), browsers (`playwright_cli.go`), skills (`inline_skill_step.go`, `system_prompt_features.go`), sub-agents (`sub_agent_step.go`), and connectors (`connector_*.go`) were each written as YAML text by their own installer. Each installer handled quoting and step order on its own. Two exception lists, `pkg/linters/stepyaml/steps.txt` and `pkg/linters/broadparam/exceptions.txt`, name these functions as exceptions to the step and parameter checks. This PR removes many of those entries.

Connector sign-in steps must keep the same credentials and permissions, and their tokens must stay masked in logs. Compiled lock files must not change. The PR description reports that all 384 workflows recompile without changes.

## Decision

Describe these step families as typed `actions.Step` and `actions.RunStep` values with named fields, and render them through the shared `RenderStep` path. The renderer owns quoting. `run` values get their own check, so an internal `- ` (for example in `rm -f -- "$file"`) is not parsed as a YAML sequence. Each installer takes only the settings it uses, such as `buildLSPAgentSteps(settings, lspInstallOptions)` and `bindConnectorRoutes(configs, safeOutputs)`. Steps are placed with ordered slots (`generatedAt`, `result.insert`) instead of pre-formatted strings.

Scope is limited to language server, browser, skill, sub-agent, and connector steps. Sandbox and model routing steps are excluded by issue #92448 and stay on the existing text helpers.

## Alternatives Considered

- **Keep per-installer YAML text and share only helpers.** This is the current state. It keeps the exception lists and leaves each installer responsible for its own quoting.
- **Generate templates and format the output afterwards.** ADR-92449 rejected this for the maintenance workflow, because generated scripts then sit outside the typed step checks.
- **Convert every step producer in one change.** Not taken. The issue excludes sandbox and model routing steps, and the remaining `LegacyText` entries in `steps.txt` show that migration is happening in stages.

## Consequences

**Positive**
- One rendering path for these step families. The `run` quoting rule has direct tests (`TestGeneratedStepScalarQuotes`).
- Step and scope exceptions for these functions are removed from the linter lists.
- Per the PR description, compiled lock files are unchanged across 384 workflows.

**Negative**
- The change touches 54 files and several signatures (for example `buildLSPAgentSteps`, `validateConnectorContextInputs`, `bindConnectorRoutes`), so call sites have to move together.
- Typed steps and `LegacyText` helpers coexist until the remaining families migrate.
- The renderer now has a `run`-specific quoting rule that future maintainers must understand.

## Verification Notes

- Lock-file stability and secret masking are stated in the PR description and covered by its tests. This gate did not re-run them.

*Drafted by the Design Decision Gate from PR evidence. The PR author should review and complete it before merge.*
