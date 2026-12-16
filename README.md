# Copilot PR NLP Analysis History

This directory contains historical NLP analysis results of Copilot-authored PRs.

## Latest Analysis: 2026-12-16

- **PRs analyzed**: 60 merged in the last 7 days
- **Messages**: 340 non-bot (248 Copilot, 92 human); 214 used for NLP
- **Average sentiment**: 0.05 (median 0.0); 34.6% positive, 56.1% neutral, 9.3% negative
- **Coverage caveat**: 29 of 69 PRs had at least one endpoint filtered by the GitHub MCP integrity policy; the no-discussion count is not reliable

## Files

- `nlp-analysis-YYYY-MM-DD.json` - Daily analysis summaries with sentiment, topics, keywords
- `nlp-analysis-history.jsonl` - One line per run (trend data)
- `README.md` - This file

## Trends

Compare `avg` and `pos_pct` across rows of `nlp-analysis-history.jsonl`. Check `prs_partial_access` before comparing runs, because coverage varies between runs.
