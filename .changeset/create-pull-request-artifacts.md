---
"gh-aw": minor
---

Let `create_pull_request` publish pull request artifacts on the PR it creates through a new `artifacts` field. Artifacts support Markdown PNG attachment references and `#aw_ID` temporary ID references, are enabled by default, and can be limited or disabled with `safe-outputs.create-pull-request.max-artifacts` (default 3; `0` disables).
