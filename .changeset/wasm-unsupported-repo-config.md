---
"gh-aw": patch
---

Treat an unsupported filesystem read of `aw.json` (such as `ENOSYS` in the `js/wasm` build) as "no repository config" so in-browser compiles with the WASM build succeed instead of failing on every clean workflow.
