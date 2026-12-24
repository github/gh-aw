# ADR-92830: Rewrite Windows Steps Through Their Fields

**Date**: 2026-12-24
**Status**: Accepted
**Deciders**: @rabeckett (PR author)
**Pull Request**: #92830
**Related Issue**: #92635

## Context

On `windows-latest`, framework jobs run POSIX commands in WSL and actions on the Windows host. The compiler used to find shell settings and paths by matching lines in the rendered job. A line such as `shell: pwsh` inside a here-document could be mistaken for a step setting.

## Decision

Adapt a copy of the lowered step fields before writing the job. Read the shell from its own field, wrap POSIX commands, and insert the WSL and Node bootstrap steps into the list. Keep checkout provenance with each step so insertions do not invalidate the final checks.

Apply the existing path substitutions to both generated and authored values. In particular, scripts that call helpers under `gh-aw/actions` need `gh-aw-setup/actions` on Windows. Normalize JavaScript imports before renaming that folder. Expression validation and secret collection still happen before this runner-specific pass.

## Alternatives Considered

Parsing the entire rendered job would still require preserving comments, field order and checkout positions across a second serialization. Moving Windows logic into every producer would duplicate the host and WSL rules.

## Consequences

The renderer owns layout, including the block condition on PR checkout. The Windows adapter no longer needs to recognize YAML syntax. Until all producers supply fields, the step list must still decode legacy contributions. Windows support remains limited to the same jobs and runner label.

Reviewed by the PR author.
