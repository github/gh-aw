package workflow

import (
	"fmt"
	"maps"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/sliceutil"
)

var runtimeStepGeneratorLog = logger.New("workflow:runtime_step_generator")

// GenerateRuntimeSetupSteps creates standalone GitHub Actions steps for runtime setup.
// Pass data for lock-file-aware pin resolution, or nil when it is unavailable.
// This function does not record generated references for compiler linting.
func GenerateRuntimeSetupSteps(requirements []RuntimeRequirement, data *WorkflowData) []GitHubActionStep {
	return generateRuntimeSetupStepsWithPins(requirements, data, actionPinServices{})
}

// GenerateRuntimeSetupSteps generates setup steps using the compiler's shared action pins.
func (c *Compiler) GenerateRuntimeSetupSteps(requirements []RuntimeRequirement, data *WorkflowData) []GitHubActionStep {
	c.ensureSharedActionCacheAndResolver()
	return generateRuntimeSetupStepsWithPins(requirements, data, c.pinServices())
}

func generateRuntimeSetupStepsWithPins(requirements []RuntimeRequirement, data *WorkflowData, pins actionPinServices) []GitHubActionStep {
	return runtimeInstallation(requirements, data, pins, "").actions()
}

func runtimeInstallation(requirements []RuntimeRequirement, data *WorkflowData, pins actionPinServices, gate string) installation {
	runtimeStepGeneratorLog.Printf("Generating runtime setup steps: requirement_count=%d", len(requirements))
	runtimeSetupLog.Printf("Generating runtime setup steps for %d requirements", len(requirements))
	var steps installation

	for _, req := range requirements {
		// Preserve key order: a new gate follows the name, an existing
		// runtime condition keeps its position after uses.
		earlyGate := gate != "" && req.IfCondition == ""
		if gate != "" {
			req.IfCondition = combineInstallCondition(gate, req.IfCondition)
		}
		step := installStep{lines: generateSetupStepWithPins(&req, data, pins, earlyGate), condition: req.IfCondition}
		if req.Runtime.ID == "node" {
			step.kind = installNode
		}
		steps = append(steps, step)

		// Add environment variable capture steps after setup actions for AWF chroot mode.
		// Most env vars are inherited via AWF_HOST_PATH, but some runtimes need explicit capture.
		switch req.Runtime.ID {
		case "go":
			// GitHub Actions uses "trimmed" Go binaries that require GOROOT to be explicitly set.
			// Unlike other runtimes where PATH is sufficient, Go's trimmed binaries need GOROOT
			// for /proc/self/exe resolution. actions/setup-go does NOT export GOROOT to the
			// environment, so we must capture it explicitly.
			runtimeStepGeneratorLog.Print("Adding GOROOT capture step for chroot mode compatibility")
			steps = steps.appendActions(generateGoRootCaptureStep(gate))
		case "elixir":
			// erlef/setup-beam installs OTP to ${RUNNER_TEMP}/.setup-beam/otp/ via core.addPath(),
			// not to RUNNER_TOOL_CACHE. GetNpmBinPathSetup() only scans RUNNER_TOOL_CACHE, so
			// the erl binary is not found in the AWF sandbox without this explicit capture.
			// Capture ERLANG_HOME (the OTP root) so GetNpmBinPathSetup() can add ERLANG_HOME/bin
			// to PATH inside the AWF container, making erl accessible to mix and elixir.
			runtimeStepGeneratorLog.Print("Adding ERLANG_HOME capture step for AWF chroot mode compatibility")
			steps = steps.appendActions(generateEnvCaptureStep("ERLANG_HOME", `erl -noshell -eval 'io:format("~s", [code:root_dir()]), halt().'`, gate))
		}
		// Note: Java and .NET don't need capture steps because:
		// - AWF_HOST_PATH captures the complete host PATH including $JAVA_HOME/bin and $DOTNET_ROOT
		// - AWF's entrypoint.sh exports PATH="${AWF_HOST_PATH}" which preserves all setup-* additions
	}

	runtimeStepGeneratorLog.Printf("Generated %d runtime setup steps", len(steps))
	return steps
}

