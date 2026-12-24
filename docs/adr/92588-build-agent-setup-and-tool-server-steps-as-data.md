# ADR-92588: Build Agent Setup and Tool Server Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92588, issue #92566, ADR-92511

## Context

The agent job runs runtime setup, starts tool servers (MCP scripts, the MCP gateway, safe outputs), and sets up proxies. These steps decide which secrets each tool server receives and what the agent can reach. They are currently assembled as YAML text, so a reviewer or check must read generated YAML to see which secrets a server gets.

Issue #92566 asks that these steps be built from named fields. Each tool server should keep the same command, settings, secrets, and network access. Every secret must stay masked in logs. Step order and conditions must not change, and lock files must stay byte-for-byte unchanged.

Two kinds of step do not fit a typed renderer. The steps that write authored tool files and metadata, and the gateway launch step, can contain Actions expressions in tool scripts, descriptions, and gateway mounts. The typed renderer would reject these.

## Decision

Build the runtime setup, MCP scripts, MCP gateway, safe-outputs, and proxy steps of the agent job from named typed step fields. Each builder takes only the settings and workflow sections it uses. The MCP scripts server receives each tool's own secrets. The API key is still masked as soon as it is generated.

Keep the two steps that write authored tool files and metadata, and the gateway launch step, as text for now. This preserves existing workflows without rewriting author input. Prompt, engine, and result steps are out of scope.

## Alternatives Considered

- **Keep text builders and grow the lint allowlists.** This needs no new types. Each builder keeps its own indentation and quoting, and the step and scope exception lists keep growing. The current change removes 141 exception lines from `pkg/linters/stepyaml/steps.txt` and `pkg/linters/broadparam/exceptions.txt`, which shows the cost of that path.
- **Convert every step in the agent job, including the authored-text steps, in one change.** This gives one representation everywhere. It is rejected because tool scripts, descriptions, and gateway mounts can contain Actions expressions that the typed renderer would reject, and the change would be much larger.

## Consequences

**Positive**

- A check can read each tool server's secrets and settings from named fields, without parsing generated YAML.
- The step and scope exceptions for this code are removed, as the issue requires.
- Each builder's inputs are narrowed to the settings it uses, which makes dependencies easier to review.

**Negative**

- Two rendering paths remain. The authored-text steps and the gateway launch step still use text, so reviewers must reason about both.
- The diff touches about 51 files in `pkg/workflow`. Review load and regression risk are high.
- One tested output changed its quoting. The `aw_info` feature assertions now expect escaped quotes (`\"gh-aw-detection\":true`). This is not yet confirmed against the requirement that lock files stay byte-for-byte unchanged. The author must verify this before merge.

Drafted by the Design Decision Gate from PR #92588 evidence (PR body, linked issue #92566, and the changed files). The author should review and complete it.
