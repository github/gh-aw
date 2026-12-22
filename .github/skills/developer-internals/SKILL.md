---
name: developer-internals
description: "Internal gh-aw architecture: typed settings, feature slices, validation, pure session graders, safe output messages, schema validation, YAML compatibility, MCP logs guardrail, and Go-to-JavaScript calls (pkg/nodejs)."
---


# gh-aw Internal Architecture

Use this reference when working on the gh-aw compiler internals, typed settings decoding, feature slices, validation system, session graders, safe output processing, or MCP server features.

## Table of Contents

- [Validation Architecture](#validation-architecture)
- [Typed Settings Boundary](#typed-settings-boundary)
- [Feature Slices](#feature-slices)
- [Session Graders](#session-graders)
- [Safe Output Messages](#safe-output-messages)
- [Schema Validation](#schema-validation)
- [Calling JavaScript from Go](#calling-javascript-from-go)
- [YAML Compatibility](#yaml-compatibility)
- [MCP Logs Guardrail](#mcp-logs-guardrail)

For new built-in graders or grading-semantic changes, follow
[grader-integration](../grader-integration/SKILL.md) for JavaScript/Go wiring,
parity tests, packaging, specification, and reference updates.

To run JavaScript from Go, use `pkg/nodejs`; never execute or look up `node` elsewhere. See [Calling JavaScript from Go](#calling-javascript-from-go).

## Validation Architecture

The validation system ensures workflow configurations are correct, secure, and compatible with GitHub Actions before compilation.

### Architecture Overview

```mermaid
graph LR
    WF[Authored workflow] --> SC[Source scans and lint]
    WF --> N[Normalize a copy]
    N --> S[Schema and source checks]
    S --> C[Core decoders]
    S --> F[Feature decoders and resolution]
    C --> V[Cross-feature and workflow checks]
    F --> V
    V --> Y[Generated YAML checks]
```

### Centralized Validation

**Location:** `pkg/workflow/validation.go` (core compile-time checks)

After imports and job hooks merge, use `WorkflowData.AgentJobSteps()` for
agent-job checks, including nested parallel steps. Use `AgentStepSections()`
for declaration checks or section-specific policies. Explain any exclusions
at the caller rather than adding policy to the reader.

**Purpose:** General-purpose validation that applies across the entire workflow system

**Key Functions:**
- `validateExpressionSizes()` - Ensures GitHub Actions expression size limits
- `validateContainerImages()` - Verifies Docker images exist and are accessible
- `validateRuntimePackages()` - Validates runtime package dependencies
- `validateGitHubActionsSchema()` - Validates against GitHub Actions YAML schema
- `validateNoDuplicateCacheIDs()` - Ensures unique cache identifiers
- `validateSecretReferences()` - Validates secret reference syntax
- `validateRepositoryFeatures()` - Checks repository capabilities
- `validateHTTPTransportSupport()` - Validates HTTP transport configuration
- `validateWorkflowRunBranches()` - Validates workflow run branch configuration

**When to add validation here:**
- Cross-cutting concerns that span multiple domains
- Core workflow integrity checks
- GitHub Actions compatibility validation
- General schema and configuration validation
- Repository-level feature detection

### Domain-Specific Validation

Keep feature-local checks in the slice. Compiler-wide and core subsystem
checks live in `pkg/workflow/`:

#### Strict Mode Validation

**Files:** `pkg/workflow/strict_mode_validation.go` and the `strict_mode_*.go` validators

Enforces security and safety constraints in strict mode:
- `validateStrictPermissions()` - Refuses write permissions
- `validateStrictNetwork()` - Requires explicit network configuration
- `validateStrictMCPNetwork()` - Requires network config on custom MCP servers
- `validateStrictBashTools()` - Refuses bash wildcard tools

#### Python Package Validation

**File:** `pkg/workflow/pip.go`

Validates Python package availability on PyPI.

#### NPM Package Validation

**File:** `pkg/workflow/npm.go`

Validates NPX package availability on npm registry.

#### Expression Safety

**File:** `pkg/workflow/conditions/expression_safety_validation.go`

This file enforces the workflow-specific expression allowlist and suggests corrections for unsupported references. See `pkg/workflow/conditions/expression_safety_test.go` for examples.

For scanning only, `IsExpression` in `pkg/workflow/conditions/expression_patterns.go` calls `IsWholeExpression` in `pkg/workflow/actionslanguageservice/template.go`. It checks whether one interpolation spans the entire value without validating the expression inside.

### Validation Decision Tree

```mermaid
graph TD
    A[New Validation Requirement] --> K{Only one optional feature?}
    K -->|Yes| L[Validate in its slice]
    K -->|No| B{Security or strict mode?}
    B -->|Yes| C[strict_mode_validation.go]
    B -->|No| D{Only applies to one domain?}
    D -->|Yes| E{Domain-specific file exists?}
    E -->|Yes| F[Add to domain file]
    E -->|No| G[Create new domain file]
    D -->|No| H{Cross-cutting concern?}
    H -->|Yes| I[validation.go]
    H -->|No| J{Validates external resources?}
    J -->|Yes| M[Domain-specific file]
    J -->|No| I
```

### Validation Patterns

#### Allowlist Validation

Used for security-sensitive validation with limited set of valid options:

```go
func validateExpressionSafety(content string) error {
    matches := expressionRegex.FindAllStringSubmatch(content, -1)
    var unauthorizedExpressions []string

    for _, match := range matches {
        expression := strings.TrimSpace(match[1])
        if !isAllowed(expression) {
            unauthorizedExpressions = append(unauthorizedExpressions, expression)
        }
    }

    if len(unauthorizedExpressions) > 0 {
        return fmt.Errorf("unauthorized expressions: %v", unauthorizedExpressions)
    }
    return nil
}
```

#### External Resource Validation

Used for validating external dependencies:

```go
func validateDockerImage(image string, verbose bool) error {
    cmd := exec.Command("docker", "inspect", image)
    output, err := cmd.CombinedOutput()

    if err != nil {
        pullCmd := exec.Command("docker", "pull", image)
        if pullErr := pullCmd.Run(); pullErr != nil {
            return fmt.Errorf("docker image not found: %s", image)
        }
    }
    return nil
}
```

#### Schema Validation

Used for configuration file validation:

```go
func (c *Compiler) validateGitHubActionsSchema(yamlContent string) error {
    schema := loadGitHubActionsSchema()

    var data interface{}
    if err := yaml.Unmarshal([]byte(yamlContent), &data); err != nil {
        return err
    }

    if err := schema.Validate(data); err != nil {
        return fmt.Errorf("schema validation failed: %w", err)
    }
    return nil
}
```

#### Progressive Validation

Apply checks to decoded settings in sequence, returning the first error.
Decode each section once in its owning decoder, return errors on undecodable
shapes, and never read or patch a raw frontmatter map in compiler logic; see
[Typed Settings Boundary](#typed-settings-boundary) and
[Feature Slices](#feature-slices).

For session graders, load
[operational-value-designer](../operational-value-designer/SKILL.md) before
editing compiler, runtime, replay, schema, artifact, or consumer contracts.

<!-- instruction-prefix-end -->


## Typed Settings Boundary

Decode each section once in its owner. Normalize shorthand and propagate
errors. Read authored core fields directly from `WorkflowData` (for example,
`WorkflowData.FrontmatterName`), trigger facts from `WorkflowData.Triggers` and resolved
add-ons at their authored paths (for example, `WorkflowData.Checkout`).
Engine, tools/MCP, safe outputs, connectors,
triggers and Actions settings stay in typed compiler subsystems, not slices.
Normalize connectors on a copy before schema validation; expand them afterward.
Never use the immutable `SourceDocument` as a fallback for effective settings.

### Typed maps vs. redundant untyped copies

Typed maps (`map[string]string` or `map[string]MyConfig`) are valid for
open-ended user keys such as environment variables, custom metadata, or named
experiments. Reading or patching an untyped `map[string]any` copy of the whole
frontmatter alongside typed structs is forbidden.

### Valid read-only raw-map uses (at the edges only)

- **Before decoding**: reading YAML, normalizing shorthand forms, JSON schema
  validation, and discovering imports.
- **Inside a decoder**: parsing the decoder's own section only.
- **Verbatim pass-through**: copying GitHub Actions blocks without interpreting
  them (custom steps, jobs, services, and the authored trigger block).
- **Source hashing**: hashing the immutable authored source.
- **Whole-document scans and rewrites**: security scans, lint rules, and
  codemods over the immutable authored source.

### Invalid reasons to read a raw map

- "The typed value might be missing": fix the decoder or propagate its error.
- "This field is not typed yet": add the typed field in the section's owner.
- "It can be a string or an object": normalize both forms in the decoder.
- "Pass data along by patching the raw map": pass typed values downstream.

See `scratchpad/go-type-patterns.md` for a Go decoder example normalizing a
shorthand form into one typed struct.


## Feature Slices

Name the rule, when its inputs are valid, which callers stop deciding it
and what old path disappears. Pass facts from another feature without
importing it. Explain which host service or job ordering constraint keeps
a new rule in the compiler root.

Give each optional compiler feature one standalone owner package under
`pkg/workflow/feature/<name>/`. Follow `pkg/workflow/feature/excludedenv` for
a minimal slice with no adapter file, and `pkg/workflow/feature/skipconditions`
plus `pkg/workflow/feature_skip_conditions.go` when YAML rendering or
cross-feature checks need an adapter.

- **Outputs:** In `pkg/workflow`, give an adapter its own settings and named
  facts, not the whole workflow. Return concrete values such as `PromptSection`
  or `postAgentOutputs`. Decide related outputs together (MCP scripts logs and
  summary); keep cross-feature policy and explicit placement in the builder.
  Return `firewallDomains` for agent egress, not gateway-only link targets.
  Pair setup and cleanup in `agentStepSlots`; emit them in the agent fragment
  before redaction scans it, not as late-bound job metadata.
  A `conclusionReport` pairs a script and its environment with job outputs and
  status-comment inputs. The conclusion builder places each report by step ID
  and owns work-queue restrictions and shared notification gates.
  Test the producer directly and preserve lock-file bytes.
- **Package boundary**: Go rejects import cycles back to the compiler.
  A feature slice never imports `pkg/workflow` or `pkg/parser`, performs no file
  or network I/O, and never reads another feature's settings. Its unit tests
  run directly without constructing a `Compiler`.
- **Granularity**: Prefer one slice per top-level feature key. Group related
  `on.*` options and companion settings by responsibility. Examples:

| Family slice | Settings owned |
|---|---|
| `skipconditions` | `on.skip-if-match`, `on.skip-if-no-match`, `on.skip-if-check-failing`, `on.skip-roles`, `on.skip-bots`, `on.skip-author-associations` |
| `activationfeedback` | `on.reaction`, `on.status-comment`, `on.issues.lock-for-agent`, `on.issue_comment.lock-for-agent` |
| `activationchecks` | `check-for-updates` (top-level), `on.report-blocked-version`, `on.stale-check`, `on.activation-context` |
| `activationcredentials` | `on.github-token`, `on.github-app` |
| `activationhooks` | `on.steps`, `on.permissions`, `on.restore-memory`, `on.needs` |
| `triggeraccess` | `on.roles`, `on.bots`, `on.allow-bot-authored-trigger-comment`, `user-rate-limit` (top-level) |
| `rungating` | `on.stop-after`, `on.cooldown`, `on.manual-approval`, `on.admission` |
| `commands` | `on.slash_command`, deprecated `on.command`, `on.label_command` |
| `workflowpolicy` | Authored `strict`, `features` |
| `sandbox` | `sandbox`, top-level `docker-image-pull-policy` |
| `memory` | `tools.cache-memory`, `tools.drive-memory`, `tools.comment-memory`, `tools.repo-memory`, `tools.ledger` |
| `budgets` | `max-turns`, `max-runs`, `max-ai-credits`, `max-turn-cache-misses`, `max-tool-denials`, `max-tool-calls` |
| `modelpolicy` | `models`, `model-routing`, top-level `model` |

- **Core settings**: Read `metadata.docs` from `WorkflowData.Metadata.Docs`,
  `inlined-imports` from `WorkflowData.Prompt.InlinedImports`, and the top-level
  `github-app` fallback from `WorkflowData.GitHubApp`.
- **Types and functions**: Use one `Config` type by default (zero value means
  not configured), and add a separate `Resolved` type only when resolution
  genuinely changes the shape. Provide plain package functions: `Decode(section)`
  receiving only that feature's frontmatter section, `Resolve(...)` when the
  feature merges imports, applies defaults, or validates, and an optional
  `DryRun()` method when it has dry-run rules. Do not introduce a shared plugin
  interface or registration table.
- **Shared decode helpers**: Reuse `pkg/workflow/slicedecode` (`StringList`,
  `StringOrList`, `Int`, `OnMap`), `actionslanguageservice.IsWholeExpression`,
  and `githubapp.Decode` / `(*githubapp.Config).Clone` instead of repeating YAML
  type switches, single-expression span checks, or GitHub App object validation
  and cloning inside slice packages.
- **Lean adapters**: Reuse the generic helpers in
  `pkg/workflow/feature_slices.go` (`decodeSection`, `decodeImportedSections`,
  `decodeImportedOnMappings`, `resolveImportedSection`,
  `resolveImportedSectionValue`) instead of repeating decode/import loops or
  non-mapping `on:` guards. Put query and immutable-update methods (such as
  `Append`/`Prepend`) on `Config` instead of thin nil-check wrapper functions
  or direct slice mutation in adapters. Skip creating a `feature_*.go` adapter
  file when a slice has no YAML rendering or cross-feature logic. Avoid
  deprecated alias re-exports unless external packages import them, and share
  one pattern ADR (`docs/adr/87097-introduce-feature-slices-with-pre-activation-skip-conditions.md`).
- **Storage and resolve phases**: Add one field on `WorkflowData` by authored
  path (root, `Triggers` for `on.*`, `Tools` for `tools.*`), update the ownership
  manifest and add one plain sequential resolve call in the appropriate
  phase function (`resolveSettingsFeatures` before environment merging, or a
  later fact-dependent phase when triggers or commands are needed), passing
  cross-feature facts as plain parameters.
- **Ordered imports**: The import resolver exposes ordered substituted
  frontmatters once via `ImportsResult.Frontmatters` (breadth-first extraction
  order after `import-schema` defaults and `with:` substitution). Callers decode
  each import's section through the slice's `Decode` via `decodeImportedSections`
  or `resolveImportedSection*` (wrapping errors with the import path) and hand
  typed values to `Resolve`. For jobs and services, interleave Markdown with
  `YAMLWorkflowImports` by `Sequence`. Keep Markdown `pre-steps` breadth-first;
  use `FrontmattersInDependencyOrder()` for `steps`, `pre-agent-steps` and
  `post-steps`. See [compiler architecture](../../../DEVGUIDE.md#3-compiler-architecture)
  for state ownership and the field-count limits.
- **Do not add**: Never add flattened feature fields to `WorkflowData`, new
  per-feature merge results to `parser.ImportsResult`, or raw frontmatter map
  reads or patches in compiler logic.


## Session Graders

Built-ins implement `computeGraders(session, graders = [])` over a redacted
in-memory unified-session array. Reuse `createSessionLookups(session)` from
`actions/setup/js/grader_session.cjs` for statistics, typed event lookups,
correlated tool calls, scoped call indexes, and trajectory projections.
Keep file I/O at the collection/replay boundary, never inside graders.
The compiler and runtime share `actions/setup/js/default_graders.json`.
Graders requiring reference data or workflow-specific configuration remain
opt-in. Keep trajectory work bounded and benchmark the combined grading cost
before enabling more expensive defaults.

Custom syntax is `graders.<distinct-id>.script`, a synchronous JavaScript body
receiving immutable `session`, `config`, and `helpers` snapshots. Ordinary IDs
return a finite number, `null`, or an object with `value`. Reserved
`graders.operational-value.script` uses the same restricted worker but returns a
nonempty ordered array of unique `{id,value}` metrics; the first value is primary
and the full array remains in schema-v2 results. The compiler partitions custom
source into a downstream `graders` job; conclusion receives only custom IDs.
Never execute user code in conclusion, permit its step hooks, or customize
`jobs.graders`. Removed `graders.operational-value.run` declarations fail with
migration guidance to `script`; never ignore or translate them. Built-in
overrides remain rejected.

The separate job consumes `usage/aw_session.jsonl` and publishes combined results
in the `graders` artifact without source. Preserve conclusion's published session.
Audit conditionally fetches registered custom results; the logs `graders`
artifact set includes `usage`, `graders`, and historical transports. Keep compiler,
runtime, schema, replay, artifact maps, and these consumers consistent.
See [operational-value-designer](../operational-value-designer/SKILL.md) for
current authoring syntax and evidence design.

## Safe Output Messages

Safe output functions handle GitHub API write operations (creating issues, discussions, comments, PRs) from AI-generated content with consistent messaging patterns.

### Recorded execution outcomes

Custom safe jobs can map `outputs.status` and `outputs.url` to step outputs.
Conclusion identifies configured safe jobs explicitly and reads their outputs
from `needs`, not from agent requests. It records `safe_output.result` events
with the normalized job name, status, and optional canonical absolute resource
URI in `data.url`. A failed, cancelled, or skipped job cannot report success.
On a successful job, an explicit status can distinguish an intentional skip or
application-level failure; absent status falls back to the Actions job result.
Prepared work-queue adapters are not verified effects and must not be promoted
to successful safe-job outcomes.

Safe scripts return execution results through the handler contract:
`success: true` with `url` identifies the canonical resource returned by the
service. The safe-output manifest preserves execution status for conclusion's
unified session collector. Keep artifact redaction before serialization and
preserve staged/deferred suppression. Never infer a generated resource URI
from an agent-supplied request or copy arbitrary handler outputs into the session.

### Safe Output Message Flow

The following diagram illustrates how AI-generated content flows through the safe output system to GitHub API operations:

```mermaid
graph TD
    A[AI Agent Output] --> B{Staged Mode?}
    B -->|Yes| C[Generate Preview Messages]
    B -->|No| D[Process Safe Output]
    C --> E[Show 🎭 Staged Mode Preview]
    E --> F[Display in Step Summary]
    D --> G{Safe Output Type}
    G -->|create-issue| H[Create GitHub Issue]
    G -->|create-discussion| I[Create GitHub Discussion]
    G -->|add-comment| J[Add GitHub Comment]
    G -->|create-pull-request| K[Create Pull Request]
    G -->|create-pr-review-comment| L[Create PR Review Comment]
    G -->|update-issue| M[Update GitHub Issue]
    H --> N[Apply Message Patterns]
    I --> N
    J --> N
    K --> N
    L --> N
    M --> N
    N --> O[Add AI Attribution Footer]
    N --> P[Add Installation Instructions]
    N --> Q[Add Related Items Links]
    N --> R[Add Patch Preview]
    O --> S[Execute GitHub API Operation]
    P --> S
    Q --> S
    R --> S
    S --> T[Generate Success Summary]
    T --> U[Display in Step Summary]
```

**Flow Stages:**
1. **AI Agent Output** - AI generates content for GitHub operations
2. **Staged Mode Check** - Determines if operation is in preview mode
3. **Safe Output Processing** - Routes to appropriate GitHub operation type
4. **Message Pattern Application** - Applies consistent formatting (footers, instructions, links)
5. **GitHub API Execution** - Performs the actual GitHub operation
6. **Success Summary** - Reports results in workflow step summary

### Message Categories

#### AI Attribution Footer

Identifies content as AI-generated and links to workflow run:

```markdown
> AI generated by [WorkflowName](run_url)
```

With triggering context:
```markdown
> AI generated by [WorkflowName](run_url) for #123
```

#### Workflow Installation Instructions

```markdown
>
> To add this workflow in your repository, run `gh aw add owner/repo/path@ref`. See [usage guide](https://github.github.com/gh-aw/setup/cli/).
```

#### Staged Mode Preview

All staged mode previews use consistent format with 🎭 emoji:

```markdown
## 🎭 Staged Mode: [Operation Type] Preview

The following [items] would be [action] if staged mode was disabled:
```

#### Patch Preview

Display git patches in pull request bodies with size limits:

```markdown
<details><summary>Show patch (45 lines)</summary>

\`\`\`diff
diff --git a/src/auth.js b/src/auth.js
index 1234567..abcdefg 100644
--- a/src/auth.js
+++ b/src/auth.js
@@ -10,7 +10,10 @@ export async function login(username, password) {
-    throw new Error('Login failed');
+    if (response.status === 401) {
+      throw new Error('Invalid credentials');
+    }
+    throw new Error('Login error: ' + response.statusText);
\`\`\`

</details>
```

Limits: Max 500 lines or 2000 characters (truncated with "... (truncated)" if exceeded)

### Design Principles

#### Consistency
- All AI-generated content uses same blockquote footer format
- 🎭 emoji consistently marks staged preview mode
- URL patterns match GitHub conventions
- Step summaries follow same heading and list structure

#### Clarity
- Clear distinction between preview and actual operations
- Explicit error messages with actionable guidance
- Helpful fallback instructions when operations fail
- Field labels consistently use bold text

#### Discoverability
- Installation instructions included in footers when available
- Related items automatically linked across workflow outputs
- Step summaries provide quick access to created items
- Collapsible sections keep large content manageable

#### Safety
- Labels sanitized to prevent unintended @mentions
- Patch sizes validated and truncated when needed
- Staged mode allows testing without side effects
- Graceful fallbacks when primary operations fail



## Schema Validation

All three JSON schema files enforce strict validation with `"additionalProperties": false` at the root level, preventing typos and undefined fields from silently passing validation.

### Schema Files

| File | Purpose |
|------|---------|
| `pkg/parser/schemas/main_workflow_schema.json` | Validates agentic workflow frontmatter in `.github/workflows/*.md` files |
| `pkg/parser/schemas/mcp_config_schema.json` | Validates MCP (Model Context Protocol) server configuration |

### How It Works

When `"additionalProperties": false` is set at the root level, the validator rejects any properties not explicitly defined in the schema's `properties` section. This catches common typos:

- `permisions` instead of `permissions`
- `engnie` instead of `engine`
- `toolz` instead of `tools`
- `timeout_minute` instead of `timeout-minutes`
- `runs_on` instead of `runs-on`
- `safe_outputs` instead of `safe-outputs`

### Example Validation Error

```bash
$ gh aw compile workflow-with-typo.md
✗ error: Unknown properties: toolz, engnie, permisions. Valid fields are: tools, engine, permissions, ...
```

### Validation Process

```mermaid
graph LR
    A[Read workflow frontmatter] --> B[Parse YAML]
    B --> N[Normalize connectors on a copy]
    N --> C[Validate against JSON schema]
    C --> D{Valid?}
    D -->|Yes| E[Expand connectors and resolve settings]
    D -->|No| F[Provide detailed error]
    F --> G[Show invalid fields]
    F --> H[Show valid field names]
```

### Schema Embedded in Binary

Schemas are embedded in the Go binary using `//go:embed` directives:

```go
//go:embed schemas/main_workflow_schema.json
var mainWorkflowSchema string
```

This means:
- Schema changes require running `make build` to take effect
- Schemas are validated at runtime, not at build time
- No external JSON files need to be distributed with the binary

### Adding New Fields

When adding new fields to schemas:

1. Update the schema JSON file with the new property definition
2. Rebuild the binary with `make build`
3. Add test cases to verify the new field works
4. Update documentation if the field is user-facing

### Schema Ownership

Define each data contract once. Generate what the other language needs.

| Contract | Definition | Generated artifact | Freshness check |
|----------|------------|--------------------|-----------------|
| User config (frontmatter, `aw.json`, engine config) | Hand-written JSON Schema in `pkg/parser/schemas/` or `pkg/workflow/schemas/`, validated with `santhosh-tekuri/jsonschema/v6` | None | `make check-stale-schema-binary` |
| Closed record that Go encodes or decodes and JavaScript validates by key | Go struct json tags, registered in the package's `WireTypes()` | `actions/setup/js/wire_shapes.schema.json` (`make sync-wire-shapes`), read through `actions/setup/js/wire_shapes.cjs` | `TestWireShapesSchemaIsCurrent` in `pkg/cli` |
| CLI JSON output for external tools | Go structs, inferred with `google/jsonschema-go` | `schemas/*.schema.json` (`make schemas`) | `TestGeneratedOutputSchemasAreCurrent` in `pkg/cli` |
| Session records written by JavaScript | `.d.ts` in `actions/setup/js/types/` | `docs/public/schemas/*.schema.json` (`make session-schemas`) | `make check-session-schemas` |
| Data catalog that Go and JavaScript both load (safe-output tools, built-in graders, notification webhooks) | One JSON file in `actions/setup/js/`, embedded for Go as a variable in `actions/setup/session_parsers.go` | None | None: both sides read the same file |
| Published schema of configuration the compiler emits (MCP gateway) | One hand-written JSON Schema in `docs/public/schemas/`, with patterns Go's regex engine accepts (no lookahead) | None | The `pkg/workflow` tests compile and validate against that file |

For a closed record shared by Go and JavaScript:

- Never hand-copy its field names into JavaScript or into a Go string slice. Register the struct in `WireTypes()` and read `fields(name)` or `keys(name)` from `actions/setup/js/wire_shapes.cjs`.
- Register a struct only when its tags give exactly the sets JavaScript must enforce: no `omitempty` means required. When JavaScript must accept a different set (older compiled configs, alternative forms, compile-time-only fields), keep the list by hand and say why in a comment beside it.
- Keep rules a field list cannot express (byte limits, error codes, cross-field rules) in code, with shared fixtures for parity.
- Generate nothing for JSON one side only reads leniently: no code would read the field names.
- Add no third-party dependency for schema generation or validation.

## Calling JavaScript from Go

- `pkg/nodejs` is the only package that executes or looks up `node`; never call `exec.Command("node", ...)` or `exec.LookPath("node")` elsewhere.
- Load JavaScript only from files (embedded libraries via `nodejs.Embedded` or on-disk directories via `nodejs.Dir`), never from inline source strings.
- Use `nodejs.Default()` for trusted modules; it shares one singleton Node.js process across the Go process.
- Create a dedicated runtime with `nodejs.New(nodejs.Options{...})` and `defer rt.Close()` only for code that needs a private environment or executable.
- Describe an exported `async function (request, host)` once with `nodejs.Bind[Req, Res](module, "export")`.
- Invoke tasks with `nodejs.Call(ctx, rt, fn, request)`, or start them without waiting via `nodejs.Dispatch(ctx, rt, fn, request)` and collect results with `task.Wait()` / `task.Done()`.
- Define `Req` and `Res` as closed structs whose `json` tags are the shared schema: a field without `omitempty`/`omitzero` is required, and missing or unknown top-level fields are rejected in both directions.
- Every task runs in a fresh `worker_threads` isolate, in parallel, with absolute paths and the caller's environment (stripped of `NODE_OPTIONS` and `NODE_PATH`).
- Use `fn.Env(...)`, `fn.Output(w)`, and `fn.Handle(name, h)` to set a task's environment, capture stdout/stderr diagnostics, and expose Go handlers that JavaScript awaits with `await host.call(name, args)`.
- Throw an `Error` with a string `code` in JavaScript and inspect it in Go with `errors.As(err, &jsErr)` (`*nodejs.Error`).
- Use `nodejs.Program` / `nodejs.Command` only for standalone program files (argv/stdin/stdout/exit code), long-lived servers, or code relying on the Node.js permission model (worker threads are outside `--permission`).
- In Go tests, use `pkg/nodejs/nodejstest` (`nodejstest.Command`, `nodejstest.Program`, `nodejstest.Fixture`, `nodejstest.Inline`) with static fixtures under `<pkg>/testdata/nodejs/`.

**Example (firewall summary bridge):**

```go
type firewallSummaryRequest struct {
	LogsDir string `json:"logs_dir"`
}

type firewallSummaryReply struct {
	Markdown string `json:"markdown"`
}

var summarizeFirewallLogs = nodejs.Bind[firewallSummaryRequest, firewallSummaryReply](
	setup.JavaScript.Module("parse_firewall_logs.cjs"),
	"summarize",
)

reply, err := nodejs.Call(ctx, nodejs.Default(), summarizeFirewallLogs, firewallSummaryRequest{LogsDir: absoluteLogsDir})
```

```js
/**
 * Go bridge entry point.
 * @param {{logs_dir: string}} request
 * @returns {{markdown: string}}
 */
function summarize(request) {
  return { markdown: summarizeFirewallLogsDir(request.logs_dir) ?? "" };
}
```

## YAML Compatibility

YAML has two major versions with incompatible boolean parsing behavior that affects workflow validation.

### The Core Issue

#### YAML 1.1 Boolean Parsing Problem

In YAML 1.1, certain plain strings are automatically converted to boolean values. The workflow trigger key `on:` can be misinterpreted as boolean `true` instead of string `"on"`.

**Example:**
```python
# Python yaml.safe_load (YAML 1.1 parser)
import yaml

content = """
on:
  issues:
    types: [opened]
"""

result = yaml.safe_load(content)
print(result)
# Output: {True: {'issues': {'types': ['opened']}}}
#          ^^^^ The key is boolean True, not string "on"!
```

This creates false positives when validating workflows with Python-based tools.

#### YAML 1.2 Correct Behavior

YAML 1.2 parsers treat `on`, `off`, `yes`, and `no` as regular strings, not booleans. Only explicit boolean literals `true` and `false` are treated as booleans.

**Example:**
```go
// Go goccy/go-yaml (YAML 1.2 parser) - Used by gh-aw
var result map[string]interface{}
yaml.Unmarshal([]byte(content), &result)

fmt.Printf("%+v\n", result)
// Output: map[on:map[issues:map[types:[opened]]]]
//         ^^^ The key is string "on" ✓
```

### How gh-aw Handles This

GitHub Agentic Workflows uses **`goccy/go-yaml` v1.18.0**, which is a **YAML 1.2 compliant parser**:

- ✅ `on:` is correctly parsed as a string key, not a boolean
- ✅ Workflow frontmatter validation works correctly
- ✅ GitHub Actions YAML is compatible (GitHub Actions also uses YAML 1.2 parsing)

### Compatibility Flow

```mermaid
graph TD
    A[Workflow File] --> B{Parser Type?}
    B -->|YAML 1.1| C[Python yaml.safe_load]
    B -->|YAML 1.2| D[gh-aw / goccy/go-yaml]
    C --> E[on: parsed as True]
    D --> F[on: parsed as string]
    E --> G[False Positive]
    F --> H[Correct Validation]
```

### Affected Keywords

YAML 1.1 treats these as booleans (parsed as `true` or `false`):

**Parsed as `true`:** on, yes, y, Y, YES, Yes, ON, On
**Parsed as `false`:** off, no, n, N, NO, No, OFF, Off

YAML 1.2 treats all of the above as strings. Only these are booleans: `true`, `false`

### Recommendations

#### For Workflow Authors

1. **Use gh-aw's compiler for validation:**
   ```bash
   gh aw compile workflow.md
   ```

2. **Don't trust Python yaml.safe_load for validation** - it will give false positives for the `on:` trigger key.

3. **Use explicit booleans when you mean boolean values:**
   ```yaml
   enabled: true      # Explicit boolean
   disabled: false    # Explicit boolean

   # Avoid for boolean values:
   enabled: yes       # Might be confusing across parsers
   disabled: no       # Might be confusing across parsers
   ```

#### For Tool Developers

1. **Use YAML 1.2 parsers for gh-aw integration:**
   - Go: `github.com/goccy/go-yaml`
   - Python: `ruamel.yaml` (with YAML 1.2 mode)
   - JavaScript: `yaml` package v2+ (YAML 1.2 by default)
   - Ruby: `Psych` (YAML 1.2 by default in Ruby 2.6+)

2. **Document parser version in your tool**

3. **Consider adding compatibility mode** to switch between YAML 1.1 and 1.2 parsing



## MCP Logs Guardrail

The MCP server `logs` command includes an automatic guardrail to prevent overwhelming responses when fetching workflow logs.

### How It Works

```mermaid
graph TD
    A[logs command called] --> B[Generate output]
    B --> C{Output size check}
    C -->|≤ 12000 tokens| D[Return full JSON data]
    C -->|> 12000 tokens| E[Return guardrail message]
    E --> F[Include schema description]
    E --> G[Provide suggested jq queries]
```

### Normal Operation (Output ≤ Token Limit)

When output is within the token limit (default: 12000 tokens), the command returns full JSON data:

```json
{
  "summary": {
    "total_runs": 5,
    "total_duration": "2h30m",
    "total_tokens": 45000,
    "total_cost": 0.23
  },
  "runs": [...],
  "tool_usage": [...]
}
```

### Guardrail Triggered (Output > Token Limit)

When output exceeds the token limit, the command returns structured response with:

```json
{
  "message": "⚠️  Output size (15000 tokens) exceeds the limit (12000 tokens). To reduce output size, use the 'jq' parameter with one of the suggested queries below.",
  "output_tokens": 15000,
  "output_size_limit": 12000,
  "schema": { ... },
  "suggested_queries": [
    {
      "description": "Get only the summary statistics",
      "query": ".summary",
      "example": "Use jq parameter: \".summary\""
    },
    ...
  ]
}
```

### Configuring the Token Limit

Default limit is 12000 tokens (approximately 48KB of text). Customize using the `max_tokens` parameter:

```json
{
  "name": "logs",
  "arguments": {
    "count": 100,
    "max_tokens": 20000
  }
}
```

Token estimation uses approximately 4 characters per token (OpenAI's rule of thumb).

### Using the jq Parameter

Filter output using jq syntax:

**Get only summary statistics:**
```json
{ "jq": ".summary" }
```

**Get run IDs and basic info:**
```json
{ "jq": ".runs | map({database_id, workflow_name, status})" }
```

**Get only failed runs:**
```json
{ "jq": ".runs | map(select(.conclusion == \"failure\"))" }
```

**Get high token usage runs:**
```json
{ "jq": ".runs | map(select(.token_usage > 10000))" }
```

### Implementation Details

**Constants:**
- `DefaultMaxMCPLogsOutputTokens`: 12000 tokens (default limit)
- `CharsPerToken`: 4 characters per token (estimation factor)

**Files:**
- `pkg/cli/mcp_logs_guardrail.go` - Core guardrail implementation
- `pkg/cli/mcp_logs_guardrail_test.go` - Unit tests
- `pkg/cli/mcp_logs_guardrail_integration_test.go` - Integration tests
- `pkg/cli/mcp_server.go` - Integration with MCP server

### Benefits

1. Prevents overwhelming responses for AI models
2. Provides guidance with specific filters
3. Self-documenting with schema description
4. Preserves functionality with jq filtering
5. Transparent messaging about why guardrail triggered
