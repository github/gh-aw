---
"gh-aw": major
---

Recompiling no longer grants storage access based on an authored drive action or checkpoint step ID. For your own drive checkout, declare `contents: read`, `id-token: write`, and `drives: read` on the job. Use `drives: write` for a writable checkout or commit. Declare `actions: read` if your own step reads workflow artifacts. Generated restores and saves need no migration.
