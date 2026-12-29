# actions Package

> Native GitHub Actions workflow AST and source-preserving YAML transformations.

## Overview

`actions` models GitHub Actions workflow properties, jobs, steps, expressions, and output references. It does not model agentic workflow frontmatter; that source AST is provided by [`aw`](../aw/README.md).

The resolver validates output references and job dependencies without changing the input. Lowering builds a deterministic YAML value tree, and emission preserves original comments, field order, quoting, and line endings where possible. Authored expression strings remain opaque; this package does not evaluate them.

## Public API

| Symbol | Description |
|--------|-------------|
| `Workflow`, `Job`, `Step` | Native workflow, job, and step models. |
| `RunStep`, `ActionStep`, `RawStep` | Typed and raw representations of workflow steps. |
| `OutputDecl`, `OutputRef` | Producer declarations and references used to resolve step and job outputs. |
| `Parse` | Parses and validates native workflow YAML. |
| `Resolve` | Validates the dependency graph and derives output bindings and `needs` edges. |
| `Lower`, `LowerStep` | Converts the resolved AST to YAML-compatible values. |
| `Emit` | Serializes a workflow, retaining source formatting and comments for parsed documents. |
| `Workflow.OriginalSource` | Returns the originally parsed YAML, or an empty string for constructed workflows; use `Emit` after AST edits. |
| `EditSource` | Merges semantic changes into authored YAML while retaining unaffected syntax. |
| `ValidateJob` | Validates one job's native Actions structure. |
| `RenderExpression` | `func(expr Expression, consumer JobID, resolved *Workflow, wrap bool) (string, error)` renders an expression using resolved output bindings; call `Resolve` first to validate dependencies and populate bindings. |
| `SourceForInspection` | Emits source-preserving YAML for analysis, allowing typed script interpolation that executable workflow emission rejects. |
| `WorkflowForInspection`, `StepForInspection` | Lower a workflow or step for analysis, allowing typed script interpolation that executable lowering rejects. |
| `PendingStepFields` | Exposes step fields before cross-job output aliases are assigned; not executable output. |
| `ValidateRawStep`, `ValidateStepEnv` | Validate a raw step's shape and its environment mapping or whole expression. |
| `FormatStepSections`, `FormatSteps` | Format generated step sections or a block sequence while preserving source spans. |
| `InsertStepEnv` | Inserts a named environment entry in the step's rendering order. |
| `GitHubScript`, `AuthoredStep` | Construct an action step with a script input or a raw authored step. |
| `IndexedStep` | Contributes an ID to the reference graph without representing an executable step. |
| `WithAuthorText` | Marks a generated run step containing author text; compiler-level injection validation is still required. |

For generated lock files, `RenderStep` consumes the compiler's ordering and
comment metadata (`SetEnv`, `SetWith`, `Comment`, `Before`, `RunComment`).
Native `Emit` does not use this layout for constructed workflows. It preserves
source formatting for parsed workflows.

Before adding a generated step, check the shared builders in the parent
`workflow` package: `checkoutActionsFolder` and `restoreActionsSetupStep` for
setup, `gitConfigurationStep` for checkout identity, and `mergedArtifactDownload`
for downloads that must also work with download-artifact v3. Add the result
directly with `jobsteps.Generated`. Use `jobsteps.External` only for callbacks from registered engines.
Separately generated workflows use `workflowyaml` for checkout and setup.

Workflow and step IDs are job-scoped. A step can read only outputs from earlier steps in its job, and workflow-level environment values cannot reference job or step outputs.

Expression nodes also include `Binary`, `Boolean`, `Call`, `Context`, `Literal`,
`Not`, `Number`, `OutputName`, `SecretRef`, `StepID`, `StepOptions`, and
`VariableRef`. `Concat`, `Or`, `Secret`, and `Variable` construct expressions
for those values.

## Dependencies

The internal dependency is `pkg/workflow/actionslanguageservice`.

## Related documentation

The parent [`workflow` package specification](../README.md) documents compiler integration and the other workflow subsystems.
