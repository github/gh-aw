package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
)

var copilotInstallerLog = logger.New("workflow:copilot_installer")

func generateCopilotInstallerSteps(version, stepName string, rootless bool, compiledVersion, copilotMinVersion, guestLibc, checksumsSHA256 string, cooldownDays ...int) installation {
	preferToolcache := false
	if checksumsSHA256 == "" && (version == "" || strings.TrimPrefix(version, "v") == string(constants.DefaultCopilotVersion)) {
		if version == "" {
			version = string(constants.DefaultCopilotVersion)
		}
		checksumsSHA256 = constants.DefaultCopilotChecksumsSHA256
		preferToolcache = true
	}
	copilotInstallerLog.Printf("Generating Copilot installer steps using install_copilot_cli.sh: version=%q, rootless=%v, compiledVersion=%q, copilotMinVersion=%q", version, rootless, compiledVersion, copilotMinVersion)

	installerFlags := ""
	if rootless {
		installerFlags = " --rootless"
	}
	if checksumsSHA256 != "" {
		installerFlags += " --checksums-sha256 " + checksumsSHA256
	}
	if preferToolcache {
		installerFlags += " --prefer-toolcache"
	}
	if len(cooldownDays) > 0 {
		installerFlags += fmt.Sprintf(" --cooldown-days %d", copilotRuntimeCooldownDays(version, cooldownDays[0]))
	}

	// Use the install_copilot_cli.sh script from actions/setup/sh
	// This script includes retry logic for robustness against transient network failures.
	// The script downloads the Copilot CLI using curl with hardcoded github.com URLs.
	//
	// GH_HOST is pinned to github.com at the step level to prevent any workflow-level
	// env.GH_HOST (common on GHES deployments) from leaking into this step and
	// interfering with the Copilot CLI install/auth path, which requires github.com.
	var step actions.RunStep
	step.Name = stepName
	step.SetEnv("GH_HOST", actions.Literal("github.com"))
	step.SetEnv("GITHUB_TOKEN", actions.Literal("${{ github.token }}"))
	if conditions.ExpressionPattern.MatchString(version) {
		// Version is a GitHub Actions expression (e.g. ${{ inputs.engine-version }}).
		// Pass it via an env var instead of direct shell interpolation to prevent injection.
		// GH_AW_COMPILED_VERSION is also injected so the script can fall back to compat.json
		// resolution when the expression evaluates to an empty string at runtime.
		copilotInstallerLog.Printf("Version contains GitHub Actions expression, using env var for injection safety: %s", version)
		step.SetEnv("ENGINE_VERSION", actions.Literal(version))
		version = `"${ENGINE_VERSION}"`
		if compiledVersion != "" {
			step.SetEnv("GH_AW_COMPILED_VERSION", actions.Literal(compiledVersion))
		}
	}
	if copilotMinVersion != "" {
		step.SetEnv("GH_AW_COPILOT_MIN_VERSION", actions.Literal(copilotMinVersion))
	}
	if guestLibc != "" {
		step.SetEnv("GH_AW_COPILOT_GUEST_LIBC", actions.Literal(guestLibc))
	}
	step.Run = `bash "${RUNNER_TEMP}/gh-aw/actions/install_copilot_cli.sh" ` + version + installerFlags
	return installation{{typed: step}}
}

func copilotRuntimeCooldownDays(version string, days int) int {
	// Literal releases are checked during compilation, never with a runner's
	// potentially enterprise-scoped GitHub token. Dynamic versions retain runtime policy.
	if literalEngineReleaseVersion(version) {
		return 0
	}
	return days
}

