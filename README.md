# Copilot PR NLP Analysis History

This directory contains historical NLP analysis results of Copilot-authored PRs.

## Latest Analysis: 2026-12-25

- **PRs analyzed**: 53 merged in the last 7 days (49 with discussion)
- **Messages**: 1494 collected; 818 automation excluded; 434 scored (276 Copilot, 158 human)
- **Average sentiment**: 0.046 (median 0.044); 45.9% positive, 41.7% neutral, 12.4% negative
- **Coverage caveat**: pre-fetched comment files were empty (0/53); comments were fetched live. 6 PRs had integrity-filtered endpoints. Window counts are not directly comparable with the prior 80-PR window.

## Files

- `nlp-analysis-YYYY-MM-DD.json` - Daily analysis summaries with sentiment, topics, keywords
- `nlp-analysis-history.jsonl` - One line per run (trend data)
- `latest-analysis.md` - Short summary of the most recent run
- `README.md` - This file

## Trends

Compare `avg` and `pos_pct` across rows of `nlp-analysis-history.jsonl`. Check `prs_partial_access` and `comment_source` before comparing runs, because coverage varies between runs.
