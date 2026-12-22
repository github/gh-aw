---
description: Adding a New Safe Output Type to GitHub Agentic Workflows
disable-model-invocation: true
---

# Add New Safe Output Type

For a built-in message handler, follow [Where compiler behavior belongs](../../DEVGUIDE.md#1-where-compiler-behavior-belongs).
Trace `link-sub-issue` (workflow key) and `link_sub_issue` (tool and message
type) through the following steps. Do not add a dedicated compiler step.

Custom safe jobs, inline scripts and custom actions have separate extension
paths. Dispatch and call handlers register runtime settings in the catalog
but generate their per-target tools separately.

## Register the built-in

1. Declare the workflow key and supported settings under `safe-outputs` in
   `pkg/parser/schemas/main_workflow_schema.json`. Unknown keys fail before
   decoding. Add the typed settings and field on `SafeOutputsConfig` in
   `pkg/workflow/model`. Follow `LinkSubIssueConfig` in `safe_outputs.go`.
2. In `pkg/workflow/safeoutputs`, implement the decoder and bind it to a
   typed descriptor like `linkSubIssueHandler` in
   `safe_outputs_handler_registry_issues.go`. Include the canonical key,
   field, limits, target constraints, least permissions and runtime settings
   the JavaScript handler consumes. Check the emitted keys against
   `GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG`.
3. Register the descriptor once with `orderedSafeOutput` in
   `builtinSafeOutputHandlers` in `safe_output_handlers.go`. Use a unique
   positive max order and a unique positive prompt order (zero if not
   prompt-listed). Preserve existing relative order. Do not duplicate
   enablement or permission checks in the job builder.

## Define and validate the message

1. In `schemas/agent-output.json`, add a definition under `$defs` and a
   reference in `SafeOutput.oneOf`. Use a constant type, require nonempty
   mandatory strings and reject unexpected properties.
2. Under `actions/setup/js/types`, update and export the item and config
   interfaces in `safe-outputs.d.ts` and `safe-outputs-config.d.ts`. Include
   them in `SafeOutputItem` and `SpecificSafeOutputConfig` respectively.
3. Under `actions/setup/js`, add the static MCP tool to
   `safe_outputs_tools.json`. Match the message name, required fields and
   allowed types. Prefer the default JSONL writer in
   `safe_outputs_mcp_server.cjs`; add custom handling only for operations
   such as file preparation that the default writer cannot perform.
4. Declare accepted message fields and their rules in `ValidationConfig`
   in `pkg/workflow/safeoutputs/validation.go`. Check collection through
   `collect_ndjson_output.cjs` and
   `safe_output_type_validator.cjs`. Validate required fields, types and
   bounds, sanitize text and report invalid items without executing them.

## Handle messages

In `actions/setup/js`, map the tool name to its module in `HANDLER_MAP` in
`safe_output_handler_manager.cjs`. Follow `link_sub_issue.cjs`: export a
`main(config)` factory returning an async message handler. Keep per-run
counters in the closure. Enforce limits, repository restrictions and target
checks before writes. Preview staged operations without mutating GitHub.
Return the required result fields on success and `{ success: false, error }`
on failure. For cross-message references, follow the
[temporary ID skill](../skills/temporary-id-safe-output/SKILL.md).

## Verify

- Test decoding, limits, permissions and emitted settings. Run
  `go test ./pkg/workflow/safeoutputs` and focused tests for the new
  feature in `./pkg/workflow`. Check catalog coverage
  against authored fields and embedded tool schemas.
- Add Vitest cases beside the handler and in `collect_ndjson_output.test.cjs`
  for empty, malformed and valid input, staged and live paths with mocked
  writes, and errors. Assert that required fields survive ingestion.
  Run `npm --prefix actions/setup/js test` and
  `make fmt-cjs lint-cjs`.
- Run `make build` to refresh embedded assets, then `make test-unit` and
  `make recompile`. Compile representative Claude, Codex and Copilot test
  workflows in `pkg/cli/workflows/`. Check enabled and disabled output,
  schema validation and permissions. Follow the repository's authorization
  rules for any live testing.
