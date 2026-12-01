#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

# Symlink-safe copy for host steps that touch agent-writable directories.
#
# Usage:
#   safe_copy.sh file [--no-clobber] SOURCE DESTINATION
#   safe_copy.sh tree [--no-clobber] [--exclude RELATIVE_PATH]... SOURCE_DIR DESTINATION_DIR
#
# Exits 0 when the copy succeeded or there was nothing safe to copy, and 1
# when a destination was refused. See safe_copy_lib.sh for the rules.

SCRIPT_DIR="$(cd -P -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=actions/setup/sh/safe_copy_lib.sh
. "$SCRIPT_DIR/safe_copy_lib.sh"

usage() {
  echo "Usage: safe_copy.sh file|tree [--no-clobber] [--exclude RELATIVE_PATH]... SOURCE DESTINATION" >&2
  exit 2
}

[ "$#" -ge 1 ] || usage
mode="$1"
shift
no_clobber=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --no-clobber)
      no_clobber=1
      shift
      ;;
    --exclude)
      [ "$#" -ge 2 ] && [ "$mode" = "tree" ] || usage
      SAFE_COPY_EXCLUDES+=("$2")
      shift 2
      ;;
    *) break ;;
  esac
done
[ "$#" -eq 2 ] || usage

case "$mode" in
  file) safe_copy_file "$1" "$2" "$no_clobber" ;;
  tree) safe_copy_tree "$1" "$2" "$no_clobber" ;;
  *) usage ;;
esac
