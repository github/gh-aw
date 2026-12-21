---
title: Inline Sub-Agents
description: Define sub-agents directly inside a workflow markdown file using a level-2 heading delimiter.
sidebar:
  order: 645
---

An inline sub-agent is a named agent definition embedded in a workflow markdown file instead of a separate agent file. Its frontmatter and instructions go in a dedicated `## agent:` section.

## Syntax

Start a block with a level-2 heading:

```markdown
## agent: `name`
```

A matching `## end agent: \`name\`` marker bounds the block, even if the block contains other `##` headings. Without one, the block ends at the next `##` heading or end of file.

### Explicit end marker

Add a closing heading to bound the block explicitly:

```markdown
## agent: `file-summarizer`
---
description: Summarizes files
---
You are a file summarization assistant.
## end agent: `file-summarizer`
```

Use an explicit end marker when the block appears mid-document (for example, via an [import](/gh-aw/reference/imports/)) or when the instructions need `##` headings.

When a block is brought in via `{{#runtime-import ...}}` without an end marker, the resolver inserts one at the implicit boundary so the import cannot swallow later content. An explicit marker is still recommended.

### Name constraints

Names must start with a lowercase letter (`a–z`) and may contain only `a–z`, `0–9`, `_`, and `-`. Examples: `file-summarizer`, `code_reviewer`, `pr-analyst`.

### Structure

Each block has optional YAML frontmatter between `---` delimiters, then the instructions. See the example below.

## Frontmatter fields

| Field | Required | Description |
|---|---|---|
| `model` | No | AI model, alias, `auto`, or explicit router value (`router`, `router/economy`, `router/balanced`, `router/robust` on built-in engines with AWF v0.29.25+). Defaults to the parent workflow's model. |
| `description` | For Pi and Codex | Short description of the sub-agent's purpose. |
| `tools` | No | Pi accepts a comma-separated string or list of tool names, restricted by the parent workflow's tool policy. |

## Runtime behavior

Even with a pinned main agent, a bare `small`, `medium`, or `large` child uses [model routing](/gh-aw/reference/model-routing/#choose-a-routing-level) at the economy, balanced, or robust level. Use `medium` rather than `large` for balanced cost. Staging is limited to 16 routed roles and a 1 MiB aggregate payload; explicit router roles that exceed either limit fail, while automatic size aliases that do not fit retain normal alias lookup. Shadowed aliases, parameterized aliases, and children with `model-routing: false` also keep normal alias lookup.

At runtime, each block is extracted to a path the engine reads natively:

Copilot and Claude copies also get a compiler-approved name (defaulting to the block name) and a derived description so native discovery can register them. Experiment-selected models are preserved through prompt rendering.

| Engine | Destination path |
|--------|-----------------|
| `copilot` | `.github/agents/<name>.agent.md` |
| `claude` | `.claude/agents/<name>.md` |
| `codex` | `.codex/agents/<name>.md` |
| `gemini` | `.gemini/agents/<name>.md` |
| `pi` | `.pi/agents/<name>.md`, restored into the managed Pi user scope |

Codex discovers custom agents only from TOML role files. Before Codex starts, the harness converts each staged sub-agent into `$CODEX_HOME/agents/<name>.toml`, with its `name`, `description`, the Markdown body as `developer_instructions`, and the resolved `model` (a `?effort=` parameter becomes `model_reasoning_effort`). The main agent invokes it with `spawn_agent` and `agent_type: "<name>"`. Roles inherit the main agent's provider, tools, and MCP servers; `tools:` is not applied. Codex calls models only through `/responses`, so an alias resolves only among models whose `supported_endpoints` in the provider's AWF `/reflect` catalogue include `/responses` (paths for Copilot, protocol names such as `responses` for native providers). For example, `large` resolves to a GPT model, not Claude. An exact model without `/responses`, or an alias matching only such models, fails with cause `unsupported_endpoint`. If a sub-agent's model cannot be resolved, or its definition cannot be parsed or written, Codex does not start.

When [automatic tier selection](/gh-aw/reference/model-routing/#which-engines-can-route) is available, a Codex child with `model: auto` and no `models.auto` override gets both its model and `model_reasoning_effort` from AWF. Children that omit `model` or use `inherit` do not invoke the selector.

With AWF v0.29.25 or newer and the model catalogue enabled, Copilot (CLI and SDK), Claude, Codex, and Pi sub-agents can declare `model: router`, `router/economy`, `router/balanced`, or `router/robust`, whether the main agent is routed or pinned. On eligible workflows (no `model-routing: false`, no shadowed `models.auto` alias), unshadowed `model: auto`, including `<provider>/auto` and `auto?effort=...`, uses the same router-backed path. Opted-out or ineligible workflows fall back to tier-only or compatibility selection. The host stages each routed child's prompt and provider before AWF starts, so AWF can classify and resolve them read-only through `POST /select-model`. Explicit router values with query parameters (such as `router/economy?effort=high`), unknown `router/*` names, and unsupported providers or launchers fail compilation. See [Model Routing](/gh-aw/reference/model-routing/#sub-agents-and-threat-detection) for eligibility rules.

Use the managed AWF launcher and give each routed sub-agent a distinct role name starting with a letter or digit. On Copilot, Claude, and Codex, put the instructions in the Markdown body; a frontmatter description alone is not enough. Declare router models as literals, not as experiment variants or in body-level runtime imports. If Pi cannot apply the selected model, launch stops rather than recording conflicting selections.

Pi exposes a managed `subagent` tool in CLI, SDK, RPC, and bare modes. It takes one declared agent and task, for example `{"agent":"file-summarizer","task":"Summarize README.md"}`. Aliases such as `small` resolve against the parent's provider inventory; cross-provider delegation is rejected. See [Pi sub-agents](/gh-aw/reference/engines/pi/#sub-agents) for controls and limitations.

To use a sub-agent, name it in the parent workflow prompt, as the example below does.

## Example: File Summarization Sub-Agent

The following excerpt shows a full workflow that defines and uses an inline sub-agent.

```aw wrap
---
on:
  workflow_dispatch:

engine: copilot
---

# File Summary Task

Use the `file-summarizer` sub-agent to summarize `README.md` and add a comment
to the current pull request with the result.

## agent: `file-summarizer`
---
model: claude-haiku-4.5
description: Summarizes the content of a file in a few concise sentences
---
You are a file summarization assistant. When given a file path, read the file
and return a brief summary (2–4 sentences) describing its purpose and key
contents. Be concise and factual.
```

The sub-agent block at the bottom is extracted before the run and does not affect the parent's instructions.

## Example: Multiple Sub-Agents in One Workflow

A workflow can define several blocks, each bounded as described above.

```aw wrap
## agent: `summarizer`
---
model: claude-haiku-4.5
description: Summarizes files concisely
---
Summarize the given file in 2–4 sentences.

## agent: `reviewer`
---
model: claude-sonnet-4.5
description: Reviews code for quality issues
---
Review the given code for bugs, style issues, and potential improvements.
```

## Learn More

- [Importing Copilot Agent Files](/gh-aw/reference/copilot-custom-agents/) for agents stored in `.github/agents/`
- [DeterministicOps](/gh-aw/patterns/deterministic-ops/) for combining deterministic steps with AI reasoning
- [Markdown](/gh-aw/reference/markdown/) for workflow markdown syntax
- [Workflow Structure](/gh-aw/reference/workflow-structure/) for overall file organization
- [Frontmatter](/gh-aw/reference/frontmatter/) for YAML configuration options
