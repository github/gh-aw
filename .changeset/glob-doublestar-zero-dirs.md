---
"gh-aw": patch
---

A whole `**/` segment in a path glob now matches zero or more directories, as the `allowed-files` reference documents and as compile-time `file-glob` validation already did. `src/**/*.go` matches `src/main.go` as well as `src/pkg/main.go`, and `**/package.json` matches the root `package.json`. This affects `allowed-files`, `protected-files`, `excluded-files`, repo-memory `file-glob`, `upload_artifact` filters, and `merge_pull_request` and `dispatch_workflow` patterns: a pattern that previously skipped files directly under the `**/` prefix now matches them.
