---
"gh-aw": patch
---

Require the actor to be a GitHub account of type `Bot` before an `on.bots` allowlist match authorizes pre-activation or the `compute_text` allowlist fallback; other accounts are decided by `on.roles`. Documents the control in the compiler threat detection specification (1.0.124, Section 7.20) and adds the bounded `BotAllowlistAdmission.tla` model.
