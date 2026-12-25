# NLP Analysis - 2026-12-25

- PRs analyzed: 53 merged 2026-12-18 to 2026-12-25 (49 with discussion; 4 without)
- Messages: 1494 collected; 818 automation excluded; 434 scored (276 Copilot, 158 human); 7 duplicates removed
- Sentiment (TextBlob, n=434): mean +0.046, median +0.044; positive 45.9%, neutral 41.7%, negative 12.4%
- Group means: Copilot +0.056, human +0.029
- Stage means early/mid/late: +0.052 / +0.027 / +0.056
- Topics: keyword buckets led by Testing & CI (74.9%), then Bug fixes & regressions (55.1%); K-means k=8, silhouette 0.067 (weak)
- Sensitivity: excluding 56 templated Copilot "prep" messages moves the mean from +0.046 to +0.044
- Coverage caveat: pre-fetched comment files were empty (0/53); comments, reviews and review comments were fetched live. 6 PRs had at least one integrity-filtered endpoint. The 7-day window (53 PRs) is smaller than the prior 12-24 window (80 PRs), so window-level counts are not directly comparable.
