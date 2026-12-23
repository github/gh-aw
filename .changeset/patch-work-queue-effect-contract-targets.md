---
"gh-aw": patch
---

Work queue Works can bind a worker's writes to specific resources: when a Work payload's `effect_contract` lists `targets`, every Claim-scoped effect must land on a matching resource. The stale PR cleanup producer now binds each Work to its pull request, so the worker cannot comment on, label or close any other pull request.