func installHeader(name, condition string) GitHubActionStep {
	step := GitHubActionStep{"      - name: " + name}
	if condition != "" {
		step = append(step, "        if: "+condition)
	}
	return step
}

func generateGoRootCaptureStep(gate string) GitHubActionStep {
	return append(installHeader("Capture GOROOT for AWF chroot mode", gate),
		"        shell: bash",
		"        run: |",
		"          set -euo pipefail",
		"          unset GOROOT",
		`          go_root="$(GOTOOLCHAIN=local go env GOROOT)"`,
		`          if [ -z "$go_root" ] || [ ! -x "$go_root/bin/go" ]; then`,
		`            echo "ERROR: Selected Go toolchain has no executable bin/go; check actions/setup-go." >&2`,
		"            exit 1",
		"          fi",
		`          printf 'GOROOT=%s\n' "$go_root" >> "$GITHUB_ENV"`,
	)
}

// generateEnvCaptureStep creates a step to capture an environment variable and export it.
// This is required because some setup actions don't export env vars, but AWF chroot mode
// needs them to be set in the environment to pass them to the container.
func generateEnvCaptureStep(envVar string, captureCmd string, gate string) GitHubActionStep {
	return append(installHeader(fmt.Sprintf("Capture %s for AWF chroot mode", envVar), gate),
		fmt.Sprintf("        run: echo \"%s=$(%s)\" >> \"$GITHUB_ENV\"", envVar, captureCmd),
	)
}

// mergeRuntimeWithFields combines pre-formatted runtime defaults with user
// overrides, formatting req.ExtraFields for YAML as they are merged.
// User-provided fields take precedence over runtime defaults.
func mergeRuntimeWithFields(req *RuntimeRequirement) map[string]string {
	allExtraFields := make(map[string]string)

	maps.Copy(allExtraFields, req.Runtime.ExtraWithFields)

	for k, v := range req.ExtraFields {
		allExtraFields[k] = formatYAMLValue(v)
	}

	if req.Runtime.ID == "uv" {
		allExtraFields["enable-cache"] = "false"
	}

	return allExtraFields
}

// appendSortedWithFieldEntries appends pre-formatted with: entries in stable
// sorted key order so generated workflow output is deterministic.
func appendSortedWithFieldEntries(step GitHubActionStep, withFields map[string]string) GitHubActionStep {
	for _, key := range sliceutil.SortedKeys(withFields) {
		step = append(step, fmt.Sprintf("          %s: %s", key, withFields[key]))
		workflowLog.Printf("  Added extra with-field: %s = %s", key, withFields[key])
	}

	return step
}

