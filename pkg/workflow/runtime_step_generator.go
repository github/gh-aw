package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/actionpins"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var runtimeStepGeneratorLog = logger.New("workflow:runtime_step_generator")

// GenerateRuntimeSetupSteps creates standalone GitHub Actions steps for runtime setup.
// Pass data for lock-file-aware pin resolution, or nil when it is unavailable.
// This function does not record generated references for compiler linting.
func GenerateRuntimeSetupSteps(requirements []RuntimeRequirement, data *WorkflowData) []GitHubActionStep {
	if data == nil {
		return generateRuntimeSetupStepsWithPins(requirements, nil, actionPinServices{})
	}
	return generateRuntimeSetupStepsWithPins(requirements, &data.Document, actionPinServices{})
}

// GenerateRuntimeSetupSteps generates setup steps using the compiler's shared action pins.
func (c *Compiler) GenerateRuntimeSetupSteps(requirements []RuntimeRequirement, data *WorkflowData) []GitHubActionStep {
	c.ensureSharedActionCacheAndResolver()
	if data == nil {
		return generateRuntimeSetupStepsWithPins(requirements, nil, c.pinServices())
	}
	return generateRuntimeSetupStepsWithPins(requirements, &data.Document, c.pinServices())
}

func generateRuntimeSetupStepsWithPins(requirements []RuntimeRequirement, document *WorkflowDocument, pins actionPinServices) []GitHubActionStep {
	return runtimeInstallation(requirements, pins.pinContext(document), pins, "").actions()
}

func runtimeInstallation(requirements []RuntimeRequirement, ctx *actionpins.PinContext, pins actionPinServices, gate string) installation {
	runtimeStepGeneratorLog.Printf("Generating runtime setup steps: requirement_count=%d", len(requirements))
	runtimeSetupLog.Printf("Generating runtime setup steps for %d requirements", len(requirements))
	var steps installation

	for _, req := range requirements {
		if gate != "" {
			req.IfCondition = combineInstallCondition(gate, req.IfCondition)
		}
		step := installStep{typed: generateSetupStepWithPins(&req, ctx, pins), condition: req.IfCondition}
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
			steps = append(steps, installStep{typed: generateGoRootCaptureStep(gate)})
		case "elixir":
			// erlef/setup-beam installs OTP to ${RUNNER_TEMP}/.setup-beam/otp/ via core.addPath(),
			// not to RUNNER_TOOL_CACHE. GetNpmBinPathSetup() only scans RUNNER_TOOL_CACHE, so
			// the erl binary is not found in the AWF sandbox without this explicit capture.
			// Capture ERLANG_HOME (the OTP root) so GetNpmBinPathSetup() can add ERLANG_HOME/bin
			// to PATH inside the AWF container, making erl accessible to mix and elixir.
			runtimeStepGeneratorLog.Print("Adding ERLANG_HOME capture step for AWF chroot mode compatibility")
			steps = append(steps, installStep{typed: generateEnvCaptureStep("ERLANG_HOME", `erl -noshell -eval 'io:format("~s", [code:root_dir()]), halt().'`, gate)})
		}
		// Note: Java and .NET don't need capture steps because:
		// - AWF_HOST_PATH captures the complete host PATH including $JAVA_HOME/bin and $DOTNET_ROOT
		// - AWF's entrypoint.sh exports PATH="${AWF_HOST_PATH}" which preserves all setup-* additions
	}

	runtimeStepGeneratorLog.Printf("Generated %d runtime setup steps", len(steps))
	return steps
}

func installHeader(name, condition string) actions.StepOptions {
	opts := actions.StepOptions{Name: name}
	if condition != "" {
		opts.If = actions.Context(conditions.StripExpressionWrapper(condition))
	}
	return opts
}

func generateGoRootCaptureStep(gate string) actions.RunStep {
	return actions.RunStep{StepOptions: installHeader("Capture GOROOT for AWF chroot mode", gate), Shell: "bash", Run: `set -euo pipefail
unset GOROOT
go_root="$(GOTOOLCHAIN=local go env GOROOT)"
if [ -z "$go_root" ] || [ ! -x "$go_root/bin/go" ]; then
  echo "ERROR: Selected Go toolchain has no executable bin/go; check actions/setup-go." >&2
  exit 1
fi
printf 'GOROOT=%s\n' "$go_root" >> "$GITHUB_ENV"
`}
}

