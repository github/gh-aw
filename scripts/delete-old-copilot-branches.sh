#!/bin/bash
set -euo pipefail

exec node "$(dirname "$0")/delete-old-copilot-branches.cjs" "$@"
