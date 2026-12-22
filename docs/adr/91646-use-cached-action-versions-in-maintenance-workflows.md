# ADR-91646: Use cached action versions in maintenance workflows

- **Status:** Draft
- **Date:** 2026-12-22
- **PR:** [#91646](https://github.com/github/gh-aw/pull/91646)
- **Related issue:** [#91636](https://github.com/github/gh-aw/issues/91636)

## Context

Compiled workflows choose the default version of an action (for example `actions/checkout`) by preferring a newer version in the action cache (`.github/aw/actions-lock.json`) over the version bundled with gh-aw. Generated auxiliary workflows did not follow this rule. The maintenance workflow, side-repository maintenance, auto-update workflow, and work queue workflows called the bundled-version lookup (`getActionPin`) directly, so they kept an older action version after the cache was refreshed, until gh-aw itself was upgraded.

A second problem concerns consistency within one compile. Workflow authors can add a newer action version to the cache during compilation. Lookups made while files are generated could then see different cache states, so files written by the same compile could pin different versions or commits of the same action.

Evidence from the PR diff: `pkg/workflow/maintenance_workflow.go` and `pkg/workflow/auto_update_workflow.go` still resolved pins through the bundled lookup before this change; `pkg/cli/compile_pipeline_stages.go` did not hold a worker batch across generation of auxiliary workflows. Unknown: whether any repository relies on generated maintenance files keeping the bundled version. The PR assumes not, because the linked issue asks for the cached version.

## Decision

Generated auxiliary workflows (maintenance, side-repository maintenance, auto-update, and work queue) resolve every default action pin through the same cache-aware path that compiled workflows use:

1. Use the newest cached version when it is newer than the bundled version, and take its commit from the cache first (`getCachedActionPinFromResolver` and `resolveCachedActionPin` in `pkg/workflow/action_pins.go`).
2. Keep the gh-aw `setup` and `setup-cli` references on the installed version or the configured action tag.
3. With GitHub Enterprise Server compatibility enabled, keep using the compatible artifact action versions (`maintenanceWorkflowYAML` `actionPin` in `pkg/workflow/maintenance_workflow_yaml.go`).
4. Keep repository pin mappings and private-key App token pins unchanged.
5. Freeze implicit pin lookups for the whole compile batch. `compilePipelineStage.compile` calls `PrepareWorkerBatch` and releases it through `FinishWorkerBatch` after auxiliary workflows are generated, so every file written by one compile sees the same versions and commits, regardless of worker count.
6. If a cached commit is malformed, stop generation with an error before any generated file is written.

Authored lookups and cache persistence stay live. A version that a workflow author adds during compilation is used by generated files on the next compile.

## Alternatives Considered

1. **Keep bundled versions and require `gh aw upgrade` for auxiliary workflows (status quo).** Rejected because generated maintenance and auto-update files keep stale action versions even after the cache is refreshed. This is the problem in issue #91636.
2. **Resolve each action independently at each generator call, with no batch freeze.** Rejected because an authored step can change the cache mid-compile. Files from the same compile could then disagree, and parallel workers would make this harder to reproduce.
3. **Resolve the latest version from the GitHub API during generation.** Rejected because it adds network dependence, bypasses the local cache that defines the repository's pinned versions, and conflicts with the GitHub Enterprise Server artifact-version rules.

## Consequences

### Positive

- Generated maintenance, auto-update, and work queue workflows pick up the same cached action versions as compiled workflows, after `gh aw upgrade` and a recompile.
- All files from one compile use one version and commit of each action, for any number of workers.
- Unsafe cached references fail closed: generation stops with an error and no file is written.
- One shared resolution path reduces the chance that compiled and generated workflows drift apart again.

### Negative

- The change touches about 25 files and several internal signatures (for example `buildAutoUpdateWorkflowYAML`, `buildWorkQueueEventWorkflowYAML`, `sideRepoAppTokenMintStepYAML`, and `generateMaintenanceWorkflowWrapper`). Callers and tests need to be updated together.
- The worker batch now stays open across auxiliary workflow generation. Error paths must call `FinishWorkerBatch`, and a future change that forgets this would leak a frozen view.
- A cache entry that an author adds during a compile takes effect only on the next compile, which can surprise users who expect it to apply immediately.
