---
"gh-aw": patch
---

Stage the AWF reflect payload with symlink-safe I/O. The host-side summary step reads one bounded, guarded snapshot of the sandbox-written `awf-reflect.json`, refusing symlinks and hard links. Snapshots are written and verified in a fresh directory before atomic publication, and reflect artifact inclusion requires an explicit staging-success output, so failed staging cannot publish partial or unrelated data. Malformed JSON diagnostics no longer include payload excerpts, and logged summaries neutralize runner commands. Both the reflect step summary and artifact staging explicitly skip non-Linux hosts because equivalent guarded I/O is unavailable, including Windows hosts running the engine in WSL.
