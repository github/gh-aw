---
"gh-aw": patch
---

In file-selection globs, a whole `**/` segment now matches zero or more directories, as the `allowed-files` reference documents and as compile-time `file-glob` validation already did. `src/**/*.go` matches `src/main.go` as well as `src/pkg/main.go`, and `**/package.json` matches the root `package.json`.

This loosens `allowed-files` for `create-pull-request` and `push-to-pull-request-branch`: files directly under a `**/` prefix that were rejected are now admitted. It also widens repo-memory `file-glob` and `upload_artifact` filters, and tightens `excluded-files`, which now also drops those files from the patch and from the linearized commit written on merge replay.

`excluded-files` otherwise keeps git's default pathspec semantics, so `*.yml` still excludes nested files. Each whole `**/` segment followed by more pattern adds a git pathspec variant without it, so a pattern with more than six of them is rejected.

`protected-files` exclusions, the `upload_artifact` `allowed-paths` policy, and branch, ref and repository allow-lists (`allowed-base-branches`, `allowed-branches`, `dispatch-workflow` `allowed-refs`) are unchanged: their `**/` still requires at least one directory. A `**` glued to a name, as in `docs**/*.md`, still requires the `/` in every matcher, including memory JSON-schema targets.
