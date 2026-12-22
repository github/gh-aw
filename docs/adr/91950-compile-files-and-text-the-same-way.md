# ADR-91950: Compile Files and Pasted Text the Same Way

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: Unknown; PR author rabeckett\
**Related**: PR #91950, issue #91943

## Context

The browser editor compiles pasted text through `ParseWorkflowString`. That path had its own frontmatter parser and its own list of validation checks, separate from file compilation (`parseFrontmatterSection` and `readAndParseFrontmatter`). The two paths drifted. Text ran fewer checks and applied some defaults twice, so a workflow could compile in the browser and then fail on the command line. Examples from the PR: a macOS runner was accepted in the browser but rejected by the CLI.

Split mode was decided by OR-ing the build setting with the split role read from the prior lock file (`inheritedSplit`). That read happened before imports and the prompt were resolved, and a later compile could re-read a changed lock and produce different output. The browser editor must work offline, so checks that need the network or Git cannot run there.

## Decision

Route file and text input through one resolver. `parseFrontmatter(path, text)` reads the file when `text` is nil and parses the supplied content otherwise. Both inputs then run `resolveWorkflow` and the shared `renderWorkflow` path, which covers strict firewall checks, workflow data validation, hashes and YAML generation.

`NewStringCompiler` is read-only and uses an offline action resolver. Text compilation does not fetch imports or action pins. A missing import is an error, not a reason to skip validation.

The split decision is made once, before imports and the prompt are read. It is stored in `fileInputs.split` and then in `WorkflowPolicy.Split`, so a later build does not re-read the lock. For file input, the value still comes from the prior lock metadata (`diskInputsFor`), as before. Text input does not read a lock.

## Alternatives Considered

1. **Keep two paths and copy each check into text parsing.** This is the state the PR replaces. It caused the drift, and every new check would need a second review. Rejected.
2. **Let the browser editor skip checks that need imports or action pins.** This is quieter, but it lets invalid workflows pass the editor. The PR treats an unavailable import as an error. Rejected.
3. **Keep OR-ing the split decision with the prior lock on every build.** Output can change when the lock changes between builds. Rejected in favour of recording the decision once in `WorkflowPolicy.Split`.

## Consequences

**Positive**

- A given source produces the same errors from a file and from text. `TestParseWorkflowStringMatchesFileErrors` checks this.
- Defaults are applied in one pipeline.
- A split decision made before a lock change survives the change. `TestSplitDecisionSurvivesLockChange` checks this.
- The browser editor still runs offline and downloads nothing. The PR reports that all 383 repository lock files are unchanged.

**Negative**

- A workflow with several errors may now report a different error first. No error is lost, but scripts that match the first message may change.
- The browser editor now reports more errors, so contributors need the docs that list which checks it cannot run. The README addition covers this.
- Internal helpers were renamed (`parseFrontmatterSection`, `readAndParseFrontmatter`, `parseStringFrontmatter` became `parseFrontmatter`). The public `ParseWorkflowString` signature is unchanged.
- Not verified from the diff: whether any caller relied on the removed compiler-level `split` OR. The tests in this PR do not cover that case.
