# NLP Analysis - 2026-12-21

- PRs analyzed: 86 merged 2026-12-14 to 2026-12-21 (20 with at least one endpoint filtered by integrity policy)
- Messages: 1949 collected; 736 conversation (484 Copilot agent, 252 human); 1213 automation excluded
- Conversation polarity (lexicon, n=360 scored): mean +0.202; positive 50.8%, neutral 21.1%, negative 28.1%
- PR description polarity (TextBlob, n=86): mean -0.005, median 0.0
- Stage means start to end: +0.04 / +0.35 / +0.31 / +0.18 / +0.22
- Topics: K-means k=6, silhouette 0.017 (weak). Testing and bug-fix keyword buckets dominate conversation
- Comment data: live via pull_request_read (pre-fetched comment files were empty)
- Not comparable to prior runs: conversation scorer changed from TextBlob to lexicon in this run
