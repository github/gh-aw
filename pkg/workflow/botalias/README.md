# botalias Package

> Detection and expansion of Copilot bot identifiers.

## Dependencies

This package uses `pkg/constants`, `pkg/logger`, `pkg/setutil`, and `pkg/sliceutil`.

## Public API

| Function | Description |
|----------|-------------|
| `Expand(bots []string) []string` | When a Copilot identifier is present, expands each identifier in `constants.CopilotBotNames` to the full list and deduplicates the result. Otherwise, returns the input unchanged, including duplicates; nil and empty inputs remain distinct. |
| `HasCopilot(bots []string) bool` | Reports whether the input contains an exact identifier from `constants.CopilotBotNames`. |
