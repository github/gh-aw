---
"gh-aw": minor
---

Let `create_pull_request` publish pull request artifacts on the PR it creates through a new `artifacts` field. Artifacts support Markdown PNG attachment references and `#aw_ID` temporary ID references, and require explicit opt-in with `safe-outputs.create-pull-request.max-artifacts` (default 0; set 1–5 to enable).
