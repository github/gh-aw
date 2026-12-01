# shellcheck shell=bash
#
# Symlink-safe copy helpers for host steps that read from, or write into,
# directories a sandboxed agent can modify (for example /tmp/gh-aw and $HOME).
#
# Host steps run with write access to trusted files such as
# ${RUNNER_TEMP}/gh-aw/actions/*.cjs, which later steps load with secrets in
# their environment. A plain cp follows a symlink planted at the destination
# (or at any destination parent) and overwrites whatever it points to, so these
# helpers never follow symlinks below a trusted root:
#
#   * /tmp, $RUNNER_TEMP, $HOME and $TMPDIR are trusted roots: the agent cannot
#     replace those entries, so they are resolved (macOS /tmp -> /private/tmp).
#   * Every component below the root must be a real directory, and missing
#     directories are created one component at a time with plain mkdir.
#   * Sources must be regular files; symlinked sources are skipped.
#   * Destinations must be absent or regular files. Data is written to a new
#     staging file created with O_EXCL and then renamed over the destination.

safe_copy_trusted_roots() {
  printf '%s\n' /tmp "${RUNNER_TEMP:-}" "${HOME:-}" "${TMPDIR:-}"
}

# Sets SAFE_COPY_BASE to the resolved trusted root of an absolute path and
# SAFE_COPY_REST to the remainder that must be checked component by component.
safe_copy_split() {
  local path="$1" root best=""

  case "$path" in
    /*) ;;
    *)
      echo "::error::Refusing to use a relative path: $path"
      return 1
      ;;
  esac
  while IFS= read -r root; do
    root="${root%/}"
    case "$root" in
      /*) ;;
      *) continue ;;
    esac
    case "$path/" in
      "$root"/*)
        if [ "${#root}" -gt "${#best}" ]; then
          best="$root"
        fi
        ;;
    esac
  done < <(safe_copy_trusted_roots)

  if [ -z "$best" ]; then
    SAFE_COPY_BASE=""
    SAFE_COPY_REST="${path#/}"
    return 0
  fi
  if ! SAFE_COPY_BASE="$(cd -P -- "$best" 2>/dev/null && pwd -P)"; then
    echo "::error::Trusted root is not a directory: $best"
    return 1
  fi
  SAFE_COPY_BASE="${SAFE_COPY_BASE%/}"
  SAFE_COPY_REST="${path#"$best"}"
  SAFE_COPY_REST="${SAFE_COPY_REST#/}"
}

# Splits SAFE_COPY_REST into SAFE_COPY_COMPONENTS, rejecting '..' components.
safe_copy_components() {
  local component
  SAFE_COPY_COMPONENTS=()
  if [ -z "$SAFE_COPY_REST" ]; then
    return 0
  fi
  local -a parts=()
  IFS='/' read -r -d '' -a parts < <(printf '%s\0' "$SAFE_COPY_REST") || true
  for component in ${parts[@]+"${parts[@]}"}; do
    case "$component" in
      "" | .) continue ;;
      ..) return 1 ;;
    esac
    SAFE_COPY_COMPONENTS+=("$component")
  done
}

# Succeeds when no component of PATH below its trusted root (including the
# leaf) is a symlink.
safe_copy_has_no_symlinks() {
  local path="$1" current component
  safe_copy_split "$path" || return 1
  safe_copy_components || return 1
  current="$SAFE_COPY_BASE"
  for component in ${SAFE_COPY_COMPONENTS[@]+"${SAFE_COPY_COMPONENTS[@]}"}; do
    current="$current/$component"
    if [ -L "$current" ]; then
      return 1
    fi
  done
}

# Creates DIRECTORY one component at a time, failing closed on any symlinked
# or non-directory component.
safe_copy_ensure_directory() {
  local path="$1" current component
  safe_copy_split "$path" || return 1
  if ! safe_copy_components; then
    echo "::error::Refusing to use a path with a parent directory component: $path"
    return 1
  fi
  current="$SAFE_COPY_BASE"
  for component in ${SAFE_COPY_COMPONENTS[@]+"${SAFE_COPY_COMPONENTS[@]}"}; do
    current="$current/$component"
    if [ ! -e "$current" ] && [ ! -L "$current" ]; then
      mkdir -- "$current" 2>/dev/null || true
    fi
    if [ -L "$current" ]; then
      echo "::error::Refusing to use a path with a symlinked component: $current"
      return 1
    fi
    if [ ! -d "$current" ]; then
      echo "::error::Path component is not a directory: $current"
      return 1
    fi
  done
}

# Prints the path of a new, empty staging file created exclusively in DIRECTORY.
safe_copy_create_staging() {
  local directory="$1" candidate attempt
  for attempt in 1 2 3 4 5 6 7 8 9 10; do
    candidate="$directory/.gh-aw-copy.$$.$attempt.$RANDOM$RANDOM"
    if (set -C && : >"$candidate") 2>/dev/null; then
      printf '%s\n' "$candidate"
      return 0
    fi
  done
  echo "::error::Failed to create a staging file in $directory" >&2
  return 1
}

# Copies one regular file. A missing or unsafe source is skipped (status 0).
# An unsafe destination is refused (status 1). With NO_CLOBBER set, any
# existing destination entry is left untouched.
safe_copy_file() {
  local source="$1" destination="$2" no_clobber="${3:-}" directory name staging

  if [ ! -e "$source" ] && [ ! -L "$source" ]; then
    return 0
  fi
  if ! safe_copy_has_no_symlinks "$source" || [ ! -f "$source" ]; then
    echo "::warning::Skipping symlinked or non-regular source file: $source"
    return 0
  fi

  directory="${destination%/*}"
  name="${destination##*/}"
  case "$name" in
    "" | . | ..)
      echo "::error::Refusing to copy to an invalid destination: $destination"
      return 1
      ;;
  esac
  if [ -z "$directory" ]; then
    directory="/"
  fi
  safe_copy_ensure_directory "$directory" || return 1

  if [ -n "$no_clobber" ] && { [ -e "$destination" ] || [ -L "$destination" ]; }; then
    return 0
  fi
  if [ -L "$destination" ] || { [ -e "$destination" ] && [ ! -f "$destination" ]; }; then
    echo "::error::Refusing to replace a symlinked or non-regular destination: $destination"
    return 1
  fi

  staging="$(safe_copy_create_staging "$directory")" || return 1
  if ! cat -- "$source" >>"$staging"; then
    rm -f -- "$staging"
    echo "::error::Failed to copy $source"
    return 1
  fi
  if [ -L "$destination" ] || { [ -e "$destination" ] && [ ! -f "$destination" ]; }; then
    rm -f -- "$staging"
    echo "::error::Refusing to replace a symlinked or non-regular destination: $destination"
    return 1
  fi
  if mv --version >/dev/null 2>&1; then
    mv -f -T -- "$staging" "$destination" || {
      rm -f -- "$staging"
      return 1
    }
  else
    mv -f -- "$staging" "$destination" || {
      rm -f -- "$staging"
      return 1
    }
  fi
}

