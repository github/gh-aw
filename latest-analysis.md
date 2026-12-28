# NLP Analysis - 2026-12-28

- PRs analyzed: 31 merged 2026-12-21 to 2026-12-27 (30 with scored discussion; 1 automation-only)
- Messages: 428 collected; 425 automation excluded; 286 scored (184 Copilot, 102 human); 142 empty review containers unscored
- Sentiment (TextBlob, n=286): mean +0.043, median +0.011; positive 42.0%, neutral 39.5%, negative 18.5%
- Group means: Copilot +0.056, human +0.019
- Stage means early/mid/late: +0.016 / +0.064 / +0.058
- Topics: keyword buckets led by Testing & CI (69.6%), then Compiler & validation (52.8%) and Bug fixes & regressions (52.1%); K-means k=8, silhouette 0.057 (weak)
- Sensitivity: dropping 61 templated Copilot status messages moves the mean from +0.043 to +0.034
- Coverage caveat: pre-fetched comment files were empty ({} for all PRs); comments, reviews and review threads were fetched live. PR 91444 reviews endpoint errored (its comments were automation-only). Prior 2026-12-25 run covered Dec 18-25 (53 PRs), so counts are not directly comparable.
