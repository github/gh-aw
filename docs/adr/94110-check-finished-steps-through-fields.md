# ADR-94110: Check finished steps through their fields

**Date**: 2026-12-28\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #94110, issue #94105

## Context

Late compiler checks find facts by matching lines of generated YAML text. These checks cover duplicate step names, step order, token use, action versions, and upload ordering. Issue #94105 records the risk: a script body that prints `name:` can be counted as a step.

The lock-file reader in `pkg/workflow/action_sha_checker.go` applies one regular expression to the whole file. It can therefore match `uses`-like text in any block, including scripts.

Upload ordering is tracked by a `StepOrderTracker` that is passed through about fifteen generator functions. Each generator records when it runs, so the result depends on call order rather than on what the finished job contains.

Constraints from issue #94105: the same results for generated and author steps, secret scanning of every value, security-scanner exceptions kept next to their lines, byte-for-byte unchanged lock files, and no new security checks.

## Decision

Read facts from finished step structures and parsed YAML nodes, not from generated text.

- `pkg/workflow/action_sha_checker.go` decodes the lock file as YAML. It reads `uses` from each job, each step, and each nested `parallel` step. The version comes from the YAML line comment. The regular expression now matches only the value of `uses`.
- Generated upload steps are marked with `AgentUpload: true` through `postAgentUpload`. `validateAgentUploads` reads those marks from the finished `jobsteps.List` after the main job is assembled and applies the existing ordering rules.
- Builder functions (`buildInitialJobs`, `buildMainJob`, `generateAgentRunSteps`, `generateUnifiedArtifactUpload`, and related functions) no longer take a `StepOrderTracker`.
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
- The package now uses two YAML parsers (`github.com/goccy/go-yaml` and `go.yaml.in/yaml/v3`), each for a different purpose.
- Many test call sites and assertions change.

**Not verified by this draft**

- Lock-file output is byte-for-byte unchanged, and warnings and errors are unchanged. Those are the acceptance criteria in issue #94105. This draft does not run the compiler to confirm them.
- Secret-scan coverage of undeclared values is unchanged. This draft does not confirm it.
