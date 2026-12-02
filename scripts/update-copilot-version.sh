#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

# Resolve the version/checksum pair from the reviewed release pin table, offline.
# Add new reviewed pins with update-release-pins.sh before selecting a new default.
fail() {
  echo "error: $*" >&2
  exit 1
}

[[ "$#" -eq 1 ]] || fail "Usage: $0 VERSION"
version="${1#v}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "VERSION must be a semantic release tag"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=actions/setup/sh/release_integrity.sh
source "$script_dir/../actions/setup/sh/release_integrity.sh"
digest="$(release_artifact_sha256 github/copilot-cli "$version" SHA256SUMS.txt)" ||
  fail "add an independently authenticated pin with scripts/update-release-pins.sh before changing the default"

target="$script_dir/../pkg/constants/version_constants.go"
[[ -f "$target" && ! -L "$target" ]] || fail "version_constants.go must be a regular, non-symlink file"
compat_file="$script_dir/../.github/aw/compat.json"
install_script="$script_dir/../actions/setup/sh/install_copilot_cli.sh"
for file in "$compat_file" "$install_script"; do
  [[ -f "$file" && ! -L "$file" ]] || fail "$file must be a regular, non-symlink file"
done

work="$script_dir/../.copilot-version-update-$$-$RANDOM"
(umask 077; mkdir "$work") || fail "cannot create private update directory"
if ! cp -p "$target" "$work/constants" ||
  ! cp -p "$compat_file" "$work/compat" ||
  ! cp -p "$install_script" "$work/install-script"; then
  rm -rf "$work"
  fail "could not snapshot Copilot update targets"
fi

transaction_complete=0
rollback() {
  status=$?
  trap - EXIT
  rollback_failed=0
  if [[ "$transaction_complete" != 1 ]]; then
    for pair in \
      "$work/constants:$target" \
      "$work/compat:$compat_file" \
      "$work/install-script:$install_script"; do
      backup="${pair%%:*}"
      destination="${pair#*:}"
      restore="$destination.rollback-$$"
      if ! cp -p "$backup" "$restore" || ! mv -f "$restore" "$destination"; then
        echo "error: could not restore $destination after update failure" >&2
        rollback_failed=1
      fi
    done
  fi
  rm -rf "$work"
  if [[ "$rollback_failed" == 1 ]]; then
    exit 1
  fi
  exit "$status"
}
trap rollback EXIT
trap 'exit 1' INT TERM

cp -p "$work/constants" "$work/updated"
awk -v version="$version" -v digest="$digest" '
  /^const DefaultCopilotVersion Version = / {
    versions++
    print "const DefaultCopilotVersion Version = \"" version "\""
    next
  }
  /^const DefaultCopilotChecksumsSHA256 = / {
    digests++
    print "const DefaultCopilotChecksumsSHA256 = \"" digest "\""
    next
  }
  { print }
  END {
    if (versions != 1 || digests != 1) {
      print "error: expected exactly one Copilot default version and checksum constant" > "/dev/stderr"
      exit 1
    }
  }
' "$work/constants" > "$work/updated" || fail "constant resolution failed; no changes made"
cmp -s "$target" "$work/constants" || fail "version_constants.go changed during update; retry after review"
cmp -s "$compat_file" "$work/compat" || fail "compat.json changed during update; retry after review"
cmp -s "$install_script" "$work/install-script" || fail "install_copilot_cli.sh changed during update; retry after review"
if cmp -s "$work/constants" "$work/updated"; then
  echo "Default Copilot version and checksum are already in sync."
else
  mv "$work/updated" "$target"
  echo "Updated default Copilot CLI to $version with reviewed SHA256SUMS.txt pin $digest; review the diff before committing."
fi

bash "$script_dir/sync-compat.sh"
transaction_complete=1
