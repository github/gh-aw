---
"gh-aw": major
---

**Breaking change:** `gh aw audit <base> <compare...>` and the deprecated `audit diff` now always compare ordered Unified Agent Session traces. Reports summarize divergences across all channels. Update JSON consumers to accept `dtw` per comparison.
