# ADR-94110: Check finished steps through their fields

**Date**: 2026-12-28\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #94110, issue #94105

## Context

Some late compiler checks still search YAML text. For example, a script body containing `name:` can be mistaken for a step name.

The lock-file reader in `pkg/workflow/action_sha_checker.go` applies one regular expression to the whole file. It can therefore match `uses`-like text in any block, including scripts.

Upload ordering depends on when generators record steps rather than where those steps appear in the finished job.

Constraints from issue #94105: the same results for generated and author steps, secret scanning of every value, security-scanner exceptions kept next to their lines, byte-for-byte unchanged lock files, and no new security checks.

## Decision

Read facts from finished step structures and parsed YAML nodes, not from generated text.

- `pkg/workflow/action_sha_checker.go` decodes the lock file as YAML. It reads `uses` from each job, each step, and each nested `parallel` step. The version comes from the YAML line comment. The regular expression now matches only the value of `uses`.
- Generated upload steps are marked with `AgentUpload: true` through `postAgentUpload`. `validateAgentUploads` reads those marks from the finished `jobsteps.List` after the main job is assembled and applies the existing ordering rules.
- Both built-in redaction and custom masking must precede those uploads. Author uploads and unrelated staging uploads stay outside this check.
- Duplicate-name checks still inspect only block leaders. Token checks read field values directly, preserving the existing exclusions for scripts and multiline text.
- Author steps are not rewritten. Checks that change steps after they are written stay out of scope.

## Alternatives Considered

1. **Keep text matching and the threaded tracker (status quo).** Not chosen. Script bodies that contain step-like text are still counted, and every new generator must call the tracker in the right order.
2. **Parse the rendered lock YAML after generation for every check.** Not chosen. The diff keeps checks at job assembly, where typed steps already exist. This removes the call-order dependency instead of moving it to a later pass.

## Consequences

**Positive**

- A script that prints `name:`, `uses:`, or upload paths no longer counts as a step. Checks read names and `uses` from the parsed structure.
- Generator signatures lose the `order` parameter, so generators no longer change ordering state while they build YAML.

**Negative**

- Upload-order correctness depends on generators setting `AgentUpload: true`. An upload step added without `postAgentUpload` escapes the check.
- Lock-file extraction retains the existing YAML validation and reads a second tree to associate version comments with their actions.

Secret scanning still covers the whole workflow because secrets can occur outside the fields checked here.

Reviewed by the PR author.
