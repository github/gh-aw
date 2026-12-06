---
"gh-aw": minor
---

Automatically append SHA-256 integrity checkpoints to newly assembled unified
agent session artifacts after redaction, grading, and RFC 8785 JSON
canonicalization. Verify the original bytes, including for older artifacts that
use a different key order. Keep checkpoint-free files readable and exclude
checkpoint metadata from activity and graders.
