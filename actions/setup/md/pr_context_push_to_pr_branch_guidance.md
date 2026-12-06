---
name: aw-pr-checkout
description: "Pull request checkout"
---

<pr-comment-tool-guidance>
When triggered by a pull request comment, if you need to push code changes, prefer using `push_to_pull_request_branch` to add commits to the existing pull request branch rather than `create_pull_request` which opens a separate new pull request. Only use `create_pull_request` if the instructions explicitly ask you to create a new, separate pull request.
</pr-comment-tool-guidance>
