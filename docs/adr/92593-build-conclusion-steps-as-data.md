# ADR-92593: Build Conclusion Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92593, issue #92586, ADR-92511, ADR-92513

## Context

The conclusion job runs after the agent and collects results from almost every other job. It reports failed jobs, missing tools, noop results, usage, and evidence files. Its steps were assembled as handwritten YAML in `pkg/workflow/notify_comment.go` and `pkg/workflow/notify_comment_conclusion_helpers.go`. Indentation and quoting were managed by hand, so an author-supplied message, title, label, or link could change the structure of a step if it was not escaped correctly.

The same hand-written style appeared in two adjacent places: the pre-agent workspace audit step (`pkg/workflow/compiler_yaml_audit_step.go`) and the grader manifest environment (`pkg/workflow/compiler_yaml_graders.go`), which escaped single quotes and split the payload into chunks by hand. The lint allowlists `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt` recorded these functions as exceptions. Several builders also took the whole `WorkflowData` even when they read only one setting.

Issue #92586 asks that these steps be built from named fields, that behavior stay the same, and that lock files remain byte-for-byte unchanged.

## Decision

Build conclusion-related steps from named structured values instead of YAML text:

- Step structure is expressed as `actions.RunStep`. For example, the pre-agent audit step now returns an `actions.RunStep` that the agent job inserts into its step list.
- Environment values are added as named `scriptEnv` entries. An author-supplied value is one environment value and is no longer spliced into step YAML.
- Grader manifests are produced as `scriptEnv` chunks by `graderManifestEnv`. Only the isolated custom-grader job still renders them to text (`customGraderEnvironment`), because that job still consumes text.
- Helpers take only the settings they read, for example `buildConclusionSafeOutputPolicyEnvVars(data.SafeOutputs, ...)`, `conclusionReportFailureAsIssueEnabled(ctx.data.SafeOutputs)`, and `isGroupConcurrencyQueueEnabled(data.WorkflowPolicy.Features)`.
- The matching exceptions are removed from both lint allowlists.

Report wording, issue creation, and saved evidence files are intended to stay unchanged. The first usage upload and its retry share one list of evidence files, and only the retry overwrites an existing artifact.

## Alternatives Considered

- **Keep the text builders and grow the lint allowlists.** This needs no new types, but each builder keeps its own quoting rules, and every new step adds another exception.
- **Convert all conclusion steps and job assembly in one change.** This gives one representation everywhere, but it touches job assembly, graders, and tests at once, which makes it hard to show that the output is unchanged.
- **Add escaping helpers while keeping hand-written YAML.** This fixes quoting for values, but the structure of each step remains hand-maintained and the allowlists remain.

## Consequences

**Positive**
- Author-supplied values are written as single environment values, so their quoting is handled in one place.
- Lint exceptions for these functions are removed, and each helper's inputs are visible from its signature.
- The diff contains no `.lock.yml` changes, which is consistent with the behavior-unchanged requirement.

**Negative**
- Twelve test files change to call the new signatures and renderers, and their assertions now depend on the rendering helpers.
- Two representations coexist during the transition: structured steps for the conclusion job, and text for the custom-grader job.
- The unchanged-lock-file requirement must be verified by recompiling workflows, not inferred from the diff.

Drafted by the Design Decision Gate for review by the PR author.
