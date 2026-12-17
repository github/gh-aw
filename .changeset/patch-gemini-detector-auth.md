---
"gh-aw": patch
---

Preserve Gemini's AWF proxy authentication mode in fresh detector settings,
avoiding the `Invalid auth method selected` startup error. Keep Vertex and
Google-account authentication selection unchanged, and use writable detector
scratch for retry telemetry when no explicit telemetry destination is staged.
