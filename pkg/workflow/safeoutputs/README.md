# Safe Outputs

This package implements compiler-side configuration for safe-output handlers.
It registers and decodes handlers, validates their settings, and prepares
handler metadata, prompts, permissions, and runtime configuration.

## Public API

`DecodeHandlers` and `DecodeReportIncomplete` decode handler configuration.
`IsHandlerKey` and `IsHandlerTool` identify registered handlers and tools;
`NamedOutputs`, `NeedsManager`, and `PromptFile` expose handler metadata.
`ParseBase` and `ParseAuthorization` parse shared settings.
`ValidateSafeOutputsMax`, `ValidateDataSchema`, and
`ValidateRequestContinuationMax` enforce configuration constraints.

## Trust boundary

Agent-facing prompts describe available calls and budgets; they do not grant
permissions. `SanitizeAgentConfig` and `ProtectedFiles.AgentHandler` remove
trusted-only fields and credential references from agent-visible
configuration. Trusted publishing configuration is handled separately.
Authorization endpoints must use HTTPS and cannot contain credentials, query
strings, fragments, whitespace, or expressions; audiences must be static and
nonempty.
