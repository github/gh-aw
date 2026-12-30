# NLP Analysis - 2026-12-30

- PRs analyzed: 13 merged 2026-12-23 to 2026-12-30 (12 with scored discussion; #94052 automation-only comments, reviews integrity-filtered)
- Messages: 385 collected; 183 automation excluded; 72 empty review containers dropped; 128 scored (86 Copilot, 42 human)
- Sentiment (TextBlob, n=128): mean +0.039, median +0.000; positive 35.9%, neutral 48.4%, negative 15.6%
- Group means: Copilot +0.033, human +0.050
- Stage means early/mid/late: +0.012 / +0.045 / +0.062
- Topics: Testing & CI 70.3% of messages, Bug fixes 49.2%, Compiler & validation 45.3%; K-means k=8, silhouette 0.075 (weak)
- Sensitivity: dropping 59 templated Copilot status notes moves mean to +0.045
- Coverage caveat: pre-fetched comment files were all {}; comments fetched live. Window (Dec 23-29) overlaps prior runs, so counts are not directly comparable.
