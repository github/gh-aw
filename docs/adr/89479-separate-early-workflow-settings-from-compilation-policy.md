# Separate early workflow settings from compilation policy

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-16
- **PR:** [#89479](https://github.com/github/gh-aw/pull/89479)
- **Issue:** [#89475](https://github.com/github/gh-aw/issues/89475)

## Context

An import can need the host's sample setting before the workflow is resolved.
Conversely, a caller can supply resolved data without ever parsing a document.
Checking whether compilation was running did not describe which inputs a
helper needed. For example, a standalone dry-run check could load repository
configuration just to calculate an unrelated strictness setting.

## Decision

Separate fixed host choices from decisions that depend on the workflow.

- **Before imports**, resolve strictness from the main declaration and any
  command-line or repository requirement. Reading the sample flag for a pin
  lookup does not require a repository configuration read.
- **At build entry**, bind strictness and sample selection for the receiving
  host. Pin lookups can now see samples enabled by the workflow or its imports.
- **During validation**, use the configured action mode until feature
  validation returns a valid override. Only that build uses the override for
  subsequent action references.
- **During generation**, use the receiving host's trial, dry-run and
  environment settings directly. Check original declarations before dry-run
  filtering and apply environment overrides to emitted jobs, not caller data.

## Alternatives Considered

Keeping a single policy lookup would still make early checks depend on
unrelated inputs. Binding every feature at build entry would make an
unvalidated action mode visible to earlier checks.

## Consequences

A caller can reuse the same input for a normal build, a dry run and another
normal build without changing either normal result. The next workflow still
starts with the host's configured action mode. New source checks must not
assume that build-specific choices are available.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
