# botalias Package

> Detection and expansion of Copilot bot identifiers.

## Dependencies

This package uses `pkg/constants`, `pkg/logger`, `pkg/setutil`, and `pkg/sliceutil`.

## Public API

| Function | Description |
|----------|-------------|
| `Expand(bots []string) []string` | Expands each identifier in `constants.CopilotBotNames` to the full list and deduplicates the result. If no Copilot identifier is present, returns the input unchanged; nil and empty inputs remain distinct. |
| `HasCopilot(bots []string) bool` | Reports whether the input contains an exact identifier from `constants.CopilotBotNames`. |
