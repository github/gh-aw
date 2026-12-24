---
"gh-aw": major
---

**Breaking change:** `gh aw audit <base> <compare...>` and the deprecated `audit diff` now compare ordered Unified Agent Session traces by default. Reports include a DTW section and JSON includes `dtw` per comparison. Use `--dtw=false` to retain the previous output and skip alignment. Choose a profile with `--dtw-profile` or include event pairs with `--dtw-path`.
