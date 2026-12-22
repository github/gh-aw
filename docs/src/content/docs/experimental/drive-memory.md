---
title: Drive Memory
description: Private-preview GitHub Drives integration reference.
sidebar:
  order: 1510
---

Drive memory is an experimental, feature-gated integration backed by the [GitHub Drives preview](https://github.com/actions/gh-drives-preview). Do not configure it unless GitHub has explicitly enrolled the repository in the private preview.

> [!CAUTION]
> Drive memory and the underlying GitHub Drives service are experimental. This
> reference records behavior for enrolled preview repositories and is not a
> recommendation for general use.

## Preview behavior

For enrolled preview repositories, the compiler mounts configured drives into the agent at `/tmp/gh-aw/drive-memory/` (or `/tmp/gh-aw/drive-memory-{id}/` for named entries). It grants the generated job `contents: read`, `id-token: write`, and the required `drives` permission.

Jobs that restore memory get `drives: read`. Only jobs that commit changes get `drives: write`. With threat detection, the agent reads the drive and a separate update job writes it after detection succeeds.

**Release note:** Recompiling no longer adds permissions just because your job calls a drive action. For your own checkout, declare `contents: read`, `id-token: write`, and `drives: read` on the job. Use `drives: write` instead for a writable checkout or commit. For example, a custom job that declared only `contents: read` must now add the other two permissions.

The compiler checks out each drive before the agent and commits validated changes afterward. With threat detection enabled, it stages drive contents as an artifact; a separate `update_drive_memory` job publishes it only after the agent succeeds and detection explicitly accepts the output, and verifies the drive has not changed since checkout. Failed, skipped, missing, or rejected detection blocks publication, including rejection in warning mode.

Drive names are repository-wide and branch-aware according to the preview service. GitHub Drives allows one active writer for a drive, so overlapping runs that write the same drive can contend for the writer lease.

Drive publication intentionally supports admitted issue and slash-command runs; it does not use the Actions cache service's event allowlist or `cache-mode` policy. The pinned preview action requests storage using the repository, `GITHUB_REF`, and drive name. Runs sharing that scope can exchange persisted content across event types. Detection acceptance and configured validation do not authenticate the content or guarantee safe interpretation by a later agent; the detector's no-output short-circuit is not a scan of every drive file. Do not share a drive scope across contexts that require stronger producer isolation.

`restore-only: true` and dry-run prevent compiler-managed drive publication, not local file edits or arbitrary script effects. Without threat detection, writable drives retain same-job publication without a detection gate. The compiler does not verify the preview service's server-side namespace enforcement.

## Validation

Drive-memory supports the same `validation.json-schemas` declarations as repo-memory and cache-memory. Each declaration has an inline `schema` and may specify a relative file path or glob (with `*` within a path segment and `**` across segments). If `file` is omitted, the schema applies to every eligible `.json` and `.jsonl` file in the memory directory, excluding `.git`; omit `format` too so the format is inferred for each file. Otherwise, each path must exist, each glob must match at least one file, and every matched file must pass validation before the drive accepts or persists the candidate. The format is inferred from each matched file's `.json` or `.jsonl` extension (case-insensitive). Optional `format: json` or `format: jsonl` overrides inference and is required for other extensions.

JSON requires one non-empty document. JSONL validates each physical record independently, accepts LF/CRLF and an optional final newline, permits an existing empty file, and rejects blank or malformed records with a line number. Schema validation runs after filtering and configured normalization, before an optional `validation.script`, and gates drive persistence. The supported vocabulary is `type`, primitive `enum`, `required`, nested `properties`, `additionalProperties: false`, `items`, and standalone `oneOf`/`anyOf` (maximum depth 32); this is not full JSON Schema. Numeric enum integers must be exactly representable by JavaScript, and values checked against numeric enums must not lose precision during JSON parsing. Unsupported keywords are rejected at compile time. A script remains useful for cross-file or domain-specific rules. See [Cache Memory](/gh-aw/reference/cache-memory/) for a complete example and details.

## Drive size

`disk-size` sets the size used when creating a new drive; it is ignored for an existing drive. The value must be a number with an optional `K`, `M`, `G`, or `T` suffix (for example `100M`). Suffixes such as `1GB` are rejected at compile time. Leading/trailing whitespace is trimmed and lowercase suffixes (for example `100m`) are normalized to upper case automatically. A drive of `100M` is enough for typical memory files:

```yaml
tools:
  drive-memory:
    drive-name: my-drive
    disk-size: 100M
```

## Limitations

- GitHub-hosted `ubuntu-latest` is the supported preview runner.
- Repositories must be enrolled in the GitHub Drives preview.
- Drive mounts are not supported inside job containers.
- The upstream actions currently have no versioned release, so gh-aw pins the preview `main` commit.
- Do not store secrets in drive memory.
