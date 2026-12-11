# skipconditions Package

> Decoding, defaults, and validation for pre-activation skip conditions in a workflow's `on` section.

## Dependencies

This package uses `pkg/sliceutil` and [`pkg/workflow/botalias`](../../botalias/README.md).

## Public API

| Symbol | Description |
|--------|-------------|
| `Config` | Holds optional `IfMatch`, `IfNoMatch`, and `IfCheckFailing` configurations, `Roles`, `Bots`, and `AuthorAssociations`. Its zero value means no skip conditions. |
| `MatchConfig` | Search `Query`, maximum matching count `Max`, and `Scope` for `skip-if-match`. |
| `NoMatchConfig` | Search `Query`, minimum matching count `Min`, and `Scope` for `skip-if-no-match`. |
| `CheckFailingConfig` | Check `Include` and `Exclude` lists, optional `Branch`, and `AllowPending` flag for `skip-if-check-failing`. |
| `Decode(on any) (Config, error)` | Decodes and validates skip conditions from `on`; nil, scalar string, and trigger-list forms return the zero configuration. Invalid forms return an error. |
| `Resolve(main Config, importedRoles, importedBots []string) Config` | Merges and deduplicates imported roles and bots with the main configuration, then expands Copilot aliases. Other configuration fields are unchanged. |

Search conditions accept a string query or an object with `query` and optional `max` or `min` (default 1, minimum 1). The optional `scope` must be `none` and disables automatic repository scoping. Check-failing accepts null, true, or an object; false is invalid. With no check inclusion list, all checks are included; pending checks count as failing unless `allow-pending` is true. An omitted branch defaults to the triggering ref or pull request base branch.
