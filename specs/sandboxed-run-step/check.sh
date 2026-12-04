#!/usr/bin/env bash
# EXPERIMENTAL: bounded TLC checks for the sandboxed run step threat model.
set -euo pipefail

JAVA_BIN="${JAVA_BIN:-java}"
: "${TLA2TOOLS_JAR:?Set TLA2TOOLS_JAR to an official tla2tools.jar}"
if ! command -v "$JAVA_BIN" >/dev/null || [ ! -f "$TLA2TOOLS_JAR" ]; then
    echo "Java and an existing TLA2TOOLS_JAR are required." >&2
    exit 1
fi

SPEC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RESULTS_DIR="${TLC_RESULTS_DIR:-${TMPDIR:-/tmp}/sandboxed-run-step-tlc-$(date +%Y%m%d-%H%M%S)-$$}"
mkdir -p "$RESULTS_DIR/java"
RESULTS_DIR="$(cd "$RESULTS_DIR" && pwd)"

# run_model CONFIG [VIOLATION] [KIND]
# Without VIOLATION, the model must pass. With VIOLATION, TLC must report a
# counterexample for it (status 12 for invariants, 13 for properties).
run_model() {
    local config="$1"
    local violation="${2:-}"
    local kind="${3:-Invariant}"
    if [ -n "${TLC_CONFIG_FILTER:-}" ] && [ "$config" != "$TLC_CONFIG_FILTER" ]; then
        return
    fi
    local expected_status=12
    [ "$kind" = "Temporal" ] && expected_status=13
    local output="$RESULTS_DIR/$config.log"
    local status=0
    "$JAVA_BIN" -Djava.io.tmpdir="$RESULTS_DIR/java" -XX:+UseParallelGC -Xmx2g -cp "$TLA2TOOLS_JAR" tlc2.TLC \
        -workers "${TLC_WORKERS:-2}" -seed 1 -fp 0 -deadlock -noGenerateSpecTE -config "$SPEC_DIR/$config.cfg" \
        -metadir "$RESULTS_DIR/$config" "$SPEC_DIR/SandboxedRunStep.tla" \
        >"$output" 2>&1 || status=$?
    if [ -z "$violation" ]; then
        if [ "$status" -ne 0 ] || ! grep -q "Model checking completed. No error" "$output"; then
            cat "$output" >&2
            return 1
        fi
    else
        local message="Invariant $violation is violated"
        [ "$kind" = "Temporal" ] && message="Temporal property $violation was violated"
        if [ "$status" -ne "$expected_status" ] || ! grep -Fq "$message" "$output"; then
            cat "$output" >&2
            echo "Expected a $violation counterexample, not success or a tooling failure." >&2
            return 1
        fi
    fi
    echo "$config: expected result"
}

# Hardened profile: SRS requirements including the PR batch fixes.
run_model Hardened
run_model HardenedHostPath

# Current implementation: steps cannot reach the host; the agent still can
# (BrokenInstallAgentReuse, DiscoverAgentPathPlant).
run_model Implemented

# Attack vectors TLC finds when one fix is missing.
run_model DiscoverPlacement IsolationHonored
run_model DiscoverSharedInstall NoStepToHost
run_model DiscoverPathPlant NoStepToHost
run_model DiscoverStaging NoStepToHost
run_model DiscoverAgentPathPlant NoAgentToHost
run_model BrokenInstallAgentReuse NoAgentToHost

# Witness: the fixed staging path is only exploitable by lingering code.
run_model WitnessSequentialStaging

# Negative control: no fixes.
run_model Broken NoStepToHost
