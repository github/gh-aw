# ADR-92508: Build Language Server, Browser, Skill, Sub-Agent and Connector Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92508, issue #92448, ADR-92449 (same approach for the maintenance workflow)

## Context

Language server, browser, skill, sub-agent and connector installers assembled YAML independently. For example, Playwright searched the printed name of an npm step to add a timeout. A change to formatting could silently drop that timeout.

Connector sign-in must preserve staging, permissions and token masking. The agent job must see the generated steps before it computes protected session capture and log redaction. Existing workflows must compile without lock file changes.

## Decision

Build typed run and action steps from the settings each installer needs. Insert them in execution order before collecting secret references. The shared renderer owns quoting, including the distinction between an internal shell option separator and a leading YAML sequence marker.

Keep the public LSP installation method as a thin adapter that renders the typed steps for callers expecting text. The compiler uses the typed steps directly.

Scope is limited to language server, browser, skill, sub-agent, and connector steps. Sandbox and model routing steps are excluded by issue #92448 and stay on the existing text helpers.

## Alternatives Considered

- **Share only text helpers.** Installers would still need to recognize fields in printed YAML.
- **Replace the public LSP method with a typed interface.** This would break callers that expect lines of YAML, including those using nil for secure defaults.

## Consequences

These installers use one rendering path and no longer need their step or scope exceptions. Typed steps still coexist with legacy text until the remaining families migrate. Changes to the shared renderer must preserve both valid YAML and the existing lock file format.

All 384 workflows recompiled without changes. Focused tests covered credential staging, redaction, browser setup, LSP installation and scalar quoting.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
