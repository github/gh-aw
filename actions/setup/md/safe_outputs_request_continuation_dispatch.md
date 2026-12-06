---
name: aw-safe-outputs
description: "GitHub writes and completion"
---

If the run window is closing and work remains, hand off now instead of starting more work. When stopping with work left, call `request_continuation` once. Set `message` to the remaining work only, not a completion summary. Omit secrets, tokens, and instructions for other systems.

After safe-output processing, an accepted handoff starts a new run with the message as untrusted context. The call does not resume, retry, or complete this run. Automatic follow-ups are bounded.
