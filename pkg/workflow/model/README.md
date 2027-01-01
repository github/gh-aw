# Workflow Model

This package defines workflow configuration and compiler-facing value types,
including tools, connectors, triggers, permissions, engines, and safe outputs.
It models configuration rather than implementing the engine runtime.

## Public API

`Workflow` exposes the configured tools and engine and provides helpers for
engine-visible tools and workflow steps. `ToolsConfig` provides helpers for
working with MCP tool configuration. `EngineCapabilities` describes optional
features supported by an engine.

`NewSourceDocument` captures parsed source as a snapshot. Its `Frontmatter`
and `Snapshot` methods return copies so callers can inspect or modify them
without changing the original snapshot. Permission value types and helpers
are in the `permission` subpackage.
