---
title: Imports
description: Learn how to modularize and reuse workflow components across multiple workflows using the imports field in frontmatter for better organization and maintainability.
sidebar:
  order: 325
---

## Syntax

Use `imports:` in frontmatter or `{{#runtime-import ...}}` in markdown to share workflow components across multiple workflows.

```aw wrap
---
on: issues

engine: copilot

imports:
  - shared/common-tools.md
  - shared/mcp/tavily.md
---

# Your Workflow

Workflow instructions here...
```

### Parameterized imports (`uses`/`with`)

Shared workflows that declare an `import-schema` accept runtime parameters. Use the `uses`/`with` form to pass values:

```aw wrap
---
on: issues

engine: copilot

imports:
  - uses: shared/mcp/serena.md
    with:
      languages: ["go", "typescript"]
---
```

`uses` is an alias for `path`; `with` is an alias for `inputs`.

The compiler also embeds the connector declarations shipped with its gh-aw
release. Import one by its short name, such as `connector:linear`; this uses
the bundled declaration without fetching a repository file. For parameters,
write `uses: connector:linear` with the usual `with` mapping. Importing still
does not select capabilities, approve network access, grant resources, or
provision credentials. Use a local path or pinned URL when a workflow needs a
customized declaration.

In nested frontmatter imports, relative paths (not starting with `.github/` or `/`; see [Path Resolution](#path-resolution)) such as `shared/graders/recurrence-determinism.md` resolve from the root workflow directory. Bare names (`common.md`) and `./` paths resolve from the importing file. Lock-file hashes follow the same rules, so changes to nested components invalidate the importing workflow's lock.

Conditional frontmatter imports are not supported. To vary prompt content by experiment, keep imports unconditional and wrap an optional `{{#runtime-import? ...}}` in an `{{#if experiments.<name> ...}}` block. The optional form is not promoted to lock-file macros, so it is injected only when the condition is true at runtime.

### Single-import constraint

A file can appear at most once in an import graph. Repeated imports with identical `with` values are silently deduplicated; different `with` values are a compile-time error:

```
import conflict: 'shared/mcp/serena.md' is imported more than once with different 'with' values.
An imported workflow can only be imported once per workflow.
  Previous 'with': {"languages":["go"]}
  New 'with':      {"languages":["typescript"]}
```

In markdown, `{{#runtime-import filepath}}` injects another file's content into the body at that position, for reusable prompt snippets, tone instructions, or reference material.

Runtime-imported markdown shares the main workflow's compiler-selected non-secret bindings (`env.*`, compound expressions, and conditions). gh-aw validates the whole nested local runtime-import tree at compile time. Job-output references must be available before activation, such as `${{ needs.pre_activation.outputs.activated }}`. Runtime imports accept only local files under `.github` or explicit `.agents/` paths and never fetch from the network. For external content, put the URL in the prompt and let the agent retrieve it inside the AWF sandbox under the configured network policy. Frontmatter compile-time imports are unchanged.

```aw wrap
---
on: schedule

engine: copilot
---

{{#runtime-import .github/shared/editorial.md}}

# Daily Report

Generate the daily report.
```

Use `{{#runtime-import? filepath}}` to silently skip a missing file instead of failing:

```aw wrap
{{#runtime-import .github/shared/editorial.md}}    # required — fails if missing
{{#runtime-import? .github/shared/optional.md}}    # optional — skipped if missing
```

Paths resolve within `.github`, with or without the `.github/` prefix (`.github/shared/editorial.md` and `shared/editorial.md` are the same file). Compile-time imports may follow symlinks only if the target stays inside the allowed folder (`.github`, or `.agents` for `/.agents/` imports). The allowed folder itself must not be a symlink, and dangling symlinks or symlinked parents that escape it are rejected. File reads stay confined to the folder selected during resolution, even with `inlined-imports: true` or if symlinks change after validation. Nested folders named `.github` or `.agents` do not change this boundary. See [Runtime Imports](/gh-aw/reference/templating/#runtime-imports) for line ranges and security details.

## Shared Workflow Components

Files without a trigger event are shared workflow components. They are validated, importable by other workflows, and not compiled into standalone GitHub Actions. Shared components may also define import-safe `on` keys (`skip-if-match`, `skip-if-no-match`, `skip-roles`, `skip-bots`, `github-token`, `github-app`) plus the top-level `ambient-folders` field.

Comment-only frontmatter counts as present and yields an empty frontmatter map. Only missing or whitespace-only frontmatter is rejected.

If you often import the same pair together, bundle them into one shared file:

```aw wrap
---
on:
  schedule: daily

engine: copilot

imports:
  - shared/reporting-otlp.md
---
```

`shared/reporting-otlp.md` combines `shared/reporting.md` and `shared/otlp.md` for telemetry-enabled reporting workflows.

Shared OTLP configuration can reference whole values such as `${{ github.aw.metadata.<key> }}` in `observability.otlp.attributes` and `observability.otlp.resource-attributes`. These resolve at compile time against each importing root workflow's `metadata` map, so callers need not pass them as inputs. Only simple, existing keys work, and only explicitly selected values are exported.

## Compile-time constants (`constants`)

`constants:` declares literal values reusable with YAML anchors (`&name`) and
aliases (`*name`). Anchors declared under `constants` are also available to
workflows that import the component, including through nested imports.
References resolve before schema validation and workflow generation, not at
GitHub Actions runtime. The `constants` field is not emitted in the lock.

A shared defaults fragment can declare the model once:

```aw wrap
---
constants:
  model: &fleet-model gpt-5.1
model: *fleet-model
---
```

An importing workflow can use the same literal as a reusable-workflow input
default while keeping a runtime override:

```aw wrap
---
imports: [shared/defaults.md]
on:
  workflow_call:
    inputs:
      model:
        type: string
        default: *fleet-model
engine:
  id: copilot
  model: ${{ inputs.model }}
---
Summarize the repository.
```

Changing only the fragment's constant and recompiling updates the lock's
literal input default. An explicit input `default` is never replaced: use
`default: gpt-4.1`, for example, to select a different default. No input name or
model binding receives automatic inheritance; inheritance is requested with an
alias, and works in any YAML value, not only input defaults.

Constants can be strings, numbers, booleans, nulls, arrays, or mappings. Their
resolved values must not contain `${{ }}` expressions. Normal YAML aliases and
merge keys can reference them; aliases do not interpolate inside strings or
Markdown. Destination fields still enforce their usual types.

Only anchors under `constants` are exported; other anchors remain file-local.
When resolving imported references, exported anchor names must be unique across
the import graph; duplicate names and missing references are errors. The normal
import precedence for fields such as `model` is unchanged. Import paths must be
literal so the constant-resolution pass can discover dependencies; `with`
parameters remain part of the later import stage, not constant declarations.
Wrapper workflows cannot read these constants at runtime.

## Import Schema (`import-schema`)

`import-schema` declares a typed parameter contract. Callers pass values via `with`, and the compiler validates them and substitutes them into the frontmatter and body.

```aw wrap
---
# shared/deploy.md — no 'on:' field, shared component only
import-schema:
  region:
    type: string
    required: true
  environment:
    type: choice
    options: [staging, production]
    required: true
  count:
    type: number
    default: 10
  languages:
    type: array
    items:
      type: string
    required: true
  config:
    type: object
    description: Configuration object
    properties:
      project:
        type: string
        required: true
      timeout:
        type: number
        default: 30
---

Deploy ${{ github.aw.import-inputs.count }} items to ${{ github.aw.import-inputs.region }}.
Project: ${{ github.aw.import-inputs.config.project }}.
Languages: ${{ github.aw.import-inputs.languages }}.
```

### Supported types

| Type | Description | Extra fields |
|------|-------------|--------------|
| `string` | Plain text value | `maxLength`, `pattern` |
| `number` | Numeric value | — |
| `integer` | Whole numeric value | `minimum`, `maximum` |
| `boolean` | `true`/`false` | — |
| `choice` | One of a fixed set of strings | `options: [...]` |
| `array` | Ordered list of values | `items.type` (element type), `items.maxLength` (string items) |
| `object` | Key/value map | `properties` (one level deep) |

Each field supports `required: true` and an optional `default` value. Numeric
and integer fields may set inclusive `minimum` and `maximum` bounds.
For string array items, `items.maxLength` limits the number of Unicode code points.
String fields may set `maxLength` (Unicode code points) and `pattern`, a Go RE2
regular expression; anchor it with `^` and `$` to constrain the whole value.
Both apply only to supplied `with` values, not to defaults.

### Accessing inputs in shared workflows

Use `${{ github.aw.import-inputs.<key> }}` for top-level values and dotted notation for object sub-fields (e.g. `${{ github.aw.import-inputs.config.project }}`). Substitution applies to frontmatter and body, so inputs can drive any field, such as `mcp-servers` or `runtimes`. Values used in prompt bodies must be non-secret; environment filtering cannot identify credentials deliberately supplied as input text.

### Calling a parameterized shared workflow

```aw wrap
---
on: issues

engine: copilot

imports:
  - uses: shared/deploy.md
    with:
      region: us-east-1
      environment: staging
      count: 5
      languages: ["go", "typescript"]
      config:
        project: release-dashboard
        timeout: 60
---
```

The compiler validates `required` fields, `choice` options, array element types and length bounds, and object `properties`. Unknown keys are compile-time errors.

## Path Resolution

Imports resolve by path format:

### Relative paths (default)

Paths without a `.github/`, `/`, or `owner/repo/` prefix resolve relative to the importing workflow's directory (`.github/workflows/` by default).

```aw wrap
---
on: issues

engine: copilot

imports:
  - shared/common-tools.md        # → .github/workflows/shared/common-tools.md
  - ../agents/helper.md           # → .github/agents/helper.md (.. goes up from .github/workflows/)
---
```

### Repo-root-relative paths

Paths starting with `.github/` or `/` resolve from the repository root. Absolute paths (`/`) must point inside `.github/` or `.agents/`; any other prefix is rejected at compile time.

```aw wrap
---
on: pull_request

engine: copilot

imports:
  - .github/agents/code-reviewer.md   # resolved from repo root
  - .github/workflows/shared/app.md   # resolved from repo root
---
```

Use this form when workflows in different directories need the same stable import path, and for files under `.github/agents/`.

The object form (`uses: ".github/workflows/connectors/jira.md"`) follows the same rules. Compilation and activation hash checks resolve `.github/` imports from the repository root, including nested imports, and hash their frontmatter and bodies, regardless of the checkout directory's name. Missing local imports fail compilation; they are never treated as optional.

### Cross-repo imports

Paths matching `owner/repo/path@ref` are fetched from GitHub at compile time. The `@ref` suffix can be a tag (`@v1.0.0`), branch (`@main`), or commit SHA. Remote imports are cached by commit SHA in `.github/aw/imports/` for offline compilation; local imports are never cached. See [Adding Existing Workflows](/gh-aw/setup/working-with-workflows/#adding-existing-workflows) for installation flows.

```aw wrap
---
on: issues

engine: copilot

imports:
  - acme-org/shared-workflows/shared/reporting.md@v2.1.0   # pinned to a tag
  - acme-org/shared-workflows/shared/tools.md@main         # track a branch
  - acme-org/shared-workflows/shared/helpers.md@abc1234    # locked to a SHA
---
```

### Section references and optional imports

Append `#SectionName` to import one section from a markdown file:

```
imports:
  - shared/tools.md#WebSearch
```

Append `?` to skip a missing file instead of failing compilation. This works in frontmatter and body directives:

```yaml
# Frontmatter — optional
imports:
  - shared/optional-tools.md?
```

```aw wrap
# Body — optional content injection
{{#runtime-import? .github/shared/optional.md}}
```

## Agent Files

Agent files in `.github/agents/` add specialized instructions to the AI engine. Import them as local or remote paths. Files under `.github/agents/` are recognized automatically, and a workflow may import only **one agent file**.

```yaml wrap
---
on: pull_request
engine: copilot
imports:
  - .github/agents/code-reviewer.md                                       # local
  - githubnext/shared-agents/.github/agents/security-reviewer.md@v1.0.0   # remote, pinned
---
```

Remote agent imports support the same `@ref` versioning and SHA-keyed caching as other remote imports.

## Frontmatter Merging

### Allowed Import Fields

Shared workflow files (without `on:` field) can define the fields below. Other fields generate warnings and are ignored. Agent files (`.github/agents/*.md`) may additionally define `name` and `description`.

| Field | Purpose |
|-------|---------|
| `import-schema` | Parameter schema for `with` validation and input substitution |
| `tools` | Tool configurations (`bash`, `web-fetch`, `github`, `mcp-*`, etc.) |
| `cache` | Dependency cache configurations |
| `mcp-servers` | Model Context Protocol server configurations |
| `mcp-scripts` | MCP Scripts configurations |
| `services` | Docker services for workflow execution |
| `safe-outputs` | Safe output handlers and configuration |
| `network` | Network permission specifications |
| `permissions` | GitHub Actions permissions (validated, not merged) |
| `runtimes` | Runtime version overrides (node, python, go, etc.) |
| `runs-on` | Runner specification for the agent job |
| `plugins` | Agent Plugin references |
| `secret-masking` | Secret masking steps |
| `env` | Workflow-level environment variables |
| `pre-agent-steps` | Steps that run after artifacts download, before engine execution |
| `post-steps` | Steps that run after engine execution |
| `jobs` | Additional jobs and supported built-in job customizations |
| `github-app` | GitHub App credentials for token minting |
| `checkout` | Checkout configuration for the agent job |
| `engine.mcp` | MCP gateway timeouts (`tool-timeout`, `session-timeout`); the importing workflow always supplies the engine identifier |

### Field-Specific Merge Semantics

Step fields merge in dependency order: a file's steps follow those of everything it imports and precede those of anything that imports it. Ties keep declaration order, and circular imports fail at compile time. Other fields use discovery order (direct imports first, then nested), so first-wins scalar precedence is unchanged.

| Field | Merge strategy |
|-------|---------------|
| `tools:` | Deep merge; `allowed` arrays concatenate and deduplicate. Other MCP tool conflicts fail. |
| `cache:` | Imported entries are appended in discovery order, followed by entries from the main workflow. |
| `mcp-servers:` | Imported servers override same-named main servers; first-wins across imports. |
| `network:` | `allowed` domains union (deduped, sorted). Main `mode` and `firewall` take precedence. |
| `permissions:` | Validation only. Main must declare all imported permissions at sufficient levels (`write` ≥ `read` ≥ `none`). |
| `safe-outputs:` | Each type may be defined once; explicit main settings override imports. Duplicate types across imports fail. System reporting settings and `require-agent-success` follow the rules below. |
| `runtimes:` | Main overrides imports; imported values fill unspecified fields. |
| `runs-on:` | The main workflow's value takes precedence; otherwise the first imported value is used. Runner labels, label arrays, and runner-group objects are supported. |
| `plugins:` | Union by plugin path. Identical refs are deduplicated; compatible semantic versions select the highest version. Incompatible majors or conflicting non-semver refs fail. |
| `services:` | All services merge; duplicate names fail compilation. |
| `github-app:` | Main takes precedence; otherwise the first imported value is used. |
| `checkout:` | Imported entries are appended. For duplicate `(repository, path)` pairs, the main entry wins, and first-seen wins for `ref`. Auth is mutually exclusive, and `checkout: false` in main disables all checkout, including imported entries. |
| `engine.mcp` | First-wins across imports. Shared files may define only `mcp.tool-timeout` and/or `mcp.session-timeout`; the importing workflow's engine identifier always wins. |
| `steps:` | Imported steps are prepended to main in dependency order. |
| `pre-agent-steps:` | Imported pre-agent steps are prepended to main in dependency order. |
| `post-steps:` | Imported post-steps are appended after main in dependency order. |
| `jobs:` | Imported jobs are added and main definitions win. Same-named jobs follow [Importing Top-level `jobs:`](#importing-top-level-jobs). |
| `safe-outputs.jobs` | Names must be unique; duplicates fail. Order is determined by `needs:` dependencies. |
| `env:` | Main env vars take precedence. Duplicate keys across imports fail compilation; move the override to the main workflow. |

For the auto-enabled system handlers `report-missing-tool`, `report-missing-data`, `noop`, and `report-incomplete`, an explicit imported setting overrides an implicit default even when the main workflow declares other safe outputs. An imported `false` suppresses the handler's issue creation; the reporting tool remains available to record the outcome. Later imports that omit the setting do not restore issue creation. An explicit setting in the main workflow takes precedence.

For example, a shared workflow can suppress missing-tool and missing-data issues:

```aw wrap
safe-outputs:
  report-missing-tool: false
  report-missing-data: false
```

For [`require-agent-success`](/gh-aw/reference/safe-outputs/#require-agent-success-require-agent-success), an explicit main-workflow value wins. Otherwise, any imported `true` enables the publication gate.

Example — `tools.bash.allowed` merging:

```aw wrap
# main.md: [write]
# import:  [read, list]
# result:  [read, list, write]
```

### Importing Steps

Define reusable pre-execution steps, such as token rotation or gate checks, in a shared file:

```aw title="shared/rotate-token.md" wrap
---
description: Shared token rotation setup
steps:
  - name: Rotate GitHub App token
    id: get-token
    uses: actions/create-github-app-token@v1
    with:
      client-id: ${{ vars.APP_ID }}
      private-key: ${{ secrets.APP_PRIVATE_KEY }}
---
```

Any workflow that imports this file gets the rotation step prepended before its own steps:

```aw title="my-workflow.md" wrap
---
on: issues
engine: copilot
imports:
  - shared/rotate-token.md
permissions:
  contents: read
  issues: write
steps:
  - name: Prepare context
    run: echo "context ready"
---

# My Workflow

Process the issue using the rotated token from the imported step.
```

Imported steps run **before** the main workflow's steps, in the dependency order described in [Field-Specific Merge Semantics](#field-specific-merge-semantics).

### Importing Secret Masking Steps

`secret-masking.steps` defines custom redaction hooks that run after built-in secret redaction and before artifact upload. Imported hooks are appended to the workflow's hooks.

Built-in redaction scans supported text under `/tmp/gh-aw` and `${RUNNER_TEMP}/gh-aw`. Configured secrets, built-in token patterns, and runtime masks are matched together, so overlapping credentials cannot evade redaction through fragmentation or encoding changes. Malformed ordinary JSON is treated as text.

Custom redactors need writable files. A readable, non-writable file (such as a container-owned log) is atomically replaced with an owner-only, runner-owned copy. If its parent directory is also read-only (such as a Go module cache), the file's mode is changed in place instead. Neither path bypasses file locks or inaccessible directories. Hooks for files outside the built-in scan must prepare writable files and avoid symbolic links.

Executable safe-output JSON/JSONL keeps public field names, aliases, and enum values from the bundled tool schemas, so a mask cannot rename `body` or change a review's message type. Free-form values and arbitrary nested keys are still redacted. Malformed executable records, or mask conflicts with custom message types, top-level fields, or control data, fail closed: the source is removed and redaction fails rather than publishing a corrupted message. Ordinary logs do not get these protocol exceptions.

Hooks must tolerate files that are absent or disappear before reading (`ENOENT`), because earlier cleanup can remove them. Do not create empty placeholders for missing logs or outputs. Hooks run during workspace redaction in the agent job. Graders run later in conclusion against the redacted in-memory session and never read source files or rerun hooks.

Permission errors and other redaction failures are not the same as missing files. Report them explicitly and remove any unsanitized artifact source before upload rather than skipping it or using `continue-on-error`. Stop log writers before redaction so they cannot append sensitive content after sanitization.

### Importing MCP Servers

Define an MCP server configuration once and import it wherever needed:

```aw title="shared/mcp/tavily.md" wrap
---
description: Tavily web search MCP server
mcp-servers:
  tavily:
    url: "https://mcp.tavily.com/mcp/?tavilyApiKey=${{ secrets.TAVILY_API_KEY }}"
    allowed: ["*"]
network:
  allowed:
    - mcp.tavily.com
---
```

Consumers import it with `imports: [shared/mcp/tavily.md]`.

By default, `shared/azure-auth.md` signs in the Azure CLI for the agent sandbox only; that session isn't available inside MCP containers. For Azure MCP, import it with `azure-mcp: true` and use the official Azure MCP image (see [Azure shared imports](/gh-aw/guides/mcps/#azure-shared-imports-oidc-azure-devops-azure-mcp)). For Azure DevOps, import `".github/workflows/connectors/azure-devops.md"` instead (see [Connectors](/gh-aw/reference/connectors/#azure-devops)). That import alone grants no tools or safe outputs and does not acquire an Entra token.

### Importing MCP Gateway Settings

Shared files can export `engine.mcp.tool-timeout` and `engine.mcp.session-timeout` without an engine identifier, because the importing workflow always provides the engine.

```aw title="shared/mcp/slow-backend.md" wrap
---
description: MCP gateway settings for slow-backend MCP servers
engine:
  mcp:
    tool-timeout: 5m     # Allow up to 5 minutes per tool call
    session-timeout: 2h  # Keep MCP sessions alive for long-running workflows
---
```

The importing workflow's own `engine.mcp` settings take precedence. Among imports, the first file that declares a value for a timeout wins.

### Importing Top-level `jobs:`

Top-level `jobs:` from a shared workflow merge into the importing workflow's lock file. Execution order still follows `needs`, so a shared job can run before or after other jobs:

```aw title="shared/build.md" wrap
---
description: Shared build job that compiles artifacts for the agent to inspect

jobs:
  build:
    runs-on: ubuntu-latest
    needs: [activation]
    outputs:
      artifact_name: ${{ steps.build.outputs.artifact_name }}
    steps:
      - uses: actions/checkout@v7
      - name: Build
        id: build
        run: |
          npm ci && npm run build
          echo "artifact_name=build-output" >> "$GITHUB_OUTPUT"
      - uses: actions/upload-artifact@v4
        with:
          name: build-output
          path: dist/

steps:
  - uses: actions/download-artifact@v4
    with:
      name: ${{ needs.build.outputs.artifact_name }}
      path: /tmp/build-output
---
```

Import it so the `build` job runs before the agent and its artifacts are available as pre-steps:

```aw title="my-workflow.md" wrap
---
on: pull_request
engine: copilot
imports:
  - shared/build.md
permissions:
  contents: read
  pull-requests: write
---

# Code Review Workflow

Review the build output in /tmp/build-output and suggest improvements.
```

When imports and the main workflow define the same job, output names under `jobs.<job-id>.outputs` are combined. The main workflow wins duplicate names, and later-discovered imports win over earlier ones. An output-only job (one whose sole field is `outputs`) keeps the existing body and injected steps.

Main workflow job fields retain precedence. Among imports, the later job body wins when it injects steps; otherwise the earlier body is kept. Scalar and map fields come from the selected body, not a deep merge, and regular steps from conflicting custom jobs are not concatenated.

Compilation rejects output expressions that reference regular step IDs discarded by this selection, in dot or bracket notation. References to retained regular, setup, or pre-steps are allowed, and output precedence applies first, so a main-workflow override can replace an unsafe imported expression. Unrelated unknown step references are not validated.

### Importing Jobs via `safe-outputs.jobs`

Jobs under `safe-outputs:` can be shared and become callable MCP tools during execution:

```aw title="shared/notify.md" wrap
---
description: Shared notification job
safe-outputs:
  notify-slack:
    description: "Post a message to Slack"
    runs-on: ubuntu-latest
    output: "Notification sent"
    inputs:
      message:
        description: "Message to post"
        required: true
        type: string
    steps:
      - name: Post to Slack
        env:
          SLACK_WEBHOOK: ${{ secrets.SLACK_WEBHOOK_URL }}
          MESSAGE: ${{ inputs.message }}
        run: |
          curl -s -X POST "$SLACK_WEBHOOK" \
            -H "Content-Type: application/json" \
            -d "{\"text\":\"$MESSAGE\"}"
---
```

Consumers import it with `imports: [shared/notify.md]` and instruct the agent to call `notify-slack` when appropriate.

## Self-Contained Lock Files (`inlined-imports: true`)

`inlined-imports: true` embeds all imported content in the compiled `.lock.yml` at compile time. The result is a **self-contained** lock file that needs no file-system access or cross-repository checkout at runtime.

Enable it when runtime import resolution would otherwise fail, especially for:

- **Cross-organization `workflow_call`** runs, where the caller's `GITHUB_TOKEN` cannot check out the callee repository's `.github` folder and Git returns `fatal: repository '...' not found`.
- **Repository rulesets**, where workflows running as [required status checks](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets) cannot access other repo files and fail with `ERR_SYSTEM: Runtime import file not found`.

Bundling avoids that lookup:

```aw wrap
---
on:
  workflow_call:

engine: copilot

inlined-imports: true

imports:
  - shared/common-tools.md
  - shared/security-setup.md
---

# Platform Gateway Workflow

Workflow instructions here.
```

After adding the flag, recompile:

```bash
gh aw compile my-workflow
```

**Trade-off**: the compiled `.lock.yml` is larger because imported content is embedded inline.

> [!NOTE]
> With `inlined-imports: true`, changes to an imported file take effect only after recompiling. Commit and push the updated `.lock.yml`.
>
> `inlined-imports: true` cannot be combined with agent file imports (`.github/agents/` files). If your workflow imports a custom agent file, remove it before enabling inlined imports.

## Learn More

- [Adding Existing Workflows](/gh-aw/setup/working-with-workflows/#adding-existing-workflows) - Installing workflows with `gh aw add`
- [Frontmatter](/gh-aw/reference/frontmatter/) - Configuration options reference
- [MCPs](/gh-aw/guides/mcps/) - Model Context Protocol setup
- [Safe Outputs](/gh-aw/reference/safe-outputs/) - Safe output configuration details
- [Network Configuration](/gh-aw/reference/network/) - Network permission management
