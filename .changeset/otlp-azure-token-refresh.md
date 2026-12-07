---
"gh-aw": patch
---

Refresh Microsoft Entra access tokens for Azure Monitor OTLP export before they expire and retry once after HTTP 401, so long-running jobs keep exporting telemetry.