// generateSetupStepWithPins creates a setup step for a given runtime requirement
func generateSetupStepWithPins(req *RuntimeRequirement, data *WorkflowData, pins actionPinServices, earlyGate bool) GitHubActionStep {
	runtime := req.Runtime
	version := req.Version
	runtimeStepGeneratorLog.Printf("Generating setup step for runtime: %s, version=%s, if=%s", runtime.ID, version, req.IfCondition)
	runtimeSetupLog.Printf("Generating setup step for runtime: %s, version=%s, if=%s", runtime.ID, version, req.IfCondition)

	if runtime.ID == "gh-aw" {
		return generateGhAWRuntimeSetupStepWithPins(req, data, pins)
	}

	// Use default version if none specified.
	if version == "" {
		version = runtime.DefaultVersion
	}

	// Use SHA-pinned action reference for security if available
	actionRef := resolveRuntimeSetupActionRefWithPins(runtime, data, pins)

	var gate string
	if earlyGate {
		gate = req.IfCondition
	}
	step := installHeader("Setup "+runtime.Name, gate)

	// Add zizmor suppression for actions from creators not GitHub-verified on the Marketplace.
	// SHA-pinning mitigates mutable-ref risk, but publisher-identity risk remains; suppress
	// the informational finding since no verified-creator alternative exists.
	if runtime.UnverifiedCreator {
		step = append(step, "        # zizmor: ignore[github_action_from_unverified_creator_used]")
	}

	step = append(step, "        uses: "+actionRef)

	// Add if condition if specified
	if !earlyGate && req.IfCondition != "" {
		step = append(step, "        if: "+req.IfCondition)
	}

	// Special handling for Go when go-mod-file is explicitly specified
	if runtime.ID == "go" && req.GoModFile != "" {
		withFields := mergeRuntimeWithFields(req)
		delete(withFields, "go-version-file")
		step = append(step, "        with:")
		step = append(step, "          go-version-file: "+req.GoModFile)
		return appendSortedWithFieldEntries(step, withFields)
	}

	withFields := mergeRuntimeWithFields(req)

	// Add version field if we have a version
	if version != "" {
		step = append(step, "        with:")
		step = append(step, fmt.Sprintf("          %s: '%s'", runtime.VersionField, version))
	} else if runtime.ID == "uv" {
		// For uv without version, no with block needed (unless there are extra fields)
		if len(withFields) == 0 {
			return step
		}
		step = append(step, "        with:")
	}

	return appendSortedWithFieldEntries(step, withFields)
}

func resolveRuntimeSetupActionRefWithPins(runtime *Runtime, input engineInput, pins actionPinServices) string {
	if runtime.actionVersionExplicit {
		if ref, err := resolveActionPinWithPins(runtime.ActionRepo, runtime.ActionVersion, input, false, pins); err == nil && ref != "" && actionRefMatchesVersion(ref, runtime.ActionVersion) {
			return ref
		}
		return fmt.Sprintf("%s@%s", runtime.ActionRepo, runtime.ActionVersion)
	}
	if ref := getActionPinForDataWithPins(runtime.ActionRepo, input, pins); ref != "" {
		return ref
	}
	if runtime.ActionVersion != "" {
		return fmt.Sprintf("%s@%s", runtime.ActionRepo, runtime.ActionVersion)
	}
	return runtime.ActionRepo
}

func actionRefMatchesVersion(ref, version string) bool {
	_, resolvedVersion := pinnedUsesRepoAndSourceVersion(ref)
	if resolvedVersion == "" {
		resolvedVersion = extractActionVersion(ref)
	}
	return resolvedVersion == version || semverutil.IsActionVersionTag(version) && strings.HasPrefix(resolvedVersion, version+".")
}

func generateGhAWRuntimeSetupStepWithPins(req *RuntimeRequirement, data *WorkflowData, pins actionPinServices) GitHubActionStep {
	build := pins.build
	if build == nil {
		defaults := defaultCompilerBuild()
		build = &defaults
	}
	version := req.Version
	if version == "" {
		version = getDefaultGhAWRuntimeVersion(build.version)
	}
	step, err := generateGhAwSetupStep(ghAwSetupStepConfig{
		actionMode:           actionModeForRuntimeSetup(build.release),
		ifCondition:          req.IfCondition,
		cliVersion:           version,
		actionRepo:           req.Runtime.ActionRepo,
		fallbackActionRefTag: version,
		workflowData:         data,
		withFields:           mergeRuntimeWithFields(req),
		actionPins:           pins,
	})
	if err != nil {
		runtimeStepGeneratorLog.Printf("Failed to resolve pinned setup-cli action reference for %s@%s: %v", req.Runtime.ActionRepo, version, err)
	}
	return step
}

func actionModeForRuntimeSetup(isRelease bool) ActionMode {
	if isRelease {
		return ActionModeRelease
	}
	return ActionModeDev
}