func generateEnvCaptureStep(envVar, captureCmd, gate string) actions.RunStep {
	return actions.RunStep{StepOptions: installHeader(fmt.Sprintf("Capture %s for AWF chroot mode", envVar), gate),
		Run: fmt.Sprintf(`echo "%s=$(%s)" >> "$GITHUB_ENV"`, envVar, captureCmd)}
}

func actionInputScalar(v any) actions.Expression {
	// Number is float64. Keep larger integers as text rather than rounding their digits.
	const maxExactInt = 1 << 53
	switch value := v.(type) {
	case bool:
		return actions.Boolean(value)
	case int:
		if int64(value) >= -maxExactInt && int64(value) <= maxExactInt {
			return actions.Number(value)
		}
	case int64:
		if value >= -maxExactInt && value <= maxExactInt {
			return actions.Number(value)
		}
	case uint64:
		if value <= maxExactInt {
			return actions.Number(value)
		}
	case float64:
		return actions.Number(value)
	}
	return actions.Literal(fmt.Sprint(v))
}

func mergeRuntimeWithFields(req *RuntimeRequirement) map[string]actions.Expression {
	fields := make(map[string]actions.Expression)
	for k, v := range req.Runtime.ExtraWithFields {
		switch v {
		case "false", "true":
			fields[k] = actions.Boolean(v == "true")
		default:
			if n, err := strconv.Atoi(v); err == nil {
				fields[k] = actions.Number(n)
			} else {
				fields[k] = actions.Literal(v)
			}
		}
	}
	for k, v := range req.ExtraFields {
		fields[k] = actionInputScalar(v)
	}
	if req.Runtime.ID == "uv" {
		fields["enable-cache"] = actions.Boolean(false)
	}
	return fields
}

func setRuntimeInputs(step *actions.ActionStep, fields map[string]actions.Expression) {
	for _, key := range sliceutil.SortedKeys(fields) {
		step.SetWith(key, fields[key])
	}
}

func generateSetupStepWithPins(req *RuntimeRequirement, ctx *actionpins.PinContext, pins actionPinServices) actions.Step {
	runtime := req.Runtime
	if runtime.ID == "gh-aw" {
		return generateGhAWRuntimeSetupStepWithPins(req, ctx, pins)
	}
	step := actions.ActionStep{StepOptions: installHeader("Setup "+runtime.Name, req.IfCondition), Uses: resolveRuntimeSetupActionRefWithPins(runtime, ctx, pins)}
	if runtime.UnverifiedCreator {
		step.Before = map[string]string{"uses": "zizmor: ignore[github_action_from_unverified_creator_used]"}
	}
	fields := mergeRuntimeWithFields(req)
	if runtime.ID == "go" && req.GoModFile != "" {
		delete(fields, "go-version-file")
		step.SetWith("go-version-file", actions.Literal(req.GoModFile))
	} else {
		version := req.Version
		if version == "" {
			version = runtime.DefaultVersion
		}
		if version != "" {
			step.SetWith(runtime.VersionField, actions.Literal(version))
		}
	}
	setRuntimeInputs(&step, fields)
	return step
}

func resolveRuntimeSetupActionRefWithPins(runtime *Runtime, ctx *actionpins.PinContext, pins actionPinServices) string {
	if runtime.actionVersionExplicit {
		if ref, err := resolveVersion(runtime.ActionRepo, runtime.ActionVersion, ctx, false, pins.actionReferences); err == nil && ref != "" && actionRefMatchesVersion(ref, runtime.ActionVersion) {
			return ref
		}
		return fmt.Sprintf("%s@%s", runtime.ActionRepo, runtime.ActionVersion)
	}
	if ref := pins.cachedActionPin(runtime.ActionRepo, ctx); ref != "" {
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

func generateGhAWRuntimeSetupStepWithPins(req *RuntimeRequirement, ctx *actionpins.PinContext, pins actionPinServices) actions.Step {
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
		actionMode:  actionModeForRuntimeSetup(build.release),
		ifCondition: req.IfCondition,
		cliVersion:  version,
		actionRepo:  req.Runtime.ActionRepo,
		pinContext:  ctx,
		withFields:  mergeRuntimeWithFields(req),
		actionPins:  pins.actionReferences,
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
