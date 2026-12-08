# shellcheck shell=bash
# Resolve the pinned helper for local runs or use the skill already restored by gh-aw.
_cracktro_skill="$(node "$(dirname "${BASH_SOURCE[0]}")/../../../../.github/scripts/prepare_cracktro.mjs" --refresh-skill)" || return
# shellcheck disable=SC1091
. "$_cracktro_skill/refresh/repo.sh"
unset _cracktro_skill
