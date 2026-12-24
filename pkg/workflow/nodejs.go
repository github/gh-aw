package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/conditions"
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

var nodejsLog = logger.New("workflow:nodejs")

const npmDefaultCooldownDays = 3

// NPMInstallOptions configures generated npm installation steps.
type NPMInstallOptions struct {
	IncludeNodeSetup  bool
	IsGlobal          bool
	RunInstallScripts bool
	CooldownEnabled   bool
	CooldownDays      *int // Overrides CooldownEnabled, preserving existing runtime callers.
}

// GenerateNodeJsSetupStep creates a GitHub Actions step for setting up Node.js
// Returns a step that installs Node.js using the default version from constants.DefaultNodeVersion
// Caching is disabled by default to prevent cache poisoning vulnerabilities in release workflows
func GenerateNodeJsSetupStep() GitHubActionStep {
	return generateNodeJsSetupStep(nil)
}

func generateNodeJsSetupStep(data engineInput) GitHubActionStep {
	return generateNodeJsSetupStepWithPins(data, actionPinServices{})
}

func generateNodeJsSetupStepWithPins(input engineInput, pins actionPinServices) GitHubActionStep {
	return workflowyaml.EngineStep(nodeInstallation(input, pins).typed)
}

func nodeInstallation(input engineInput, pins actionPinServices) installStep {
	data := pins.settings(input)
	return installStep{kind: installNode, typed: nodeSetupStep(getCachedActionPinWithPins("actions/setup-node", data, pins), resolveNodeSetupVersion(data))}
}

func nodeSetupStep(ref, version string) actions.ActionStep {
	if version == "" || strings.IndexFunc(version, unicode.IsControl) >= 0 {
		version = string(constants.DefaultNodeVersion)
	}
	step := actions.ActionStep{Uses: ref}
	step.Name = "Setup Node.js"
	step.SetWith("node-version", actions.Literal(version))
	step.SetWith("package-manager-cache", actions.Boolean(false))
	return step
}

// resolveNodeSetupActionOverride returns the runtimes.node.action-repo and
// runtimes.node.action-version overrides configured for the workflow, if any.
func resolveNodeSetupActionOverride(data *EngineRun) (string, string) {
	if data == nil {
		return "", ""
	}
	node := data.Runtimes().Merged["node"]
	return node.ActionRepo, node.ActionVersion
}

func resolveNodeSetupVersion(input engineInput) string {
	data := engineSettings(input)
	if data == nil {
		return ""
	}
	return data.Runtimes().Merged["node"].Version
}

// resolveNodeSetupActionRef returns the `uses:` reference for the Setup Node.js
// step when a runtimes.node.action-repo / action-version override is configured,
// mirroring generateSetupStep, including workflow-aware default action pins.
func resolveNodeSetupActionRefWithPins(input engineInput, pins actionPinServices) string {
	data := pins.settings(input)
	actionRepo, actionVersion := resolveNodeSetupActionOverride(data)
	if actionRepo == "" && actionVersion == "" {
		return getCachedActionPinWithPins("actions/setup-node", data, pins)
	}
	runtime := cloneRuntimeWithActionOverrides(findRuntimeByID("node"), actionRepo, actionVersion)
	if runtime == nil {
		return ""
	}
	return resolveRuntimeSetupActionRefWithPins(runtime, data, pins)
}

// generateNodeJsSetupStepForWorkflowWithPins creates the Setup Node.js step for jobs that
// bypass DetectRuntimeRequirements (e.g. threat detection and evals jobs), honoring
// the runtimes.node version and action overrides the same way
// the main agent job does (see applyRuntimeOverrides and generateSetupStep).
func generateNodeJsSetupStepForWorkflowWithPins(input engineInput, pins actionPinServices) GitHubActionStep {
	data := pins.settings(input)
	return workflowyaml.EngineStep(nodeSetupStep(resolveNodeSetupActionRefWithPins(data, pins), resolveNodeSetupVersion(data)))
}