# Relative paths (and their subtrees) that safe_copy_tree never copies.
SAFE_COPY_EXCLUDES=()

safe_copy_is_excluded() {
  local relative="$1" excluded
  for excluded in ${SAFE_COPY_EXCLUDES[@]+"${SAFE_COPY_EXCLUDES[@]}"}; do
    excluded="${excluded%/}"
    case "$relative" in
      "$excluded" | "$excluded"/*) return 0 ;;
    esac
  done
  return 1
}

# Copies the regular files and directories of SOURCE into DESTINATION.
# Symlinks and special files in SOURCE are skipped and never traversed.
safe_copy_tree() {
  local source="${1%/}" destination="${2%/}" no_clobber="${3:-}" entry relative status=0

  if [ ! -e "$source" ] && [ ! -L "$source" ]; then
    return 0
  fi
  if ! safe_copy_has_no_symlinks "$source" || [ ! -d "$source" ]; then
    echo "::warning::Skipping symlinked or non-directory source: $source"
    return 0
  fi
  safe_copy_ensure_directory "$destination" || return 1

  while IFS= read -r -d '' entry; do
    relative="${entry#"$source"/}"
    if safe_copy_is_excluded "$relative"; then
      continue
    elif [ -L "$entry" ]; then
      echo "Skipping symlink: $entry"
    elif [ -d "$entry" ]; then
      if [ -n "$no_clobber" ] && [ -e "$destination/$relative" ] && [ ! -L "$destination/$relative" ] && [ ! -d "$destination/$relative" ]; then
        continue
      fi
      safe_copy_ensure_directory "$destination/$relative" || status=1
    elif [ -f "$entry" ]; then
      safe_copy_file "$entry" "$destination/$relative" "$no_clobber" || status=1
    else
      echo "Skipping non-regular file: $entry"
    fi
  done < <(find -P "$source" -mindepth 1 -print0)
  return "$status"
}
