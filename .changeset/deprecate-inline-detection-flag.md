---
"gh-aw": major
---

Breaking change on recompilation: deprecate and ignore `features.gh-aw-detection`. After recompilation, omitted, `true`, and `false` all select bundled threat detection; `false` previously selected inline detection. The compiler warns whenever the flag is present. Remove it from workflow sources; a future compiler may reject it.

Detection disable settings (`safe-outputs.threat-detection: false` and `enabled: false`), custom-only `engine: false`, and the runtime skip guard retain their behavior. Existing locks pinned to older actions are unchanged until recompiled. Previously inline workflows must satisfy bundled engine requirements; select a supported detector explicitly if needed. Custom artifact readers should consume `detection_result.json` and usage evidence rather than inline `detection.log`. Raw transcripts and engine step summaries are not uploaded.