// rewriteNodeSetupStep returns a copy of step with its action and version overrides.
func rewriteNodeSetupStep(step installStep, actionRef, version string) installStep {
	if strings.IndexFunc(version, unicode.IsControl) >= 0 {
		version = ""
	}
	if actionRef == "" && version == "" {
		return step
	}
	if node, ok := step.typed.(actions.ActionStep); ok {
		if actionRef != "" {
			node.Uses = actionRef
		}
		if version != "" {
			node.With = maps.Clone(node.With)
			node.SetWith("node-version", actions.Literal(version))
		}
		step.typed = node
		return step
	}
	// Public engine steps can carry their own conditions and additional inputs.
	// Only replace the two overridden fields, using the same renderer as setup.
	ref := actionRef
	if ref == "" {
		ref = getActionPin("actions/setup-node")
	}
	rewritten := slices.Clone(step.lines)
	for _, field := range workflowyaml.EngineStep(nodeSetupStep(ref, version)) {
		key, _, found := strings.Cut(strings.TrimSpace(field), ":")
		replace := key == "uses" && actionRef != "" || key == "node-version" && version != ""
		if !found || !replace {
			continue
		}
		for i, line := range rewritten {
			trimmed := strings.TrimLeft(line, " ")
			if strings.HasPrefix(trimmed, key+":") {
				rewritten[i] = line[:len(line)-len(trimmed)] + strings.TrimSpace(field)
			}
		}
	}
	step.lines = rewritten
	return step
}

// By default, npm install scripts are disabled to prevent pre/post install
// scripts from executing (supply chain security). Pass runInstallScripts=true to allow scripts.
// By default, a 3-day npm dependency cooldown is enabled via NPM_CONFIG_MIN_RELEASE_AGE.
// Pass cooldownEnabled=false to disable it.
// Parameters:
//   - packageName: The npm package name (e.g., "@anthropic-ai/claude-code")
//   - version: The package version to install
//   - stepName: The name to display for the install step (e.g., "Install Claude Code CLI")
//   - cacheKeyPrefix: The prefix for the cache key (unused, kept for API compatibility)
//   - options.IncludeNodeSetup: If true, includes Node.js setup step before npm install
//   - options.RunInstallScripts: If true, allow pre/post install scripts
//   - options.CooldownEnabled: If true, apply a default 3-day npm release-age cooldown
//
// Returns steps for installing the npm package (optionally with Node.js setup)
func GenerateNpmInstallSteps(packageName, version, stepName, cacheKeyPrefix string, options NPMInstallOptions) []GitHubActionStep {
	scopeOptions := options
	scopeOptions.IsGlobal = true
	return GenerateNpmInstallStepsWithScope(packageName, version, stepName, cacheKeyPrefix, scopeOptions)
}

// BuildStandardNpmEngineInstallSteps honors engine.cooldown, defaulting to three days.
func BuildStandardNpmEngineInstallSteps(packageName, defaultVersion, stepName, cacheKeyPrefix string, workflowData *WorkflowData) []GitHubActionStep {
	return buildStandardNpmEngineInstallSteps(packageName, defaultVersion, stepName, cacheKeyPrefix, workflowData, true).actions()
}

func buildStandardNpmEngineInstallSteps(
	packageName string,
	defaultVersion string,
	stepName string,
	cacheKeyPrefix string,
	input engineInput,
	cooldownEnabled bool,
	pins ...actionPinServices,
) installation {
	workflowData := engineSettings(input)
	var activePins actionPinServices
	if len(pins) > 0 {
		activePins = pins[0]
	}
	nodejsLog.Printf("Building npm engine install steps: package=%s, version=%s", packageName, defaultVersion)
	days := 0
	var configuredDays *int
	if cooldownEnabled {
		days = resolveEngineCooldownDays(workflowData)
		configuredDays = &days
	}

	// Use version from engine config if provided, otherwise default to pinned version
	version := defaultVersion
	if workflowData.EngineConfig() != nil && workflowData.EngineConfig().Version != "" {
		version = workflowData.EngineConfig().Version
		nodejsLog.Printf("Using engine config version: %s", version)
	}

	// Add npm package installation steps (includes Node.js setup)
	// Always pass false for runInstallScripts: engine CLI installs must never run
	// pre/post install scripts regardless of the workflow's run-install-scripts setting.
	// This is a supply chain security requirement for the engine binary itself.
	steps := npmInstallation(
		packageName,
		version,
		stepName,
		NPMInstallOptions{
			IsGlobal:          true,
			RunInstallScripts: false,
			CooldownEnabled:   cooldownEnabled,
			CooldownDays:      configuredDays,
		},
	)
	node := nodeSetupStep(resolveNodeSetupActionRefWithPins(input, activePins), resolveNodeSetupVersion(input))
	steps = append(installation{{kind: installNode, typed: node}}, steps...)
	if isNVXRuntime(workflowData) {
		steps = append(steps, microVMNpmCLIInstallStep(
			packageName, version, stepName+" in microVM path", cacheKeyPrefix, false, cooldownEnabled, days,
		))
	}
	return steps
}

