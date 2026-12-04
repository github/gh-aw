# shellcheck shell=bash
# Sourced by cracktro refresh scripts: sets REPO (owner/name) from context, never a hard-coded slug:
# $REPO, $GH_REPO ([HOST/]OWNER/REPO), $GITHUB_REPOSITORY, `gh repo view` in the current checkout (else
# beside this file), then the `origin` remote URL. Node scripts use the twin repo.mjs. Usage: . "$(dirname "${BASH_SOURCE[0]}")/repo.sh"
cracktro_repo() {
  local dir d r
  dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
  for r in "${REPO:-}" "${GH_REPO:-}" "${GITHUB_REPOSITORY:-}"; do
    r=$(printf '%s' "$r" | sed -E 's#^[^/]+/([^/]+/[^/]+)$#\1#')
    if [[ $r =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then printf '%s\n' "$r"; return; fi
  done
  for d in "$PWD" "$dir"; do
    r=$(cd "$d" && gh repo view --json nameWithOwner --jq .nameWithOwner 2>/dev/null || true)
    if [[ $r =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then printf '%s\n' "$r"; return; fi
    r=$(git -C "$d" remote get-url origin 2>/dev/null |
      sed -nE 's#^([a-z+]+://([^@/]+@)?[^/]+/|[^@:/]+@[^:]+:)(.+)$#\3#p' | sed -E 's#\.git/?$##; s#/$##')
    if [[ $r =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then printf '%s\n' "$r"; return; fi
  done
  echo "cracktro: cannot resolve the repository; set REPO=owner/name or run inside a GitHub checkout" >&2
  return 1
}
REPO=$(cracktro_repo) || exit 1
export REPO
