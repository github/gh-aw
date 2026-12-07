---
"gh-aw": major
---

Project-mode work-queue pools no longer manage a GitHub Projects v2 board.
They track task Issues labeled `<label>:<pool>`, and moving or deleting a
Project card no longer cancels Work. `gh aw work-queue graph` also drops its
Mermaid dependency graph and changes its columns from Pending, Running, and
Completed (with Cancelled listed separately) to Todo, In progress, Done, and
Not planned.

**Breaking change:** Existing project-mode users lose the API-managed board
and card-driven cancellation. Project mode now enables task-Issue tracking:
remove `issues: false`, and ensure the generated `<label>:<pool>` label is no
longer than GitHub's 50-character limit.

**Migration guide:** Configure a GitHub Project to auto-add task Issues with
the pool label and enable **Sync with issue status**. Cancel available Work
with `gh aw work-queue cancel-work --work-id ID`; release a claimed Dispatch
first. Update scripts and documentation that depend on the old graph output.
`GH_AW_PROJECT_GITHUB_TOKEN` is no longer needed for project-mode work queues;
remove it only if no other workflow uses it.
