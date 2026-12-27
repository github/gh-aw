---
"gh-aw": patch
---

Upgrade the bundled `@microsoft/copilot-sdk` to 2.0.16 and its companion Copilot CLI to 1.0.129. Copilot SDK workflows on `gpt-6.2-sol` no longer pay full input price for the system prompt on every turn.

The new CLI names its file search tool `rg` for GPT models, and agents also try `rg` in the shell. Where the shell allowlist does not include `rg`, the agent is now told to use the built-in tool.

**Custom drivers:** drivers that use the bundled SDK must not pass `observability.logLevel` to `CopilotClient`. The SDK now rejects it when attaching to the CLI that gh-aw started. Remove the option, or pin an earlier SDK with `engine.copilot-sdk`.
