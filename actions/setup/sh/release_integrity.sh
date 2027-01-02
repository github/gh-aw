#!/usr/bin/env bash
set +o histexpand

# Sourced by installers from the trusted setup action, never from the download origin.
# Review new pins against authenticated release provenance before committing them.
# Add pins with scripts/update-release-pins.sh using an independently trusted manifest SHA256.
release_staging_identity() {
  stat -c '%d:%i:%u' "$1" 2>/dev/null || stat -f '%d:%i:%u' "$1"
}

cleanup_release_staging() {
  if [ ! -e "$TEMP_DIR" ] && [ ! -L "$TEMP_DIR" ]; then
    return 0
  fi
  # Keep the ownership evidence in the installer process, not in mutable staging.
  if [ -L "$TEMP_DIR" ] || [ ! -d "$TEMP_DIR" ] || [ ! -O "$TEMP_DIR" ] ||
    [ "$(release_staging_identity "$TEMP_DIR")" != "$GH_AW_RELEASE_STAGING_ID" ]; then
    echo "Warning: refusing to clean replaced installer staging directory: $TEMP_DIR" >&2
    return 0
  fi
  if ! rm -rf -- "$TEMP_DIR"; then
    echo "Warning: unable to reclaim owned installer staging directory without elevated permissions: $TEMP_DIR" >&2
  fi
}

create_release_staging() {
  local prefix="$1" parent
  if [[ ! "$prefix" =~ ^[a-z][a-z0-9-]*$ ]]; then
    echo "ERROR: Invalid release staging prefix" >&2
    return 1
  fi
  parent="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
  if command -v cygpath >/dev/null 2>&1; then
    parent="$(cygpath -u "$parent")" || return 1
  fi
  if ! parent="$(cd "$parent" && pwd -P)"; then
    if [[ -n "${RUNNER_TEMP:-}" ]]; then
      return 1
    fi
    parent="$(cd /tmp && pwd -P)" || return 1
  fi
  if ! TEMP_DIR="$(umask 077; mktemp -d "${parent}/${prefix}-install-XXXXXX")"; then
    if [[ -z "${RUNNER_TEMP:-}" && "$parent" != "$(cd /tmp && pwd -P)" ]]; then
      parent="$(cd /tmp && pwd -P)" || return 1
      TEMP_DIR="$(umask 077; mktemp -d "${parent}/${prefix}-install-XXXXXX")" || {
        echo "ERROR: Could not allocate release staging under $parent" >&2
        return 1
      }
    else
      echo "ERROR: Could not allocate release staging under $parent" >&2
      return 1
    fi
  fi
  readonly TEMP_DIR
  if ! GH_AW_RELEASE_STAGING_ID="$(release_staging_identity "$TEMP_DIR")"; then
    echo "Warning: could not record ownership; leaving installer staging directory untouched: $TEMP_DIR" >&2
    return 1
  fi
  readonly GH_AW_RELEASE_STAGING_ID
  trap cleanup_release_staging EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
  trap 'exit 129' HUP
}

