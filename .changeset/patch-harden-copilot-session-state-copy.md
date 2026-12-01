---
"gh-aw": patch
---

Harden the Copilot session state copy step so it never follows symbolic links in the source or destination paths and publishes each copied file through a fresh staging file.
