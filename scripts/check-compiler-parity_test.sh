#!/usr/bin/env bash
set -euo pipefail

scripts=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
git init -q "$tmp/repo"
cd "$tmp/repo"
git config user.name Test
git config user.email test@example.com
mkdir -p .github/{workflows,skills,aw,shared}
touch .github/workflows/{example.lock.yml,agentic_commands.yml} .github/aw/actions-lock.json
git add .
git commit -qm baseline
export baseline
baseline=$(git rev-parse HEAD)

# The more recent schedule skipped compilation, even though its run succeeded.
export GITHUB_REPOSITORY=example/repo GITHUB_REF_NAME=main GITHUB_OUTPUT="$tmp/output"
gh() {
    [[ -n $baseline ]] || return 1
    case "$2" in
        */workflows/*) printf '{"workflow_runs":[{"id":2,"head_sha":"%s"},{"id":1,"head_sha":"%s"}]}' "$(git rev-parse HEAD)" "$baseline" ;;
        */2/jobs) echo '{"jobs":[{"steps":[{"name":"Check compiler parity","conclusion":"skipped"}]}]}' ;;
        */1/jobs) echo '{"jobs":[{"steps":[{"name":"Check compiler parity","conclusion":"success"}]}]}' ;;
        *) return 1 ;;
    esac
}
export -f gh

for file in .github/workflows/aw.json .github/skills/import.md .github/shared/editorial.md .gitattributes; do
    touch "$file"
    git add "$file"
    git commit -qm input
    echo docs >> README.md
    git add README.md
    git commit -qm unrelated
    : > "$GITHUB_OUTPUT"
    bash "$scripts/compiler-parity-changes.sh"
    test ! -s "$GITHUB_OUTPUT"
    baseline=$(git rev-parse HEAD~1)
    bash "$scripts/compiler-parity-changes.sh"
    grep -qx 'skip=true' "$GITHUB_OUTPUT"
done
baseline=
: > "$GITHUB_OUTPUT"
bash "$scripts/compiler-parity-changes.sh"
test ! -s "$GITHUB_OUTPUT"

cat > "$tmp/gh-aw" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
[[ ! -e scratch ]]
[[ ! -v DOCKER_CONTEXT && $DOCKER_HOST == unix://* && ! -e ${DOCKER_HOST#unix://} ]]
touch scratch
echo "$3" >> "${0%/*}/calls"
echo "[{\"compiled_file\":\"$PWD/example.lock.yml\"}]"
case "$mode:$3" in
    added:*) touch .github/workflows/new.lock.yml ;;
    removed:*) rm .github/workflows/agentic_commands.yml ;;
    modified:*) echo changed > .github/aw/actions-lock.json ;;
    serial:1) echo changed > .github/workflows/example.lock.yml ;;
    attributes:*) echo '*.yml text' > .gitattributes ;;
    diagnostics:1) echo 'serial-only warning' >&2 ;;
    reordered:1) printf 'first warning\nsecond warning\n' >&2 ;;
    reordered:0) printf 'second warning\nfirst warning\n' >&2 ;;
    json:1) echo ;;
    race:0) exit 66 ;;
esac
EOF
chmod +x "$tmp/gh-aw"
DOCKER_CONTEXT=host DOCKER_HOST=unix:///var/run/docker.sock \
    mode=reordered bash "$scripts/check-compiler-parity.sh" "$tmp/gh-aw"
diff -u <(printf '1\n0\n') "$tmp/calls"
for mode in added removed modified serial attributes diagnostics json race; do
    if mode="$mode" bash "$scripts/check-compiler-parity.sh" "$tmp/gh-aw"; then
        echo "Expected parity check to fail: $mode" >&2
        exit 1
    fi
done
