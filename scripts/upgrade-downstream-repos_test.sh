#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work_dir="$(mktemp -d "${TMPDIR:-/tmp}/upgrade-downstream-test.XXXXXX")"
trap 'rm -rf "$work_dir"' EXIT
mkdir -p "$work_dir/bin"

cat > "$work_dir/bin/gh" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' '[[{"draft":false,"prerelease":true,"published_at":"2026-01-01T00:00:00Z","tag_name":"v1.2.3"}]]'
EOF

cat > "$work_dir/bin/bash" <<'EOF'
#!/bin/bash
if [[ "${1:-}" == "./install-gh-aw.sh" ]]; then
  [[ "${2:-}" == "v1.2.3" && -z "${GH_TOKEN:-}" ]]
  mkdir -p "$HOME/.local/share/gh/extensions/gh-aw"
  cat > "$HOME/.local/share/gh/extensions/gh-aw/gh-aw" <<'BINARY'
#!/bin/bash
printf '%s\n' "$*" >> "$TEST_LOG"
[[ "$*" != *"--repo githubnext/${FAIL_REPO:-no-failure} "* ]]
BINARY
  chmod +x "$HOME/.local/share/gh/extensions/gh-aw/gh-aw"
else
  exec /bin/bash "$@"
fi
EOF
chmod +x "$work_dir/bin/gh" "$work_dir/bin/bash"

export PATH="$work_dir/bin:$PATH" GH_TOKEN=test-token TEST_LOG="$work_dir/calls"
cd "$root"

make -s upgrade-downstream-repos
printf '%s\n' \
  'upgrade --repo githubnext/gh-aw-test --skip-extension-upgrade --yes --create-pull-request --auto-merge' \
  'upgrade --repo githubnext/gh-aw-security --skip-extension-upgrade --yes --create-pull-request --auto-merge' \
  'upgrade --repo githubnext/gh-aw-wizard --skip-extension-upgrade --yes --create-pull-request --auto-merge' \
  'upgrade --repo githubnext/gh-aw-workshop --skip-extension-upgrade --yes --create-pull-request --auto-merge' \
  'upgrade --repo githubnext/repotown --skip-extension-upgrade --yes --create-pull-request --auto-merge' > "$work_dir/expected"
diff -u "$work_dir/expected" "$TEST_LOG"

: > "$TEST_LOG"
export FAIL_REPO=gh-aw-wizard
if make -s upgrade-downstream-repos > "$work_dir/output" 2>&1; then
  echo "Expected the rollout to fail" >&2
  exit 1
fi
head -n 3 "$work_dir/expected" > "$work_dir/expected-failure"
diff -u "$work_dir/expected-failure" "$TEST_LOG"
grep -Fq 'Upgrade failed for: githubnext/gh-aw-wizard' "$work_dir/output"
