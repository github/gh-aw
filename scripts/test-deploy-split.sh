#!/usr/bin/env bash
set -euo pipefail

# Use the local build under test. The published fixture contains both the
# daily health prompt and its compile --split lock, not a consumer workflow.
ref=20eccc921ae5c0b58b5fb8cebec637edfedd29f5
./gh-aw deploy --split "github/gh-aw/.github/workflows/daily-agentic-health.md@$ref" \
  --repo githubnext/gh-aw-test --split-events schedule
