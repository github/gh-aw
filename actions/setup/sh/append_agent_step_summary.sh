#!/usr/bin/env bash
set +o histexpand

# Append the agent's step summary to the real $GITHUB_STEP_SUMMARY.
# The compiler requires successful built-in and custom redaction first.
SCRIPT_DIR="$(cd "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit 1
SUMMARY_SCRIPT="${SCRIPT_DIR}/append_agent_step_summary.cjs"
if [ -L "$(dirname -- "$SCRIPT_DIR")" ] || [ -L "${SCRIPT_DIR}" ] || [ -L "$SUMMARY_SCRIPT" ] || [ ! -f "$SUMMARY_SCRIPT" ]; then
  echo "::error::Refusing to execute an invalid or symlinked agent summary script" >&2
  exit 1
fi
if [[ "${RUNNER_OS:-}" == Windows && -z "${GH_AW_TMP_DIR:-}" ]]; then
  # WSL's /tmp/gh-aw alias is a symlink, which the guarded reader rejects.
  export GH_AW_TMP_DIR="${RUNNER_TEMP:?}/gh-aw"
fi
exec node "$SUMMARY_SCRIPT"
