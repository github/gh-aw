#!/usr/bin/env bash
set +o histexpand
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
work=".copilot-version-test-$$-$RANDOM"
(umask 077; mkdir "$work")
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/scripts" "$work/actions/setup/sh" "$work/pkg/constants" "$work/.github/aw"
cp scripts/update-copilot-version.sh "$work/scripts/"
cp scripts/sync-compat.sh "$work/scripts/"
cp actions/setup/sh/release_integrity.sh "$work/actions/setup/sh/"
cp actions/setup/sh/install_copilot_cli.sh "$work/actions/setup/sh/"
cp .github/aw/compat.json "$work/.github/aw/"
cp pkg/constants/version_constants.go "$work/baseline"
cp .github/aw/compat.json "$work/compat-baseline"
cp actions/setup/sh/install_copilot_cli.sh "$work/install-baseline"
target="$work/pkg/constants/version_constants.go"
updater="$work/scripts/update-copilot-version.sh"
cp "$work/baseline" "$target"

reject() {
  cp "$target" "$work/before"
  if bash "$updater" "$@" > "$work/output" 2>&1; then
    echo "FAIL: invalid default update unexpectedly succeeded: $*" >&2
    exit 1
  fi
  cmp "$target" "$work/before"
}

reject
reject 1.0.98 extra
reject latest
reject '1.0.98;echo bad'
reject 9.9.9
grep -q 'independently authenticated pin' "$work/output"
bash "$updater" v1.0.98
grep -qx 'const DefaultCopilotVersion Version = "1.0.98"' "$target"
grep -qx 'const DefaultCopilotChecksumsSHA256 = "372f0c8d3d50076455cd19ef080dc59dc2a32401d8b2d4f77ce190c8ab13bc59"' "$target"
cp "$target" "$work/before"
bash "$updater" 1.0.98
cmp "$target" "$work/before"

bash "$updater" 1.0.103
grep -qx 'const DefaultCopilotVersion Version = "1.0.103"' "$target"
grep -qx 'const DefaultCopilotChecksumsSHA256 = "26cd3e4b32cde498e4961fb4d48e7b85d7859fc69af1a645a19201fdd577bdb2"' "$target"
cp "$target" "$work/before"
bash "$updater" v1.0.103
cmp "$target" "$work/before"
cp "$work/baseline" "$target"
cp "$work/compat-baseline" "$work/.github/aw/compat.json"
cp "$work/install-baseline" "$work/actions/setup/sh/install_copilot_cli.sh"
bash "$work/scripts/sync-compat.sh" --check
sed 's/^const DefaultCopilotVersion Version = "1.0.115"/const DefaultCopilotVersion Version = "1.0.98"/' "$target" > "$work/updated"
mv "$work/updated" "$target"
cp "$work/.github/aw/compat.json" "$work/compat-before"
if bash "$work/scripts/sync-compat.sh" > "$work/output" 2>&1; then
  echo "FAIL: sync-compat accepted a mismatched version and checksum" >&2
  exit 1
fi
grep -q 'version and checksum do not match' "$work/output"
cmp "$work/.github/aw/compat.json" "$work/compat-before"
cp "$work/baseline" "$target"
sed 's/^const DefaultCopilotChecksumsSHA256 = .*/const DefaultCopilotChecksumsSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"/' "$target" > "$work/updated"
mv "$work/updated" "$target"
if bash "$work/scripts/sync-compat.sh" > "$work/output" 2>&1; then
  echo "FAIL: sync-compat accepted a mismatched checksum" >&2
  exit 1
fi
bash "$updater" 1.0.115
bash "$work/scripts/sync-compat.sh" --check

# Fail the install-script replacement after compat.json has been updated.
mkdir "$work/failing-bin"
real_mv="$(command -v mv)"
cat > "$work/failing-bin/mv" <<EOF
#!/usr/bin/env bash
for destination do :; done
case "\$destination" in
  */actions/setup/sh/install_copilot_cli.sh)
    if [[ ! -e "$work/fail-once" ]]; then
      touch "$work/fail-once"
      exit 1
    fi
    ;;
esac
exec "$real_mv" "\$@"
EOF
chmod +x "$work/failing-bin/mv"
cp "$target" "$work/constants-before-failure"
cp "$work/.github/aw/compat.json" "$work/compat-before-failure"
cp "$work/actions/setup/sh/install_copilot_cli.sh" "$work/install-before-failure"
if PATH="$work/failing-bin:$PATH" bash "$updater" 1.0.98 > "$work/output" 2>&1; then
  echo "FAIL: update unexpectedly succeeded after install-script replacement failed" >&2
  exit 1
fi
cmp "$target" "$work/constants-before-failure"
cmp "$work/.github/aw/compat.json" "$work/compat-before-failure"
cmp "$work/actions/setup/sh/install_copilot_cli.sh" "$work/install-before-failure"

for constant in DefaultCopilotVersion DefaultCopilotChecksumsSHA256; do
  sed "/^const $constant /d" "$work/baseline" > "$target"
  reject 1.0.98
  cp "$work/baseline" "$target"
  grep "^const $constant " "$work/baseline" >> "$target"
  reject 1.0.98
done
cp "$work/baseline" "$target"
sed 's/372f0c8d3d50076455cd19ef080dc59dc2a32401d8b2d4f77ce190c8ab13bc59/invalid/' \
  actions/setup/sh/release_integrity.sh > "$work/actions/setup/sh/release_integrity.sh"
reject 1.0.98
echo "PASS: default Copilot version and checksum resolve together and fail closed"
