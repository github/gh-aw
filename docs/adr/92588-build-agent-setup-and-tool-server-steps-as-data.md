# ADR-92588: Build Agent Setup and Tool Server Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92588, issue #92566, ADR-92511

## Context

The agent job runs runtime setup, starts tool servers (MCP scripts, the MCP gateway, safe outputs), and sets up proxies. These steps decide which secrets each tool server receives and what the agent can reach. They are currently assembled as YAML text, so a reviewer or check must read generated YAML to see which secrets a server gets.

Issue #92566 asks that these steps be built from named fields. Each tool server should keep the same command, settings, secrets, and network access. Every secret must stay masked in logs. Step order and conditions must not change, and lock files must stay byte-for-byte unchanged.

Tool scripts, descriptions and gateway mounts can contain Actions expressions. The typed renderer rejects expressions in scripts. On Windows, moving module imports to the typed renderer also changes when the setup directory is resolved.

## Decision

Build runtime setup, proxy lifecycle, MCP scripts server configuration and startup, run metadata and output copies from named fields. Keep secret bindings on the server startup step and mask the API key immediately after generation. Preserve blank lines between server steps without adding newlines to their scripts.

Keep the two steps that write authored tool files and metadata, and the gateway launch step, as text. Keep lockdown detection, CLI mounting, both rate-limit snapshots and output ingestion on the existing path until Windows import handling is migrated. Do not change tool access or rewrite authored scripts.

## Alternatives Considered

- **Keep text builders.** Each builder would still own indentation and quoting, and checks would need to parse YAML to inspect secret bindings.
- **Convert every step in the agent job, including the authored-text steps, in one change.** This gives one representation everywhere. It is rejected because tool scripts, descriptions, and gateway mounts can contain Actions expressions that the typed renderer would reject, and the change would be much larger.

## Consequences

**Positive**

- A check can read the MCP scripts server's secrets and settings without parsing generated YAML.
- Converted builders no longer need step-text exceptions.
- Each builder's inputs are narrowed to the settings it uses, which makes dependencies easier to review.

**Negative**

- Two rendering paths remain until authored expressions and Windows imports can be handled without changing existing workflows.

Drafted by the Design Decision Gate and reviewed by the PR author.