create_awf_runtime_tmp() {
  local runtime_parent runtime_dir runtime_id
  if [[ -z "${GITHUB_ENV:-}" ]]; then
    return 0
  fi
  if [[ -n "${GH_AW_RUNTIME_TMP_DIR:-}" ]]; then
    if [[ ! -d "$GH_AW_RUNTIME_TMP_DIR" || -L "$GH_AW_RUNTIME_TMP_DIR" || ! -O "$GH_AW_RUNTIME_TMP_DIR" ||
      "$(release_staging_identity "$GH_AW_RUNTIME_TMP_DIR")" != "${GH_AW_RUNTIME_TMP_ID:-}" ]]; then
      echo "ERROR: Existing AWF runtime temp directory is not owned by this invocation" >&2
      return 1
    fi
    export TMPDIR="$GH_AW_RUNTIME_TMP_DIR"
    return 0
  fi
  runtime_parent="$(cd /tmp && pwd -P)" || return 1
  if ! runtime_dir="$(umask 077; mktemp -d "${runtime_parent}/gh-aw-runtime-XXXXXX")"; then
    echo "ERROR: Could not allocate private AWF runtime temp directory under $runtime_parent" >&2
    return 1
  fi
  runtime_id="$(release_staging_identity "$runtime_dir")" || {
    rm -rf -- "$runtime_dir"
    return 1
  }
  if ! printf 'GH_AW_RUNTIME_TMP_DIR=%s\nGH_AW_RUNTIME_TMP_ID=%s\nTMPDIR=%s\n' \
    "$runtime_dir" "$runtime_id" "$runtime_dir" >>"$GITHUB_ENV"; then
    rm -rf -- "$runtime_dir"
    echo "ERROR: Could not persist private AWF runtime temp directory" >&2
    return 1
  fi
  export GH_AW_RUNTIME_TMP_DIR="$runtime_dir"
  export GH_AW_RUNTIME_TMP_ID="$runtime_id"
  export TMPDIR="$runtime_dir"
}

cleanup_awf_runtime_tmp() {
  local runtime_dir="${GH_AW_RUNTIME_TMP_DIR:-}" runtime_id="${GH_AW_RUNTIME_TMP_ID:-}" runtime_parent
  if [[ -z "$runtime_dir" ]]; then
    return 0
  fi
  runtime_parent="$(cd /tmp && pwd -P)" || return 0
  if [[ "${runtime_dir%/*}" != "$runtime_parent" || "${runtime_dir##*/}" != gh-aw-runtime-* ]]; then
    echo "Warning: refusing to clean an AWF runtime temp path outside its private temp root: $runtime_dir" >&2
    return 0
  fi
  if [[ ! -e "$runtime_dir" && ! -L "$runtime_dir" ]]; then
    return 0
  fi
  if [[ -L "$runtime_dir" || ! -d "$runtime_dir" || ! -O "$runtime_dir" ||
    "$(release_staging_identity "$runtime_dir")" != "$runtime_id" ]]; then
    echo "Warning: refusing to clean a replaced or unowned AWF runtime temp directory: $runtime_dir" >&2
    return 0
  fi
  if ! rm -rf -- "$runtime_dir"; then
    echo "Warning: unable to reclaim owned AWF runtime temp directory without elevated permissions: $runtime_dir" >&2
  fi
}

