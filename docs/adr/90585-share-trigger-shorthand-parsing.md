# Share trigger shorthand parsing between compilation and editing

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-19
- **PR:** [#90585](https://github.com/github/gh-aw/pull/90585)
- **Issue:** [#90578](https://github.com/github/gh-aw/issues/90578)

## Context

Trigger shorthand such as `push to main`, `pull_request opened` or
`issue labeled bug` was parsed inside `pkg/workflow`. The workflow editor in
`pkg/cli/edit_command.go` imported that package to expand `on:` shorthand, so
contributors who wanted to check what a trigger means had to import the whole
compiler. Issue #90578 asks for the parsing to live in a package that both the
compiler and the editor can share and test without generating a workflow.

The compiler and the editor do not handle shorthand the same way. The compiler
expands slash-command, label-command and label-event shorthand into workflow
`on:` maps and merges conditions with an existing `if`. The editor tries
schedules first and refuses any expansion that would discard a condition.
Simple event names such as `push` must fall through to each caller unchanged.

## Decision

Move shorthand parsing into `pkg/workflow/triggers`.

- `ParseShorthand` returns a `*Shorthand` value that holds the event, activity
  types, filters, condition fragments and additional events. It does not render
  YAML. `ToYAMLMap` converts that value to a map only when a caller asks for it.
- `ExpandSpecialShorthand` handles the compiler-only forms: slash commands,
  `label-command <name>` and label events such as `issue labeled bug`. It
  returns a complete `on:` map, or `nil` when the caller should continue.
- The compiler calls `ExpandSpecialShorthand` first, then `ParseShorthand`, and
  then applies its own schedule and condition handling.
- The editor calls `ParseShorthand` after it has tried schedules, and it keeps
  its rule against expansions that would lose conditions.

Each caller keeps its own policy for ordering, condition merging and
diagnostics. The shared package owns only the meaning of the shorthand.

## Alternatives Considered

1. **Keep the parsers in `pkg/workflow` and let the editor keep importing the
   compiler.** This is the current state. It leaves contributors unable to test
   shorthand meaning without the compiler, and it keeps the editor coupled to
   compiler internals.
2. **Copy the parsing rules into `pkg/cli`.** This gives the editor its own
   package with no compiler dependency, but there are then two sources of truth
   for trigger meaning, and they will drift.
3. **Move all `on:` handling, including schedules and rendering, into the new
   package.** This would be a larger change. The issue explicitly excludes
   schedule parsing and workflow rendering, so this option is out of scope.

## Consequences

Positive:

- Shorthand tests and the existing fuzz seeds run without the compiler, and
  there is one source of truth for what each shorthand means.
- Simple event names and unrecognized shorthand still fall through to each
  caller's existing handling, so compiled workflows and diagnostics are
  expected to be unchanged.

Negative:

- The package adds exported API (`Shorthand`, `ParseShorthand`,
  `ExpandSpecialShorthand`) that must be maintained as a stable boundary.
- The compiler and the editor apply the shared parser in a different order.
  That ordering is a subtle invariant, and it is documented only in
  `CONTRIBUTING.md`, so a future change could break it without a failing test.
