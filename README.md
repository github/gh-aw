# Copilot PR NLP Analysis History

This directory contains historical NLP analysis results of Copilot-authored PRs.

## Latest Analysis: 2026-12-28

- **PRs analyzed**: 31 merged in the last 7 days (30 with scored discussion)
- **Messages**: 428 collected; 425 automation excluded; 286 scored (184 Copilot, 102 human)
- **Average sentiment**: 0.043 (median 0.011); 42.0% positive, 39.5% neutral, 18.5% negative
- **Coverage caveat**: pre-fetched comment files were empty; comments fetched live. Window overlaps the 2026-12-25 run, so counts are not directly comparable.

## Files

- `nlp-analysis-YYYY-MM-DD.json` - Daily analysis summaries with sentiment, topics, keywords
- `nlp-analysis-history.jsonl` - One line per run (trend data)
- `latest-analysis.md` - Short summary of the most recent run
- `README.md` - This file

## Trends

Compare `avg` and `pos_pct` across rows of `nlp-analysis-history.jsonl`. Check `prs_partial_access` and `comment_source` before comparing runs, because coverage varies between runs.
