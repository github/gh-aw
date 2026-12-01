# ADR-82992: Harden Post-Agent Host Copies Against Planted Symlinks

**Date:** 2026-12-01
**Status:** Draft
**Deciders:** pelikhan (PR author)
**Pull Request:** [#82992](https://github.com/github/gh-aw/pull/82992)

## Context

Compiler-generated host steps that run after the agent copy files out of trees the agent can write: `/tmp/gh-aw`, `/tmp/gh-aw/threat-detection`, and session state under the runner `HOME`. They copy into log and artifact locations, some of which sit next to trusted files under `${RUNNER_TEMP}/gh-aw`.

Path-based `cp`, `cp -r`, `cp -a` and `mv` follow a symlink that is already present at the destination leaf or at any destination parent directory. A misbehaving or compromised agent can plant such a link before it exits. A trusted host step would then write outside the sandbox. One target is the action modules in `${RUNNER_TEMP}/gh-aw/actions`, which a later secret-bearing step loads with `require()`. Overwriting them turns a sandboxed agent into code execution with secrets.

Forces:

- Restricting agent tools (for example removing `find -exec`) does not close the gap. Any tool that can create a symlink is enough.
- The AWF sandbox constrains what the agent can write. It does not constrain what host steps write after the agent exits.
- Copies must keep working on GNU/Linux runners and on macOS (bash 3.2, BSD userland).
- Diagnostics are written to public workflow logs. They must not leak file contents, link targets or host layout, and agent-chosen names must not inject workflow commands.
- Several copy sites previously ignored all errors (`|| true`, `2>/dev/null`). A refusal must be visible, not silent.

## Decision

Route every post-agent host copy with an agent-writable source or destination through one shared no-follow copy helper, and document the rule in the compiler threat spec.

1. **Helper.** `actions/setup/sh/safe_copy_lib.sh` implements the rules and `actions/setup/sh/safe_copy.sh` exposes `file` and `tree` modes with `--no-clobber` and `--exclude`. The helper:
   - treats `/tmp`, `$RUNNER_TEMP`, `$HOME` and `$TMPDIR` as trusted roots, and requires every component below the root to be a real directory, creating missing ones one component at a time;
   - refuses a symlinked or non-regular destination leaf, a symlinked or non-directory parent, `..` components and relative paths;
   - skips symlinked and special source entries and never traverses them (`find -P`);
   - writes data to a staging file created exclusively (`set -C`, which uses `O_EXCL`), then renames it over the destination (`mv -T` when GNU `mv` is available);
   - fails closed with a non-zero exit when a destination is refused.
2. **Diagnostics.** Refusals are `::error::` lines with a stable reason code (for example `symlinked-destination`, `symlinked-parent`, `staging-failed`). Paths are shown relative to `${RUNNER_TEMP}`, `${TMPDIR}` or `~`, control characters are stripped, and link targets and contents are never printed. Per-entry decisions are `::debug::` lines emitted only when `RUNNER_DEBUG=1`. Tree copies print a one-line summary of counters.
3. **Call sites.** The compiler emits the helper for:
   - the Copilot session state copy (`copy_copilot_session_state.sh`);
   - the safe-outputs and work-queue finish copies (`compiler_yaml_step_lifecycle.go`);
   - ARC DinD artifact consolidation (`arc_dind_artifact_consolidation.go`), which merges `/tmp/gh-aw` into `${RUNNER_TEMP}/gh-aw` with `--no-clobber --exclude actions`, so it never overwrites existing files and never adds files to the trusted actions directory;
   - threat-detection firewall log and retry-file copies (`threat_detection_steps.go`);
   - Gemini client error files (`gemini_engine.go`), which are moved only when they are regular files.
4. **Durable session.** `actions/setup/js/durable_session.cjs` refuses symlinked path components during capture and trim, and skips symlinked or non-regular session entries.
5. **Specification.** Compiler threat spec rule CTR-040 (`docs/src/content/docs/specs/compiler-threat-detection-spec.md`, Section 5.1.5 and Section 7.19, test T-CTR-055) requires the helper or an equivalent runtime guard. The TLA+ model `specs/workflow-security/HostArtifactCopy.tla` checks trusted-module integrity, refusal status, diagnosed refusals, privacy-preserving logs and absence of log injection.

## Alternatives Considered

1. **Remove `find` and `-exec` from agent tool allowlists.** This narrows one way to plant links. It was rejected as the sole fix because any tool that can create a symlink, including the agent's own file-writing tools, is enough.
2. **Use `cp -P`, `--no-dereference` or `rsync` flags.** These stop dereferencing a symlinked source or leaf in some cases. They were rejected because they do not protect parent directory components, the flags differ between GNU and BSD, and `rsync` is not guaranteed on every runner.
3. **Copy into a fresh runner-owned directory outside agent-writable trees.** This removes the shared destination entirely and remains a good longer-term option. It was not chosen now because it changes the artifact layout that downstream jobs, uploads and tooling depend on, which is a larger change than this fix.
4. **Rely on AWF read-only mounts.** Read-only mounts constrain only what the agent can write inside the sandbox. They do not affect host steps that run after the agent, which is where the link is followed.

## Consequences

**Positive**

- A planted leaf, parent or source symlink can no longer redirect a post-agent host write outside the intended destination, and trusted action modules are protected.
- One helper covers all mapped copy sites, so new sites have a single pattern to follow and CTR-040 gives reviewers a rule to check.
- Refusals are visible with stable reason codes, while logs stay free of contents, link targets and raw host paths.

**Negative**

- Each file copy now runs extra `lstat` checks, a staging write and a rename, which adds small per-file overhead.
- Copies that previously succeeded by following a link now fail closed or skip the entry. This is the intended behavior, but it can surface as new errors or missing files in logs and artifacts.
- The helper must stay compatible with bash 3.2 and BSD userland, which limits the shell features it can use.
- Any new host copy from an agent-writable tree must use the helper. Plain `cp` in a new compiler emission site would reintroduce the gap until a test or review catches it.
