#!/usr/bin/env bash
# shellcheck shell=bash
#
# safe_git.sh
# Run git against repository metadata that may have been written by an agent
# without executing programs chosen by that metadata or the environment.
#
# Shell counterpart of execLocalGitSync/offlineGitOptions in
# actions/setup/js/git_helpers.cjs. Command-line -c overrides take precedence
# over repository config, so hooks, fsmonitor, credential helpers, filters,
# signing, submodule recursion and automatic maintenance stay disabled even if
# the repository config was not (or could not be) sanitized first.

SAFE_GIT_CONFIG_OVERRIDES=(
  -c core.hooksPath=/dev/null
  -c core.fsmonitor=false
  -c credential.helper=
  -c commit.gpgSign=false
  -c tag.gpgSign=false
  -c log.showSignature=false
  -c merge.verifySignatures=false
  -c submodule.recurse=false
  -c maintenance.auto=false
)

# _safe_git_offline_env <git args...>
# Runs git with inherited GIT_* variables removed (except the install-location
# variables GIT_EXEC_PATH and GIT_TEMPLATE_DIR used by relocatable git builds),
# system/global config ignored, every transport denied, and inert pager/editor.
_safe_git_offline_env() {
  local name
  local -a unset_args=()
  # env -u rather than unset: unset on a caller's temporary VAR=value binding
  # would expose an outer value instead of removing the variable.
  while IFS= read -r name; do
    case "$name" in
      GIT_EXEC_PATH | GIT_TEMPLATE_DIR) ;;
      *) unset_args+=(-u "$name") ;;
    esac
  done < <(compgen -e -X '!GIT_*')

  env ${unset_args[@]+"${unset_args[@]}"} \
    GIT_CONFIG_NOSYSTEM=1 \
    GIT_CONFIG_GLOBAL=/dev/null \
    GIT_ALLOW_PROTOCOL= \
    GIT_NO_LAZY_FETCH=1 \
    GIT_NO_REPLACE_OBJECTS=1 \
    GIT_TERMINAL_PROMPT=0 \
    GIT_PAGER=cat \
    GIT_EDITOR=: \
    git "$@"
}

# safe_local_git [-C <dir> | --git-dir=<dir> | --work-tree=<dir> | -c <k=v>]... <command> [args...]
# Runs a local-only git command in the offline environment above with the
# command-line overrides applied. Automatic gc is disabled for every command
# except an explicit `gc`.
safe_local_git() {
  local key driver drivers=$'\n'
  local -a global_args=()
  local -a extra_args=(-c gc.auto=0)

  while [ "$#" -ge 1 ]; do
    case "$1" in
      -C | -c)
        [ "$#" -ge 2 ] || break
        global_args+=("$1" "$2")
        shift 2
        ;;
      --git-dir=* | --work-tree=*)
        global_args+=("$1")
        shift
        ;;
      *) break ;;
    esac
  done

  case "${1:-}" in
    gc)
      extra_args=()
      ;;
    merge)
      if _safe_git_offline_env ${global_args[@]+"${global_args[@]}"} config --name-only --get-regexp '^merge\..*\.driver$' >/dev/null 2>&1; then
        echo "Refusing git merge: repository config defines a custom merge driver" >&2
        return 1
      fi
      ;;
  esac

  case "${1:-}" in
    add | am | apply | checkout | checkout-index | commit | diff | hash-object | merge | read-tree | reset | restore | stash | status | switch)
      # There is no wildcard override for filter drivers; disable each one
      # by name without reading its value.
      while IFS= read -r -d '' key; do
        driver="${key%.*}"
        case "$driver" in
          *=*)
            echo "Refusing git $1: filter driver name cannot be overridden safely" >&2
            return 1
            ;;
        esac
        case "$drivers" in
          *$'\n'"$driver"$'\n'*) continue ;;
        esac
        drivers+="$driver"$'\n'
        extra_args+=(-c "${driver}.clean=" -c "${driver}.smudge=" -c "${driver}.process=" -c "${driver}.required=false")
      done < <(_safe_git_offline_env ${global_args[@]+"${global_args[@]}"} config --null --name-only --get-regexp '^filter\..*\.(clean|smudge|process|required)$' 2>/dev/null || true)
      ;;
  esac

  _safe_git_offline_env ${global_args[@]+"${global_args[@]}"} --no-pager \
    "${SAFE_GIT_CONFIG_OVERRIDES[@]}" ${extra_args[@]+"${extra_args[@]}"} "$@"
}

# safe_remote_git <command> [args...]
# Runs a network git command (clone, ls-remote) with the same command-line
# overrides and HTTPS as the only transport. Runner-level config and
# environment (CA bundles, proxies, transient auth headers) are preserved.
safe_remote_git() {
  GIT_ALLOW_PROTOCOL=https GIT_TERMINAL_PROMPT=0 \
    git "${SAFE_GIT_CONFIG_OVERRIDES[@]}" -c gc.auto=0 "$@"
}