// BuildNpmEngineInstallStepsWithAWF injects an AWF installation step between the Node.js
// setup step and the CLI install steps when the firewall is enabled. This eliminates the
// duplicated AWF-injection pattern shared by npm-based engines. It never stages Copilot CLI.
//
// npmSteps may start with a Node.js setup step, followed by CLI installation steps.
// The Copilot installer starts directly with its CLI installation step.
//
// Parameters:
//   - npmSteps: Pre-computed npm installation steps (from BuildStandardNpmEngineInstallSteps
//     or generateCopilotInstallerSteps)
//   - workflowData: The workflow data (used to determine firewall configuration)
//
// Returns:
//   - []GitHubActionStep: First npm step, AWF (if enabled), remaining npm steps
func BuildNpmEngineInstallStepsWithAWF(npmSteps []GitHubActionStep, workflowData *WorkflowData) []GitHubActionStep {
	return buildNpmEngineInstallStepsWithAWF(acceptInstallation(npmSteps), workflowData, false, actionPinServices{}).actions()
}

func buildNpmEngineInstallStepsWithAWF(npmSteps installation, input engineInput, stageCopilotCLI bool, pins actionPinServices) installation {
	workflowData := engineSettings(input)
	var steps installation

	if len(npmSteps) > 0 {
		firstStep := npmSteps[0]
		if firstStep.kind == installNode {
			firstStep = rewriteNodeSetupStep(firstStep, resolveNodeSetupActionRefWithPins(input, pins), resolveNodeSetupVersion(workflowData))
		}
		steps = append(steps, firstStep)
	}

	steps = appendAWFInstallationSteps(steps, workflowData, true)

	if len(npmSteps) > 1 {
		steps = append(steps, npmSteps[1:]...) // CLI installation and subsequent steps
	}

	// Copy Copilot CLI to daemon-visible path for ARC/DinD.
	// With --rootless, the binary is already at ${RUNNER_TEMP}/gh-aw/bin/copilot;
	// otherwise it is at /usr/local/bin/copilot.
	// On ARC/DinD, the AWF command references ${RUNNER_TEMP}/gh-aw/bin/copilot which is
	// daemon-visible, so copy only when the installed CLI is a different file.
	if stageCopilotCLI && runFirewallEnabled(workflowData) && isArcDindTopology(workflowData) {
		copyStep := actions.RunStep{StepOptions: actions.StepOptions{Name: "Copy Copilot CLI to daemon-visible path"}, Run: `mkdir -p "${RUNNER_TEMP}/gh-aw/bin"
COPILOT_SRC="$(command -v copilot)"
COPILOT_DST="${RUNNER_TEMP}/gh-aw/bin/copilot"
[[ "$COPILOT_SRC" -ef "$COPILOT_DST" ]] || cp "$COPILOT_SRC" "$COPILOT_DST"
chmod +x "$COPILOT_DST"
`}
		steps = append(steps, installStep{typed: copyStep})
	}

	return steps
}

func installCommandStep(name, command string, env map[string]string) installStep {
	step := actions.RunStep{Run: strings.TrimRight(command, "\n") + "\n"}
	step.Name = name
	for _, key := range sliceutil.SortedKeys(env) {
		setEngineStepEnv(&step, key, env[key])
	}
	if strings.Contains(command, "${{") {
		// Authored installation scripts retain their original shell syntax.
		fields := map[string]any{"name": name, "run": step.Run}
		if len(env) > 0 {
			values := make(map[string]any, len(env))
			for key, value := range env {
				values[key] = value
			}
			fields["env"] = values
		}
		return installStep{lines: workflowyaml.EngineStep(actions.AuthoredStep(fields))}
	}
	return installStep{typed: step}
}

func appendAWFInstallationSteps(steps installation, workflowData *EngineRun, includeCompose bool) installation {
	if !runFirewallEnabled(workflowData) {
		return steps
	}

	firewallConfig := getFirewallConfig(workflowData)
	awfVersion := ""
	if firewallConfig != nil {
		awfVersion = firewallConfig.Version
	}

	steps = appendCloudHypervisorSetupSteps(steps, workflowData)
	steps = append(steps, generateAWFInstallationStepForWorkflow(awfVersion, workflowData)...)

	// Install Docker Compose plugin for ARC/DinD runners where it may not be pre-installed.
	if includeCompose && isArcDindTopology(workflowData) {
		steps = append(steps, installStep{typed: generateDockerComposeInstallStep()})
	}
	return steps
}

