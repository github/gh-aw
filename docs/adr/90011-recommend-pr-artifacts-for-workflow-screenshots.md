# Recommend pull request artifacts for workflow screenshots

- **Status:** Draft
- **Deciders:** pelikhan (PR author)
- **Date:** 2026-12-18
- **PR:** [#90011](https://github.com/github/gh-aw/pull/90011)

## Context

Workflows that publish screenshots with `safe-outputs.upload-asset` commit image files to an orphaned Git branch, which grows repository storage over time. PR review evidence does not need persistent Git history. The reference docs already prefer `upload-artifact` with `skip-archive: true` for images and reserve `upload-asset` for persistent, publicly addressable URLs. `safe-outputs.create-pull-request-artifact` (`pkg/workflow/create_pull_request_artifact.go`) can attach PNG files to a pull request without adding them to Git history.

Authors do not see this guidance at the point of use. `gh aw fix` runs codemods over workflow frontmatter, but every codemod previously had to transform the workflow (`Apply` was required), so there was no channel for a non-blocking recommendation. Whether `upload-asset` can publish images is only visible from `allowed-exts`. An absent setting means the PNG and JPEG defaults.

## Decision

Add an advisory-only fix codemod, `upload-asset-image-advisory`. It warns when `upload-asset` (or the legacy `upload-assets` key) can publish image files and recommends `create-pull-request-artifact` for PR screenshots. It does not change the workflow's publication settings.

- `Codemod` gains an optional `Advise func(frontmatter map[string]any) string`. An advisory codemod may omit `Apply`. The transform loops in `applyCodemodsUntilStable` and `applyFormatCodemods` skip advisory-only entries.
- `processWorkflowFileWithInfo` prints advice in dry-run and write modes, including when no transformation applies. The codemod can be disabled through the existing codemod disable list.
- Image detection treats a missing `allowed-exts` and an empty list as the image defaults. Any known image extension in the list counts as image-capable. A list with only non-image extensions produces no advice. `upload-asset: false` produces no advice, and a canonical `upload-asset` key takes precedence over `upload-assets`.

## Alternatives Considered

1. **Rewrite `upload-asset` to `create-pull-request-artifact` automatically.** Rejected. The outputs publish differently: `upload-asset` yields persistent public URLs, while PR artifacts attach to the pull request. A rewrite would change what consumers of the workflow receive.
2. **Documentation only.** Rejected as the sole change. Authors who never open the reference are not prompted. The docs note is kept alongside the advisory.
3. **Reject image extensions in `upload-asset` at compile time.** Rejected. Charts and reports may need persistent image URLs, so this would break valid configurations.
4. **Advisory codemod in `gh aw fix` (chosen).** Non-breaking, shown at fix time, and reuses the existing codemod disable mechanism.

## Consequences

**Positive**

- Workflows that run `gh aw fix` get a pointer to a publication path that does not add images to Git history.
- Existing compiled workflows do not change. The codemod only prints a warning and reports no applied fix.
- Advice appears in dry-run mode, so authors can review it before any file is written.

**Negative**

- The advisory fixes nothing. Existing workflows keep adding images to the asset branch until their authors act.
- `Codemod` now has two kinds of entries. Any future loop that calls `Apply` must skip advisory-only entries. The PR covers the two current loops, but this is an easy place to regress.
- Detection uses frontmatter only. `upload-asset` used for non-screenshot images, such as charts that need persistent URLs, also receives the advice. Authors should read it as a recommendation, not an error.
