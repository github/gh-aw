# ADR-91606: Apply Strict Mode Step Rules to Agent Hooks and Imported Steps

**Date**: 2026-12-22
**Status**: Draft
**Deciders**: rabeckett (PR author); pending review

---

## Context

Strict mode checks authored steps for two classes of problems: secrets interpolated into step fields other than `env:` or `with:` (for example `run:`), and common shell mistakes (for example `gh` CLI calls without a `GH_TOKEN`, or `runner.tool_cache` interpolated in a script). Before this PR, these checks covered only the root-level sections `pre-steps`, `steps`, `pre-agent-steps`, and `post-steps`, and only in the main workflow file.

Two gaps existed:

- Agent job hooks authored under `jobs.agent.setup-steps` and `jobs.agent.pre-steps` ran in the agent job but were not checked.
- Steps contributed by imported workflow files were not checked, so a shared import could carry a secret or shell pattern that the main workflow's strict-mode check would have rejected.

Validation also ran in two places (`runStrictFrontmatterValidations` and the strict-mode frontmatter checks), with separate function entry points per section. Merging imports discards the original file paths, so checks run after merge cannot name the source file.

## Decision

We will validate all authored agent steps through one entry point, `validateAgentSteps(main, imports)`, that runs before imports are merged. It checks:

- Root sections: `setup-steps`, `pre-steps`, `steps`, `pre-agent-steps`, `post-steps`.
- Agent job hooks: `jobs.agent.setup-steps` and `jobs.agent.pre-steps`.
- The same sections in each imported frontmatter file and in imported YAML workflow files (`jobs` and, for copilot setup steps, `steps`).

Diagnostics name the section and, for imports, the file (for example `shared.md: jobs.agent.pre-steps`). In strict mode, violations are errors. Outside strict mode, they are warnings. The `gh-cli-missing-token` check considers `GH_TOKEN` in the main workflow env and in any imported env.

The `getStepsRunSecretsToEnvCodemod` is extended to cover `jobs.agent.setup-steps` and `jobs.agent.pre-steps`, so `gh aw fix` can move inline secrets into `env:` bindings in those hooks.

This does not change the rules for custom jobs or activation hooks.

## Alternatives Considered

### Alternative 1: Check Only the Main Workflow File

Keeping validation limited to the main file's root sections would have been the smallest change. It was rejected because it leaves a bypass: any secret or shell pattern placed in an imported file would pass strict mode unchecked, and the agent job's own hooks would remain unvalidated.

### Alternative 2: Duplicate the Validator per Source

Adding separate validators for imports and for `jobs.agent` hooks, each calling the existing section checks, would avoid refactoring the call sites. It was rejected because it spreads the rules across several call paths, which makes it easy for a future section or rule to be added to one path and missed in another. A single entry point that iterates over the same section list keeps the rule set in one place.

### Alternative 3: Validate After Import Merge

Running checks on the merged frontmatter would be simpler, since there is one document to inspect. It was rejected because the merged document no longer records which file contributed each step, so diagnostics could not name the imported file, and some inputs (such as YAML workflow imports) are not represented in the merged frontmatter in their original form.

## Consequences

### Positive

- Secrets in `run:` fields and shell mistakes in agent hooks and imported steps are now caught under strict mode, closing a gap in the strict-mode model.
- One entry point defines the rule set for all authored agent steps, which simplifies future changes.
- Diagnostics identify the exact section and imported file, which shortens the time to fix a violation.
- The codemod covers the agent job hooks, so `gh aw fix` can handle them as it handles root sections.

### Negative

- Workflows that compiled before may fail under strict mode when they contain secrets in `run:`, or `gh` calls without `GH_TOKEN`, in agent hooks or imports. Authors must run `gh aw fix` or edit those files by hand.
- Non-strict workflows will see new warnings for imported and agent-hook steps, which may add noise for shared configurations.
- The validator now has to track more source locations (root, `jobs.agent`, each import, and YAML workflow imports). Changes to any of those shapes need matching test coverage.

### Neutral

- Custom jobs and activation hooks are unchanged, so secrets in those remain outside this check.
- Separating secret bindings from writes to `$GITHUB_ENV`, and setting `GH_TOKEN` or passing `runner.tool_cache` through `env:`, remain manual steps; the codemod does not cover them.
