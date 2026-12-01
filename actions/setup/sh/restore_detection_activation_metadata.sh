#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

ACTIVATION_DIR="${1:?Expected an isolated activation artifact directory}"
SOURCE_DIR="${2:?Expected the agent artifact directory}"

mkdir -p "${SOURCE_DIR}"
for metadata_file in aw_info.json models.json; do
  source_file="${ACTIVATION_DIR}/${metadata_file}"
  rm -rf "${SOURCE_DIR:?}/${metadata_file}"
  if [[ -f "${source_file}" && ! -L "${source_file}" ]]; then
    cp "${source_file}" "${SOURCE_DIR}/${metadata_file}"
  fi
done
