---
title: Package Manifest (aw.yml)
description: Reference for the aw.yml package manifest used by gh aw add and gh aw compile.
sidebar:
  order: 320
---

Use `aw.yml` to describe an installable agentic workflow package.
`gh aw add` uses this manifest when installing packages, and
`gh aw compile` validates repository-root manifests before compilation.

For the normative file-format definition, see the
[Package Management (Spec)](/gh-aw/specs/repository-package-manifest-specification/).

## Package reference formats

Repository references take the form `OWNER/REPO` or `OWNER/REPO/PATH/TO/PACKAGE`. The package root is the folder that contains `aw.yml`.

## Fields

| Field | Type | Required | Notes |
| --- | --- | --- | --- |
| `manifest-version` | string | No | Current supported value: `"1"`. Defaults to `"1"` when omitted. |
| `min-version` | string | No | Minimum compatible `gh aw` version in `vMAJOR.minor.patch` form, such as `v0.38.0`. |
| `name` | string | Yes | Human-readable package name. Must be non-empty after trimming whitespace. |
| `emoji` | string | No | Optional package emoji for display in package metadata. |
| `icon` | string | No | Optional package icon: an emoji, a GitHub primer octicon name in `:name:` format (e.g. `:check-circle:`), or a package resource path to an SVG file. |
| `description` | string | No | Optional package description. `gh aw add` warns when it exceeds 255 characters. |
| `private` | boolean | No | Marks the package as unavailable for installation. Defaults to `false`; `gh aw add` refuses packages set to `true`. |
| `experimental` | boolean | No | Marks the package as experimental. Defaults to `false`; `gh aw add` displays a warning when set to `true`. |
| `files` | array of strings | No | Deprecated; use `includes`. Package-root-relative paths, following the rules in [Installable workflows](#installable-workflows). |
| `includes` | array | No | Installable entries or paths to other `aw.yml` manifests, included recursively. Entries are path strings (including skill and agent paths), `/*` wildcards, or source-to-destination mappings. See [Installable workflows](#installable-workflows). |
| `resources` | array | No | Repository assets copied from package-relative `source` paths to allowlisted repository-relative `destination` paths. |
| `config` | array | No | Experimental ordered repository setup actions applied by `gh aw add-wizard`. |

### Repository labels

Use a `repo-label` config action to create a repository label or reconcile an
existing label's description and color:

```yaml
config:
  - type: repo-label
    name: automation
    description: Managed by an agentic workflow
    color: 1f6feb
```

The `name` must be non-empty and at most 50 characters. The `description` must
be non-empty and at most 100 characters. `color` must be a six-character
hexadecimal value without a leading `#`.

## Imported manifests

Use `includes` entries naming `aw.yml` files to compose a package from manifests in the same repository:

```yaml
name: Central Agentic Ops
includes:
  - activity/aw.yml
  - ambient-context/aw.yml
  - dashboard/aw.yml
```

Import paths resolve relative to the declaring manifest and must name an `aw.yml` file within the repository. A nested package may import a manifest above it (for example `../aw.yml`) as long as that manifest does not import the nested package back. Imports that reach above the repository root are rejected. An entry that resolves to the declaring manifest itself (for example `./aw.yml` inside `child/aw.yml`) is ignored with a warning.

Imports are recursive. The imported manifests' workflows, resources, skills, and agents join one install list, while metadata and `config` come from the top-level manifest. `gh aw` rejects import cycles and any files that would install to the same destination, including case-insensitive clashes. A manifest that only declares imports does not auto-discover workflows from its own directory.

## Installable workflows

If `files` is present, valid entries become the install bundle. Two entry kinds are supported:

- **Agentic workflow markdown**: `.md` paths under `workflows/` or `.github/workflows/`. `gh aw add` compiles these to lock files and fetches their dependencies.
- **Raw GitHub Actions YAML**: `.yml` paths (not `.lock.yml`) that are direct children of `.github/workflows/`. `gh aw add` copies them verbatim to `.github/workflows/<name>.yml` with no frontmatter processing, dependency fetch, or compilation. Nested subdirectories and `.yml` files under `workflows/` are not accepted.

### Path resolution rules

| Path | Resolved against | Notes |
| --- | --- | --- |
| String entry starting with `.github/` | Consuming repository root | Applies even inside a nested package. `.github/workflows/nightly.md` in `factory/aw.yml` is the repository-root file. |
| Other string entry (such as `workflows/review.md`) | Package root | |
| Mapping `source` | Package root | |
| Mapping `destination` | Consuming repository root | |

A string entry or mapping `source` may end in a single `/*` wildcard to include supported direct children. The wildcard does not recurse, and `*` is not supported elsewhere. Matches follow the same workflow, skill, and agent path rules as explicit entries. For wildcard mappings, `destination` must be the `.github/workflows/` folder, and each matching file keeps its source filename.

### Source-to-destination mappings

Use mapping entries to keep workflow assets inert in the distribution repository while still installing them into the consuming repository's `.github/workflows/`:

```yaml
name: Factory
includes:
  - source: payload/workflows/reviewer.md
    destination: .github/workflows/reviewer.md
    kind: agentic-workflow
  - source: payload/workflows/controller.yml
    destination: .github/workflows/controller.yml
    kind: action-workflow
  - source: payload/extra-workflows/*
    destination: .github/workflows/
```

With a nested package reference such as `owner/repo/factory`, the files above are fetched from `factory/payload/workflows/` and installed to `.github/workflows/`. Because the sources live outside `.github/workflows/` in the distribution repository, they never run there.

The optional `kind` field is either `agentic-workflow` (`.md`) or `action-workflow` (`.yml`) and must match the source extension.

Mappings are rejected when `source` or `destination` is absolute, contains `..`, points at a symbolic link, uses an unsupported extension (or `.lock.yml`), changes the file extension between source and destination, or targets anything other than a direct child of `.github/workflows/` (wildcard mappings target the folder itself). Two entries installing to the same destination are rejected before any file is written.

`gh aw add`, `gh aw add-wizard`, and `gh aw update` all use these same mapping rules.

String entries can also install skill directories under `skills/` or `.github/skills/` when they contain `SKILL.md`, and agent Markdown files under `agents/` or `.github/agents/`.

If `files` is omitted or no valid entries remain after filtering, `gh aw add` discovers installable Markdown files under `workflows/` and `.github/workflows/`. If none resolve, validation fails.

## Resources

The `resources` field copies repository assets as-is without executing them during installation. Each entry maps a package-relative `source` to a repository-relative `destination`. Supported destinations are direct `.yml`/`.yaml` children of `.github/ISSUE_TEMPLATE/`, `.github/CODEOWNERS`, files under `.github/aw/`, and `.mjs`/`.cjs` helper scripts under `.github/workflows/shared/`.

Resource destinations must be unique, including case-insensitive comparisons. Path traversal, symbolic links, non-regular local files, and destinations outside the allowlist are rejected. Installed resources are tracked with package-scoped ownership metadata in `.github/aw/packages/*.json`.

When the last workflow from a package is removed, unchanged package-owned files are deleted and locally modified files are retained. Cleanup rejects malformed ownership records and destinations that escape the repository (including through symbolic links) before hashing or deleting anything. Recorded hashes detect local modifications but never authorize deletion outside the repository.

## Project settings

When a local or remote package includes `.github/workflows/aw.json`, `gh aw add` merges its settings with the repository's settings. Package values override matching keys, but other nested settings stay intact. For example, a package can change the maintenance runner without changing the project's time zone.

The command validates the merged settings in memory before writing `aw.json`. If validation fails, the existing file stays unchanged and no new settings file is created.

## Package documentation

Package documentation must be `README.md` at the package root; a missing file fails validation. The manifest does not support a `docs` field. The embedded JSON schema source of truth is `pkg/parser/schemas/aw_manifest_schema.json`.

## Example

```yaml
name: Repo Assist
emoji: 🤖
description: Friendly repository automation for review and issue triage
includes:
  - packages/common/aw.yml
  - workflows/review.md                # agentic workflow — compiled on install
  - .github/workflows/nightly-review.md # repository-root-relative string entry
  - .github/workflows/ci.yml           # raw Actions YAML — copied verbatim
  - source: payload/workflows/reviewer.md   # package-relative source
    destination: .github/workflows/reviewer.md
```
