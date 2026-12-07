# ADR-85318: Add `--feature` Filter to Health Fleet Report

**Date:** 2026-12-07\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR opened by pelikhan)\
**Pull Request:** [#85318](https://github.com/github/gh-aw/pull/85318)

## Context

The fleet report from `gh aw health` covers every active agentic workflow on the default branch. Assessing workflows that opt into a feature, such as `system-prompt: lazy`, required filtering that report by hand. The PR body describes this as a manual step that scales poorly.

The feature is declared in each workflow's Markdown frontmatter under `features`. The health report verifies workflows at a pinned default-branch revision, so the feature lookup must read the same revision, not a working tree. Fleet collection can span several checkpoint resumes, so the filter must stay consistent across them. Features contributed only through imported files are not visible in a workflow's own frontmatter; the PR documents this limit.

## Decision

Add a repeatable `--feature NAME[=VALUE]` flag to `gh aw health` fleet mode, and a matching `features` argument on the MCP `health` tool.

- After registry discovery, each workflow's Markdown source is read at the pinned default-branch SHA. The local git blob is used when available; otherwise the `git/blobs` API is called. The `features` frontmatter is then matched.
- Multiple filters are AND-ed. `NAME` alone matches any value; `NAME=VALUE` compares the declared value.
- Non-matching workflows are removed before run inventory, so collection cost scales with the filtered set.
- The filter and per-workflow match results are persisted in the checkpoint. Resuming with a different filter is an error; omitting `--feature` on resume reuses the saved filter.
- Fleet JSON adds `feature_filter` and `feature_excluded_workflows`. Text output adds a summary line.
- `--feature` is rejected when a workflow name is given, as `--checkpoint` and `--full` already are.

## Alternatives Considered

1. **Filter after full run inventory, in report rendering.** This is the smallest change: collection stays as it is and non-matching workflows are dropped from the output. It was not chosen because run inventory would still cover all workflows, so cost would not scale with the filtered set.
2. **Read source blobs from the local git checkout only.** This avoids API calls. It was not chosen because the pinned SHA may not be present locally, so the lookup needs the `git/blobs` fallback to stay correct.
3. **Resolve features through imports.** This would catch features contributed by imported files. It was deferred: the PR limits matching to each workflow's own frontmatter, which keeps each lookup to one file per workflow.

## Consequences

**Positive**
- Collection work is limited to workflows that declare the requested feature. The live run matched 183 workflows and excluded 188.
- The checkpoint stores the filter and per-workflow matches, so resumes stay consistent and already-checked workflows are not read again.
- The same filter is available from the CLI and the MCP `health` tool.

**Negative**
- Features supplied only through imports are invisible to the filter, so matches can be under-reported.
- Resuming a checkpoint requires the same `--feature` values or none at all; any mismatch is an error.
- When the pinned blob is not available locally, each workflow lookup costs one GitHub API request, which adds load on large fleets.