// GetNpmBinPathSetup returns a simple shell command that adds hostedtoolcache bin directories
// to PATH. This is specifically for npm-installed CLIs (like Claude, Codex, and the Copilot
// driver) that need to find their binaries installed via `npm install -g` or via
// `actions/setup-node`.
//
// Unlike GetHostedToolcachePathSetup(), this does NOT use GH_AW_TOOL_BINS because AWF's
// native chroot mode already handles tool-specific paths (GOROOT, JAVA_HOME, etc.) via
// AWF_HOST_PATH and the entrypoint.sh script. This function only adds the generic
// hostedtoolcache bin directories for npm packages.
//
// RUNNER_TOOL_CACHE is required because the Actions runner populates it from the
// runner tool_cache context. The generated command does not guess fallback paths.
//
// Returns:
//   - string: A shell command that exports PATH with hostedtoolcache bin directories appended
func GetNpmBinPathSetup() string {
	// Find all bin directories in hostedtoolcache (Node.js, Python, etc.)
	// This finds paths like /opt/hostedtoolcache/node/22.13.0/x64/bin
	// or whatever path the runner exposes through RUNNER_TOOL_CACHE.
	//
	// After the find, re-prepend GOROOT/bin if set. The find returns directories
	// alphabetically, so go/1.23.12 shadows go/1.25.0. Re-prepending GOROOT/bin
	// ensures the Go version set by actions/setup-go takes precedence.
	// AWF's entrypoint.sh exports GOROOT before the user command runs.
	//
	// Re-prepend ERLANG_HOME/bin if set. erlef/setup-beam installs OTP to
	// ${RUNNER_TEMP}/.setup-beam/otp/ via core.addPath(), which is not under
	// RUNNER_TOOL_CACHE and therefore missed by the find above. ERLANG_HOME is
	// captured by the elixir runtime capture step and exported to GITHUB_ENV,
	// making it available inside the AWF container. Without this, mix commands
	// fail because Elixir tries to exec erl which is not found via the find.
	return `: "${RUNNER_TOOL_CACHE:?RUNNER_TOOL_CACHE must be set}"; GH_AW_TOOL_CACHE="$RUNNER_TOOL_CACHE"; GH_AW_TOOL_BINS="$(find "$GH_AW_TOOL_CACHE" -maxdepth 5 -type d -name bin 2>/dev/null | tr "\n" ":")"; GH_AW_TOOL_BINS="${GH_AW_TOOL_BINS%:}"; export PATH="$PATH${GH_AW_TOOL_BINS:+:}$GH_AW_TOOL_BINS"; [ -n "$GOROOT" ] && export PATH="$GOROOT/bin:$PATH" || true; [ -n "$ERLANG_HOME" ] && export PATH="$ERLANG_HOME/bin:$PATH" || true`
}

// GenerateMicroVMNpmCLIInstallStep installs an npm CLI into a runner path that is
// mounted by Cloud Hypervisor or exported through the NVX workspace, then creates a
// stable bin/ symlink from
// ${RUNNER_TEMP}/gh-aw/engine-cli/bin/<command> to the package's node_modules/.bin entry.
func GenerateMicroVMNpmCLIInstallStep(packageName, version, stepName, commandName string, runInstallScripts bool, cooldownEnabled bool, days int) GitHubActionStep {
	return workflowyaml.EngineStep(microVMNpmCLIInstallStep(packageName, version, stepName, commandName, runInstallScripts, cooldownEnabled, days).typed)
}

func microVMNpmCLIInstallStep(packageName, version, stepName, commandName string, runInstallScripts bool, cooldownEnabled bool, days int) installStep {
	ignoreScriptsFlag := "--ignore-scripts "
	if runInstallScripts {
		ignoreScriptsFlag = ""
	}

	var step actions.RunStep
	step.Name = stepName
	version = npmInstallVersion(&step, version)
	if cooldownEnabled {
		step.SetEnv("NPM_CONFIG_MIN_RELEASE_AGE", actions.Literal(strconv.Itoa(days)))
	}
	step.Run = fmt.Sprintf(`mkdir -p "${RUNNER_TEMP}/gh-aw/engine-cli/bin"
npm install %s--prefix "${RUNNER_TEMP}/gh-aw/engine-cli" %s@%s
ln -sf "../node_modules/.bin/%s" "${RUNNER_TEMP}/gh-aw/engine-cli/bin/%s"
`, ignoreScriptsFlag, packageName, version, commandName, commandName)
	return installStep{typed: step}
}

