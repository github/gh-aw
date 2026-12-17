#!/usr/bin/env bash
set +o histexpand

set -euo pipefail

# Pass --no-activation when the workflow has no activation job: no prompt is staged,
# and the agent's copy is never used as a substitute.
ACTIVATION_DIR="${1:?Expected an isolated activation artifact directory or --no-activation}"
NO_ACTIVATION=false
if [ "${ACTIVATION_DIR}" = "--no-activation" ]; then
  NO_ACTIVATION=true
fi
SOURCE_DIR="${2:-/tmp/gh-aw}"
DETECTION_DIR="${3:-${SOURCE_DIR}/threat-detection}"
PROMPT_SOURCE_DIR="${ACTIVATION_DIR}/aw-prompts"
PROMPT_DETECTION_DIR="${DETECTION_DIR}/aw-prompts"
INPUT_DIR="${SOURCE_DIR}/threat-detection-inputs"

copy_optional_file() {
  local source_file="$1"
  local destination_file="$2"

  if [ -f "${source_file}" ] && [ ! -L "${source_file}" ]; then
    cp "${source_file}" "${destination_file}"
  fi
}

copy_detection_input() {
  local source_file="$1"
  local destination_file="$2"

  if [ -f "${source_file}" ] && [ ! -L "${source_file}" ]; then
    mkdir -p "$(dirname "${destination_file}")"
    cp "${source_file}" "${destination_file}"
  fi
}

if [ "${NO_ACTIVATION}" = false ] && [[ -L "${PROMPT_SOURCE_DIR}" || ! -f "${PROMPT_SOURCE_DIR}/prompt.txt" ||
      -L "${PROMPT_SOURCE_DIR}/prompt.txt" || ! -s "${PROMPT_SOURCE_DIR}/prompt.txt" ]]; then
  echo "::error::ERR_VALIDATION: Missing or invalid workflow prompt in the activation artifact."
  exit 1
fi

mkdir -p "${PROMPT_DETECTION_DIR}"

rm -f "${DETECTION_DIR}/aw_info.json"
for prompt_file in prompt.txt prompt-template.txt prompt-import-tree.json; do
  rm -f "${PROMPT_DETECTION_DIR}/${prompt_file}"
  if [ "${NO_ACTIVATION}" = false ]; then
    copy_optional_file "${PROMPT_SOURCE_DIR}/${prompt_file}" "${PROMPT_DETECTION_DIR}/${prompt_file}"
  fi
done
if [ "${NO_ACTIVATION}" = false ]; then
  copy_optional_file "${ACTIVATION_DIR}/aw_info.json" "${DETECTION_DIR}/aw_info.json"
fi
copy_optional_file "${SOURCE_DIR}/agent_output.json" "${DETECTION_DIR}/agent_output.json"

if [ -d "${SOURCE_DIR}/comment-memory" ] && [ ! -L "${SOURCE_DIR}/comment-memory" ]; then
  mkdir -p "${DETECTION_DIR}/comment-memory"
  for memory_file in "${SOURCE_DIR}"/comment-memory/*.md; do
    if [ -f "${memory_file}" ] && [ ! -L "${memory_file}" ]; then
      cp "${memory_file}" "${DETECTION_DIR}/comment-memory/"
    fi
  done
fi

for artifact_pattern in aw-*.patch aw-*.bundle; do
  for artifact_file in "${SOURCE_DIR}"/${artifact_pattern}; do
    if [ -f "${artifact_file}" ] && [ ! -L "${artifact_file}" ]; then
      cp "${artifact_file}" "${DETECTION_DIR}/"
    fi
  done
done
if [ -d "${SOURCE_DIR}/claims" ] && [ ! -L "${SOURCE_DIR}/claims" ]; then
  for claim_dir in "${SOURCE_DIR}"/claims/*; do
    claim="$(basename "${claim_dir}")"
    if [[ ! "${claim}" =~ ^[a-f0-9]{64}$ || ! -d "${claim_dir}" || -L "${claim_dir}" ]]; then
      continue
    fi
    for artifact_file in "${claim_dir}"/aw-*.patch "${claim_dir}"/aw-*.bundle; do
      if [ -f "${artifact_file}" ] && [ ! -L "${artifact_file}" ]; then
        copy_detection_input "${artifact_file}" "${DETECTION_DIR}/claims/${claim}/$(basename "${artifact_file}")"
      fi
    done
  done
fi

rm -rf "${INPUT_DIR}"
mkdir -p "${INPUT_DIR}"

for prompt_file in prompt.txt prompt-template.txt prompt-import-tree.json; do
  copy_detection_input "${PROMPT_DETECTION_DIR}/${prompt_file}" "${INPUT_DIR}/aw-prompts/${prompt_file}"
done
copy_detection_input "${DETECTION_DIR}/aw_info.json" "${INPUT_DIR}/aw_info.json"
copy_detection_input "${DETECTION_DIR}/agent_output.json" "${INPUT_DIR}/agent_output.json"

if [ -d "${DETECTION_DIR}/comment-memory" ] && [ ! -L "${DETECTION_DIR}/comment-memory" ]; then
  for memory_file in "${DETECTION_DIR}"/comment-memory/*.md; do
    if [ -f "${memory_file}" ] && [ ! -L "${memory_file}" ]; then
      copy_detection_input "${memory_file}" "${INPUT_DIR}/comment-memory/$(basename "${memory_file}")"
    fi
  done
fi

for artifact_pattern in aw-*.patch aw-*.bundle; do
  for artifact_file in "${DETECTION_DIR}"/${artifact_pattern}; do
    if [ -f "${artifact_file}" ] && [ ! -L "${artifact_file}" ]; then
      copy_detection_input "${artifact_file}" "${INPUT_DIR}/$(basename "${artifact_file}")"
    fi
  done
done
if [ -d "${DETECTION_DIR}/claims" ] && [ ! -L "${DETECTION_DIR}/claims" ]; then
  for claim_dir in "${DETECTION_DIR}"/claims/*; do
    claim="$(basename "${claim_dir}")"
    if [[ ! "${claim}" =~ ^[a-f0-9]{64}$ || ! -d "${claim_dir}" || -L "${claim_dir}" ]]; then
      continue
    fi
    for artifact_file in "${claim_dir}"/aw-*.patch "${claim_dir}"/aw-*.bundle; do
      copy_detection_input "${artifact_file}" "${INPUT_DIR}/claims/${claim}/$(basename "${artifact_file}")"
    done
  done
fi

echo "Prepared threat detection files:"
ls -la "${DETECTION_DIR}"
