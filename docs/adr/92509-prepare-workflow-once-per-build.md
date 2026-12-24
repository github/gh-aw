# ADR-92509: Prepare the Workflow Once for Each Build

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92509, issue #92451

## Context

Successive compiler phases copied and changed the workflow. A job could see different settings depending on when it ran. Checks still need the author's original settings, and an engine can select a version during installation, after preparation is complete.

## Decision

Prepare one workflow before building jobs for both file and text inputs. Isolate nested settings that preparation changes, such as checkout entries. Keep the authored input available separately. Job builders read the prepared workflow without changing it.

Pass the installed version as a value to built-in engines and job builders. Only the external engine adapter projects a changed version onto a workflow copy for callbacks that expect to read it there.

## Alternatives Considered

Keeping a copy per phase would leave job behavior dependent on phase order. Changing the callback signature to take a version would break registered engines. Updating the shared workflow after installation would make earlier and later jobs observe different inputs.

## Consequences

New build-wide settings must be resolved before job construction. Late results such as the installed version need explicit consumers. External callbacks retain their existing contract at the cost of a copy when the version changes.

Reviewed by the PR author.
