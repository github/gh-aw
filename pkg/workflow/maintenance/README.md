# maintenance Package

> Generators for repository maintenance and automatic-update workflows.

## Overview

`maintenance` creates repository maintenance and auto-update workflows from
resolved workflow summaries, independently of workflow compilation. Its
inputs describe the relevant workflows and repository configuration; the
package renders the resulting native Actions YAML through shared workflow
builders.

`Generate` coordinates maintenance workflow generation. `GenerateAutoUpdateWorkflow`
creates the auto-update workflow, while `ScanWorkflowsForExpires` evaluates
workflow expiration settings. The parent
[`workflow` package specification](../README.md) describes the main compiler.

## Scope

This package owns maintenance workflow generation and its job-specific
fragments. It does not parse authored agentic workflow frontmatter or perform
the generated workflow's scheduled maintenance actions.
