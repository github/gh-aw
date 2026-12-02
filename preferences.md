# Preferences

## Agentic engine

The daily SSDF gap-filling workflow uses `pi` with GitHub Copilot inference and
`model: router`, as explicitly requested for this workflow. This is a task
override, not a repository-wide engine preference.

Configuration: `.github/workflows/daily-ssdf-gap-filler.md`. Authentication uses
`permissions.copilot-requests: write` with the Actions token; no inference PAT is
required. Compilation does not verify live inference access. No plugins or
engine-specific skills are required.
