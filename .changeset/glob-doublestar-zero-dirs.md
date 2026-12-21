---
"gh-aw": patch
---

In file-selection globs, a whole `**/` segment now matches zero or more directories, as the `allowed-files` reference documents and as compile-time `file-glob` validation already did. `src/**/*.go` matches `src/main.go` as well as `src/pkg/main.go`, and `**/package.json` matches the root `package.json`.

This loosens `allowed-files` for `create-pull-request` and `push-to-pull-request-branch`: files directly under a `**/` prefix that were rejected are now admitted. It also widens repo-memory `file-glob` and `upload_artifact` filters, and tightens `excluded-files`, whose generated `:(exclude)` pathspecs now also drop those files from the patch.

`protected-files` exclusions and branch, ref and repository allow-lists (`allowed-base-branches`, `allowed-branches`, `dispatch-workflow` `allowed-refs`) are unchanged: their `**/` still requires at least one directory. A `**` glued to a name, as in `docs**/*.md`, still requires the `/` in every matcher, including memory JSON-schema targets.
