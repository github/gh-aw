# ADR-87509: Cap Stdout from Source-Download Git Archive

**Date**: 2026-12-12
**Status**: Draft
**Deciders**: Unknown [TODO: verify]

---

### Context

`gitutil.SourceCommandOutputContext` runs `git archive --remote=<repo> <ref> -- <path>` to fetch a single workflow or include file from a remote repository. It collected all stdout with `cmd.Output()`, which buffers the entire response in memory before the tar stream is parsed. A remote can therefore force an unbounded in-memory allocation during a source download. Both callers (`pkg/cli/download_workflow.go` and `pkg/parser/remote_download_file.go`) already fall back to a `git clone` on any error, so a size-based failure changes only the path taken for an oversized file. Typical workflow and include files are far smaller than the cap. The related policy for these commands is recorded in ADR-79067.

### Decision

We will bound stdout of source-download Git commands at 64 MiB (`maxSourceCommandOutputBytes`). `runSourceCommandOutput` replaces `cmd.Output()` in `SourceCommandOutputContext` and in its credential-free retry. Stdout goes through a `boundedBuffer`; a write past the limit fails, `os/exec` closes the pipe, and the producing process receives SIGPIPE. The function then returns `errSourceCommandOutputTooLarge`, which callers treat as a normal error and fall back to clone. Stderr keeps its leading 32 KiB, matching what `exec.Cmd.Output` stores in `ExitError.Stderr`, so authentication-failure detection and the credential-retry path behave as before. The primary driver is availability and memory safety: remote content must not control how much memory the CLI allocates.

### Alternatives Considered

#### Alternative 1: Keep unbounded `cmd.Output()`

Leave stdout buffering as it was. This keeps the code unchanged and avoids any new failure mode for large files. It was not chosen because a remote can force arbitrarily large allocations before any archive validation occurs.

#### Alternative 2: Silently truncate stdout at the cap

Use the `discardExcess` mode already present in `boundedBuffer` (used for stderr) to drop bytes past the limit and report success. This keeps memory bounded without killing the process. It was not chosen because the command would return a truncated archive with no error, so callers could not distinguish "too large" from a valid file. The fallback to clone depends on an error return.

### Consequences

#### Positive
- Memory used for a single source-download response is bounded at 64 MiB, regardless of what the remote sends.
- Oversized responses produce a typed error (`errSourceCommandOutputTooLarge`), so existing fallback paths handle them without new branches.
- Stderr retention is unchanged, so authentication-failure detection and the anonymous retry keep working.

#### Negative
- Files above 64 MiB now take the git clone fallback, which is slower and needs more disk and network.
- The cap is a fixed constant; changing it requires a code change.
- The new tests (`TestBoundedBufferEnforcesLimit`, `TestRunSourceCommandOutput`) and the existing `TestSourceCommandContext*` tests were not executed in the authoring sandbox. CI must run them.

#### Neutral
- Behavior is identical for responses within the limit.
- `TestRunSourceCommandOutput` spawns `sh` and is skipped on Windows.

---

*ADR drafted by the Design Decision Gate from PR #87509 evidence. Review and finalize before changing status from Draft to Accepted.*
