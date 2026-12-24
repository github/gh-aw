---
"gh-aw": major
---

**Breaking change:** `gh aw audit <base> <compare...>` and the deprecated `audit diff` now always compare ordered Unified Agent Session traces. Reports include a DTW section. Update JSON consumers to accept `dtw` per comparison. Choose a profile with `--dtw-profile` or include event pairs with `--dtw-path`.