func npmInstallVersion(step *actions.RunStep, version string) string {
	if !conditions.ExpressionPattern.MatchString(version) {
		return shellEscapeArg(version)
	}
	// Keep workflow expressions out of the shell source.
	step.SetEnv("ENGINE_VERSION", actions.Literal(version))
	return `"${ENGINE_VERSION}"`
}

// GetMicroVMNpmCLIPathSetup returns the PATH export needed for npm CLIs that were
// staged into ${RUNNER_TEMP}/gh-aw/engine-cli/bin for microVM runs.
func GetMicroVMNpmCLIPathSetup(workflowData *EngineRun) string {
	if !isCloudHypervisorRuntime(workflowData) && !isNVXRuntime(workflowData) {
		return ""
	}
	return `export PATH="${RUNNER_TEMP}/gh-aw/engine-cli/bin:$PATH"`
}

// GenerateNpmInstallStepsWithScope generates npm installation steps with control over global vs local installation.
// By default, npm install scripts are disabled to prevent pre/post install
// scripts from executing (supply chain security). Pass options.RunInstallScripts=true to allow scripts.
func GenerateNpmInstallStepsWithScope(packageName, version, stepName, cacheKeyPrefix string, options NPMInstallOptions) []GitHubActionStep {
	return npmInstallation(packageName, version, stepName, options).actions()
}

func npmInstallation(packageName, version, stepName string, options NPMInstallOptions) installation {
	nodejsLog.Printf("Generating npm install steps: package=%s, version=%s, includeNodeSetup=%v, isGlobal=%v, runInstallScripts=%v", packageName, version, options.IncludeNodeSetup, options.IsGlobal, options.RunInstallScripts)

	var steps installation

	// Add Node.js setup if requested
	if options.IncludeNodeSetup {
		nodejsLog.Print("Including Node.js setup step")
		steps = append(steps, nodeInstallation(nil, actionPinServices{}))
	}

	return append(steps, installStep{typed: npmInstallStep(packageName, version, stepName, options)})
}

func npmInstallStep(packageName, version, stepName string, options NPMInstallOptions) actions.RunStep {
	days, cooldownEnabled := npmInstallCooldownDays(options)
	globalFlag := ""
	if options.IsGlobal {
		globalFlag = "-g "
	}

	// Keep global commands in the scanner's pinned-install form without removing
	// lifecycle-script protection. Local installs retain the explicit flag.
	ignoreScriptsFlag := "--ignore-scripts "
	ignoreScriptsEnv := options.IsGlobal && !options.RunInstallScripts
	if options.RunInstallScripts || ignoreScriptsEnv {
		ignoreScriptsFlag = ""
	}

	var step actions.RunStep
	step.Name = stepName
	if ignoreScriptsEnv {
		step.SetEnv("NPM_CONFIG_IGNORE_SCRIPTS", actions.Literal("true"))
	}
	version = npmInstallVersion(&step, version)
	step.Run = fmt.Sprintf("npm install %s%s%s@%s", ignoreScriptsFlag, globalFlag, packageName, version)
	if cooldownEnabled {
		step.SetEnv("NPM_CONFIG_MIN_RELEASE_AGE", actions.Literal(strconv.Itoa(days)))
	}
	return step
}

func npmInstallCooldownDays(options NPMInstallOptions) (int, bool) {
	if options.CooldownDays != nil {
		return *options.CooldownDays, true
	}
	return npmDefaultCooldownDays, options.CooldownEnabled
}

// resolveRuntimeCooldown returns whether runtime-associated dependency installs should apply
// the default release-age cooldown. Defaults to true; runtimes.<id>.cooldown: false disables it.
func resolveRuntimeCooldown(workflowData *WorkflowData, runtimeID string) bool {
	if workflowData == nil {
		return true
	}

	settings := workflowData.Runtimes
	if cooldown := settings.Main[runtimeID].Cooldown; cooldown != nil {
		return *cooldown
	}
	cooldown := settings.Merged[runtimeID].Cooldown
	return cooldown == nil || *cooldown
}
