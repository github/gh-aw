#!/usr/bin/env bash
# shellcheck shell=bash
#
# safe_git.sh
# Run git against repository metadata that may have been written by an agent
# without executing programs chosen by that metadata or the environment.
#
# Shell counterpart of execLocalGitSync/offlineGitOptions in
# actions/setup/js/git_helpers.cjs. Command-line -c overrides take precedence
# over repository config, so hooks, fsmonitor, credential helpers, askpass,
# filters, signing, submodule recursion and automatic maintenance stay disabled even if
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
  -c core.askPass=
)

# _safe_git_prepare_env [<GIT_* name to keep>...]
# Fills _SAFE_GIT_ENV_UNSET with `env -u` arguments that remove every inherited
# GIT_* variable except the named ones, and _SAFE_GIT_ENV_SET with the locked
# install-location variables. GIT_EXEC_PATH and GIT_TEMPLATE_DIR are kept only
# when they point into the installation of the git found on PATH (as
# relocatable builds require), so they cannot redirect git to other helper
# programs or templates.
_safe_git_prepare_env() {
  local name keep git_bin prefix="" expected value
  _SAFE_GIT_ENV_UNSET=()
  _SAFE_GIT_ENV_SET=()

  git_bin="$(command -v git 2>/dev/null)" || git_bin=""
  case "$git_bin" in
    /*/git) prefix="$(cd "${git_bin%/*}/.." 2>/dev/null && pwd -P)" || prefix="" ;;
  esac

  while IFS= read -r name; do
    for keep in "$@"; do
      [ "$name" = "$keep" ] && continue 2
    done
    case "$name" in
      GIT_EXEC_PATH | GIT_TEMPLATE_DIR)
        if [ "$name" = GIT_EXEC_PATH ]; then
          expected="$prefix/libexec/git-core"
          value="$GIT_EXEC_PATH"
        else
          expected="$prefix/share/git-core/templates"
          value="$GIT_TEMPLATE_DIR"
        fi
        value="$(cd "$value" 2>/dev/null && pwd -P)" || value=""
        if [ -n "$prefix" ] && [ "$value" = "$expected" ]; then
          _SAFE_GIT_ENV_SET+=("$name=$value")
        fi
        ;;
    esac
    # env -u rather than unset: unset on a caller's temporary VAR=value
    # binding would expose an outer value instead of removing the variable.
    _SAFE_GIT_ENV_UNSET+=(-u "$name")
  done < <(compgen -e -X '!GIT_*')
}

# _safe_git_offline_env <git args...>
# Runs git with inherited GIT_* variables removed (install-location variables
# are locked as above), system/global config ignored, every transport denied,
# and inert pager/editor.
_safe_git_offline_env() {
  _safe_git_prepare_env
  env ${_SAFE_GIT_ENV_UNSET[@]+"${_SAFE_GIT_ENV_UNSET[@]}"} \
    ${_SAFE_GIT_ENV_SET[@]+"${_SAFE_GIT_ENV_SET[@]}"} \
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
# Runs a network git command (clone, ls-remote) against the https:// URL in the
# shell variable SAFE_GIT_REMOTE_URL with the same command-line overrides and
# HTTPS as the only transport. Inherited GIT_* variables are removed except the
# TLS trust anchors GIT_SSL_CAINFO and GIT_SSL_CAPATH, and system and global
# config are ignored entirely: those files are writable state outside the
# workflow's control, so no proxy, TLS trust, client certificate, URL rewrite,
# alias or filter setting from them reaches the authenticated request. Runners
# that need a custom CA or proxy must provide it through the step environment
# (GIT_SSL_CAINFO/GIT_SSL_CAPATH, https_proxy/HTTPS_PROXY/ALL_PROXY/no_proxy).
# clone always runs with --no-checkout; check out afterwards with safe_local_git.
# The optional HTTP auth header is read from the shell variable
# SAFE_GIT_REMOTE_AUTH_HEADER, scoped to SAFE_GIT_REMOTE_URL, and reaches git
# through the environment only, so it never appears in a process argument list.
safe_remote_git() {
  local url="${SAFE_GIT_REMOTE_URL:-}"
  local -a git_command=("$1")
  shift
  case "$url" in
    https://?*) ;;
    *)
      echo "safe_remote_git: SAFE_GIT_REMOTE_URL must be an https:// URL" >&2
      return 1
      ;;
  esac
  [ "${git_command[0]}" = clone ] && git_command+=(--no-checkout)

  (
    local -a keep=(GIT_SSL_CAINFO GIT_SSL_CAPATH)
    if [ -n "${SAFE_GIT_REMOTE_AUTH_HEADER:-}" ]; then
      export GIT_CONFIG_COUNT=1
      export GIT_CONFIG_KEY_0="http.${url}.extraheader"
      export GIT_CONFIG_VALUE_0="$SAFE_GIT_REMOTE_AUTH_HEADER"
      keep+=(GIT_CONFIG_COUNT GIT_CONFIG_KEY_0 GIT_CONFIG_VALUE_0)
    fi

    _safe_git_prepare_env "${keep[@]}"
    env ${_SAFE_GIT_ENV_UNSET[@]+"${_SAFE_GIT_ENV_UNSET[@]}"} \
      -u SAFE_GIT_REMOTE_AUTH_HEADER \
      ${_SAFE_GIT_ENV_SET[@]+"${_SAFE_GIT_ENV_SET[@]}"} \
      GIT_CONFIG_NOSYSTEM=1 \
      GIT_CONFIG_GLOBAL=/dev/null \
      GIT_ALLOW_PROTOCOL=https \
      GIT_TERMINAL_PROMPT=0 \
      git "${SAFE_GIT_CONFIG_OVERRIDES[@]}" -c gc.auto=0 "${git_command[@]}" "$@"
  )
}
