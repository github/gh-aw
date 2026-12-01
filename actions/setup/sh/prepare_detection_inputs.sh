#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ACTIVATION_DIR="${1:?Expected an isolated activation artifact directory or --no-activation}"
SOURCE_DIR="${2:?Expected the agent artifact directory}"
shift 2
INPUT_DIR="${SOURCE_DIR}/threat-detection-inputs"
STAGED_PROMPT="${INPUT_DIR}/aw-prompts/prompt.txt"

if [[ "${ACTIVATION_DIR}" != --no-activation && "${ACTIVATION_DOWNLOAD_OUTCOME:-}" != success ]]; then
  echo '::error::Threat detection cannot proceed without the activation artifact.'
  exit 1
fi

rm -rf "${INPUT_DIR}"
bash "${SCRIPT_DIR}/prepare_threat_detection_files.sh" "${ACTIVATION_DIR}" "${SOURCE_DIR}"

# Keep this contract in a new entry point: older pinned setup actions must fail
# rather than silently accepting a preparer that does not isolate trusted inputs.
if [[ "${ACTIVATION_DIR}" == --no-activation ]]; then
  if [[ -e "${STAGED_PROMPT}" || -L "${STAGED_PROMPT}" || ! -d "${INPUT_DIR}" ]]; then
    echo '::error::Threat detection inputs were not staged correctly without an activation job. The setup action revision is incompatible with this compiled workflow.'
    exit 1
  fi
elif [[ -L "${STAGED_PROMPT}" || ! -f "${STAGED_PROMPT}" || ! -s "${STAGED_PROMPT}" ]] ||
     ! cmp -s "${ACTIVATION_DIR}/aw-prompts/prompt.txt" "${STAGED_PROMPT}"; then
  echo '::error::Threat detection inputs were not staged from the activation artifact. The setup action revision is incompatible with this compiled workflow.'
  exit 1
fi

# Deferred job outputs are untrusted evidence; stage only compiler-selected names.
if [[ "$#" -gt 0 ]]; then
  mkdir -p "${INPUT_DIR}/deferred-prompt-values"
  for env_name in "$@"; do
    if [[ ! "${env_name}" =~ ^GH_AW_DEFERRED_[a-zA-Z0-9_]+$ ]]; then
      echo '::error::Invalid deferred prompt environment variable name.'
      exit 1
    fi
    printf '%s' "${!env_name-}" >"${INPUT_DIR}/deferred-prompt-values/${env_name}"
  done
fi