# Each entry binds repository, immutable release version, asset name, and SHA256.
# The optional fourth argument is a literal pin from trusted workflow frontmatter.
release_artifact_sha256() {
  local repository="$1" version="$2" asset="$3" digest="${4:-}"
  version="v${version#v}"
  if [ -z "$digest" ]; then
    digest=$(awk -v repository="$repository" -v version="$version" -v asset="$asset" '
    $1 == repository && $2 == version && $3 == asset { count++; digest = $4 }
    END { if (count == 1) print digest; else exit 1 }
  ' <<'PINS'
github/gh-aw-firewall v0.28.62 checksums.txt 0b03f6ea5b638356a799fa541ade4fd7902a6ac8d7c3f0252ee09d8259a4ce8f
github/copilot-cli v1.0.98 SHA256SUMS.txt 372f0c8d3d50076455cd19ef080dc59dc2a32401d8b2d4f77ce190c8ab13bc59
github/copilot-cli v1.0.21 SHA256SUMS.txt fd9b2fb92a39aeb2a41815a6aa0bf3853307c812b3451a45f5a2217be003987d
github/gh-aw-firewall v0.28.70 checksums.txt 9a35879a2f405fa7a1aa275a67b96d01eb0d0c6c8fd850637a1ad8ad55b500da
github/copilot-cli v1.0.101 SHA256SUMS.txt 018625eac68670d66ede904b9b82cdcd6ab8f87ba20e6e1fbdf0b62c8295d5be
github/gh-aw-firewall v0.29.0 checksums.txt 2d49727b3b65630b5d0ba5375168687a852afac319d05c911d4769c43fa2ed61
github/gh-aw-firewall v0.29.5 checksums.txt df77f6dd216030f6c604839136ccfed07b922690594db518a83ff3bcc555e788
github/copilot-cli v1.0.103 SHA256SUMS.txt 26cd3e4b32cde498e4961fb4d48e7b85d7859fc69af1a645a19201fdd577bdb2
github/gh-aw-firewall v0.29.6 checksums.txt b8c184739fe435513e91b8736417d12d3901205f63bc9587e656a3cffb4c59f1
github/gh-aw-firewall v0.29.7 checksums.txt 10896644ecf2f7305299458d61ad5194cba825dff537d63a5c194b80f5746bd5
github/gh-aw-firewall v0.29.10 checksums.txt a60c61e67aad4810e9a4f52ae26d3b2a58a7cf190aff66aeb338238b7b0e1467
github/gh-aw-firewall v0.29.11 checksums.txt d520f7716e3ee942490e1823b0f6c73b5933172961115bf702d22850d8a6f527
github/gh-aw-firewall v0.29.12 checksums.txt 049a6ea38f81099ab4a2d4782263e55b8ac93de303fff6b948ef22604a2fdda2
github/gh-aw-firewall v0.29.13 checksums.txt 8b26d786ec7fef8b44d9d71b8ba52627c8696f6655d5554c3c40c44ee70f67fa
github/gh-aw-firewall v0.29.14 checksums.txt 63de9cabca7739d852315932a01ffb3cc6e0bd639887afe6f5d1fc920ff315f6
github/gh-aw-firewall v0.29.16 checksums.txt 6891cd50542511cbae92fc89adbec0bbe0586d332d038bd494e582be76afa478
github/gh-aw-firewall v0.29.17 checksums.txt f56a82090eb65c9afba912c43fb2aa08de2ca54f8776f27a3fb851bbac21fa92
github/gh-aw-firewall v0.29.18 checksums.txt bd7b3b0ed6d7a29d5711e1b7ce066e229c2a38577be0c363da899ef17b036b86
github/gh-aw-firewall v0.29.20 checksums.txt 344d3c3dda4c1ee5cbd2ce9090ad2e5fc3482770494efd07f32565f8bb218cfd
github/gh-aw-firewall v0.29.21 checksums.txt 322c4b494c42174384f2879ab536c62e1291500396b0f16e3400105e4b4c770d
github/gh-aw-firewall v0.29.22 checksums.txt f372effed5c4b3c3dbe3f60250804d89773d21f24fd21963724f19253d74f197
github/copilot-cli v1.0.115 SHA256SUMS.txt ed34c70ab8194027aae48a728f80952fc10889bf4d81f21313b359acc8a8d034
github/gh-aw-firewall v0.29.23 checksums.txt d22c9d571fbfa4c2ea773621610e66599fd26fb584f21f71db023c268a4d442f
github/gh-aw-firewall v0.29.24 checksums.txt d6f68b0cd777e74f2aa4c12703c1c808996dd883f4f9822bc4e316d703ffbc74
github/gh-aw-firewall v0.29.25 checksums.txt e8b5d99f400951a9e033b093481084d1492fbe53f2292f3c60618ed1fb492bfe
github/gh-aw-firewall v0.29.26 checksums.txt 3a7a9c21fae016d9cf42341fafc4466063d7ec4e8a8295cb768d575ba2b18713
github/gh-aw-firewall v0.29.28 checksums.txt 784540a049c88edcd0bb2cd72db545644b0a983367cdda8cd86727f9dd408b9a
github/gh-aw-firewall v0.29.29 checksums.txt be320d830756ccfd91b79130aa92659bb6965006453c5e11c6bc3ae5a617274d
github/gh-aw-firewall v0.29.30 checksums.txt 61e538237534003e21706ee78e330b4b8c092656f9dbed8981060445906a3f62
github/gh-aw-firewall v0.29.31 checksums.txt 7abbff8e0ae3c309fb45bf2e5e03be0ffd91563a9bd1431eb445172d945bc390
github/gh-aw-firewall v0.29.32 checksums.txt e3a66b8ebedf809582fba703e9c85cd11a68a404776774b4a9b3426e9e9467e3
github/gh-aw-firewall v0.30.0 checksums.txt c15d525281c6eeb57a5f0d9761b08f456e361cd518e25847043988917fdbef30
github/gh-aw-firewall v0.30.2 checksums.txt 256d37b254f23bcf9d60f8258f13f7583fbe93bfddce01296051206bc756f988
github/gh-aw-firewall v0.30.3 checksums.txt 8a981e3a40e808913b7d9e04d0e2ede10fb7ad108eee5bcc5fb0970cf56ef66c
github/gh-aw-firewall v0.30.4 checksums.txt 7a7f7dc540a42ecb58dd0ea3a4f544d4b2e69106440cb98f2edeb78c9839f744
github/gh-aw-firewall v0.30.6 checksums.txt 9c21cc1106807784fdbbc28836a0947bfafc9b192fa3308a01453be5efd5c020
github/gh-aw-firewall v0.30.7 checksums.txt a5c134799cd22a2afe493b48959fa33a9b78746d99237ca0ae785d8bc7b0b7da
PINS
    ) || {
      local config_field="engine"
      if [ "$repository" = github/gh-aw-firewall ]; then
        config_field="sandbox.agent"
      fi
      echo "ERROR: No reviewed SHA256 pin for ${repository} ${version} ${asset}; refusing to install an unverified release." >&2
      echo "Fix: run 'gh extension upgrade gh-aw', then 'gh aw compile <workflow.md>' and commit the regenerated .lock.yml. Ensure the workflow uses a setup action revision containing this release pin." >&2
      echo "For an intentional release override, set ${config_field}.version to a literal release version and ${config_field}.checksums-sha256 to the independently authenticated SHA256 of ${asset} (not the CLI archive)." >&2
      echo "Maintainers: add the reviewed pin with 'bash scripts/update-release-pins.sh ${repository} ${version} ${asset} <trusted-manifest-sha256>'; do not trust a digest solely because it was downloaded alongside the executable." >&2
      return 1
    }
  fi
  if [[ ! "$digest" =~ ^[0-9a-f]{64}$ ]]; then
    echo "ERROR: Invalid reviewed SHA256 pin for ${repository} ${version} ${asset}" >&2
    return 1
  fi
  printf '%s\n' "$digest"
}

verify_release_digest() {
  local file="$1" expected="$2" actual
  if [[ ! "$expected" =~ ^[0-9a-f]{64}$ ]]; then
    echo "ERROR: A trusted lowercase SHA256 digest is required" >&2
    return 1
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    actual=$(sha256sum "$file") || return 1
  elif command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$file") || return 1
  else
    echo "ERROR: No sha256sum or shasum found" >&2
    return 1
  fi
  actual="${actual%% *}"
  if [ "$actual" != "$expected" ]; then
    echo "ERROR: Trusted SHA256 verification failed for $(basename "$file"); refusing installation" >&2
    return 1
  fi
}

# Deprecated compatibility shims for lock files compiled by older gh-aw
# versions, whose inline helper steps still call these functions. Integrity is
# enforced solely by the trusted SHA256 chain: the caller-supplied manifest pin
# here, and the verify_release_digest call that follows in those steps.
verify_release_identity() {
  verify_release_digest "$1" "$5"
}

verify_release_attestation() {
  echo "Notice: release attestation verification is no longer performed for $(basename "$1"); relying on trusted SHA256 verification" >&2
}
