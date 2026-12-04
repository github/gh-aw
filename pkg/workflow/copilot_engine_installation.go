// This file provides Copilot engine installation logic.
//
// This file contains functions for generating GitHub Actions steps to install
// the GitHub Copilot CLI and related sandbox infrastructure (AWF or SRT).
//
// Installation includes:
//  1. Secret validation (COPILOT_GITHUB_TOKEN) — runs in the activation job
//  2. Sandbox installation (SRT or AWF, if needed)
//  3. Copilot CLI installation
//
// The installation strategy differs based on sandbox mode:
//   - Standard mode: Global installation using official installer script
//   - SRT mode: Local npm installation for offline compatibility
//   - AWF mode: Global installation + AWF binary

package workflow

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var copilotInstallLog = logger.New("workflow:copilot_engine_installation")

type copilotSDKInstallSpec struct {
	runtimeID string
	stepName  string
	command   string
	npm       *copilotSDKNPMProject
	// runLines, if non-empty, generates a "run: |" multiline step instead of "run: <command>".
	runLines []string
}

const workspaceCommandPrefix = `cd "${GITHUB_WORKSPACE}" && `
const copilotSDKPythonTargetDir = `${GITHUB_WORKSPACE}/.gh-aw/copilot-sdk/python`

// inlineMavenVersion is the pinned Maven version used to bootstrap Maven for inline Java drivers
// on runners that don't have it pre-installed (e.g. self-hosted). GitHub-hosted runners already
// have Maven, so the bootstrap is a no-op there. The binary is fetched from repo.maven.apache.org
// which is already in the Java ecosystem firewall allowlist.
const inlineMavenVersion = "3.9.9"

// getWorkspaceCommandPrefixFor returns the shell cd prefix for engine command generation.
// When engine.cwd is configured it returns a prefix that changes to ${GH_AW_ENGINE_CWD}
// (set as an env var by applyEngineCwdEnv). When engine.cwd is not configured it falls
// back to the default workspace prefix.
func getWorkspaceCommandPrefixFor(config *EngineConfig) string {
	if config != nil && config.Cwd != "" {
		return `cd "${GH_AW_ENGINE_CWD}" && `
	}
	return workspaceCommandPrefix
}

// GetSecretValidationStep returns the secret validation step for the Copilot engine.
// Returns an empty step if:
//   - permissions.copilot-requests is set to write (uses GitHub Actions token instead), or
//   - COPILOT_PROVIDER_BASE_URL, COPILOT_PROVIDER_API_KEY, or COPILOT_PROVIDER_BEARER_TOKEN is set to a non-empty value in engine.env
//     (BYOK mode — the external provider handles authentication, so COPILOT_GITHUB_TOKEN
//     is not required for model routing).
func (e *CopilotEngine) GetSecretValidationStep(workflowData *WorkflowData) GitHubActionStep {
	provider := e.ResolveLLMProvider(workflowData)
	return BuildEngineSecretValidationStep(workflowData, EngineSecretValidationConfig{
		SecretNames: llmProviderSecretNames(provider),
		EngineName:  "GitHub Copilot CLI",
		DocsURL:     llmProviderDocsURL(provider),
		Skip: func(workflowData *WorkflowData) bool {
			if provider == LLMProviderGitHub && hasCopilotRequestsWritePermission(workflowData) {
				copilotInstallLog.Print("Skipping secret validation step: permissions.copilot-requests=write enabled, using GitHub Actions token")
				return true
			}
			if engineEnvHasNonEmptyValue(workflowData, constants.CopilotProviderBaseURL) ||
				engineEnvHasNonEmptyValue(workflowData, constants.CopilotProviderAPIKey) ||
				engineEnvHasNonEmptyValue(workflowData, constants.CopilotProviderBearerToken) {
				copilotInstallLog.Print("Skipping COPILOT_GITHUB_TOKEN validation: BYOK provider credentials are configured")
				return true
			}
			return false
		},
	})
}

// GetSecretFailureMessage returns a Copilot-specific guidance message shown in the agentic
// failure issue when the COPILOT_GITHUB_TOKEN secret validation step fails. The message
// explains the permissions: copilot-requests: write alternative that avoids the need for a
// personal access token when an organization Copilot subscription is available.
//
// When the workflow uses a non-GitHub provider (engine.model-provider: openai or anthropic),
// the copilot-requests: write permission does not apply and an empty string is returned instead.
func (e *CopilotEngine) GetSecretFailureMessage(workflowData *WorkflowData) string {
	if e.ResolveLLMProvider(workflowData) != LLMProviderGitHub {
		return ""
	}
	return "**Alternative**: If your organization has a Copilot subscription, you can avoid the need for a personal access token by adding a top-level `permissions` block to your workflow file. " +
		"This enables Copilot inference through the org using the built-in GitHub Actions token.\n" +
		"\n```yaml\npermissions:\n  copilot-requests: write\n```\n" +
		"\nSee: https://github.github.com/gh-aw/reference/engines/#github-copilot-default"
}

// GetInstallationSteps generates the complete installation workflow for Copilot CLI.
// This includes Node.js setup, sandbox installation (SRT or AWF), and Copilot CLI installation.
// Secret validation is handled separately in the activation job via GetSecretValidationStep.
// The generated steps include Copilot CLI installation and sandbox installation
// (AWF, if needed).
//
// If a custom command is specified in the engine configuration, this function skips
// standard Copilot CLI installation. When firewall is enabled, it still returns AWF
// runtime installation steps required for harness execution.
func (e *CopilotEngine) GetInstallationSteps(workflowData *WorkflowData) []GitHubActionStep {
	copilotInstallLog.Printf("Generating installation steps for Copilot engine: workflow=%s", workflowData.Name)
	inlineDriverWriteStep := buildInlineCopilotSDKDriverWriteStep(workflowData)
	sdkInstallStep := buildCopilotSDKInstallStep(workflowData)

	// Skip standard Copilot CLI installation if custom command is specified.
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Command != "" {
		return getCustomCopilotCommandInstallationSteps(workflowData, inlineDriverWriteStep, sdkInstallStep)
	}

	// Keep EngineConfig unchanged so detection/eval clones resolve the same default.
	// The shared installer generator binds an omitted version to the compiler's
	// reviewed default version and checksum instead of resolving it at runtime.
	copilotVersion := ""
	checksumsSHA256 := ""
	if workflowData.EngineConfig != nil {
		copilotVersion = workflowData.EngineConfig.Version
		checksumsSHA256 = workflowData.EngineConfig.ChecksumsSHA256
		if copilotVersion != "" {
			copilotInstallLog.Printf("Using engine.version for Copilot CLI installation: %s", copilotVersion)
		}
	}
	if copilotVersion == "" && checksumsSHA256 == "" && usesDefaultCopilotSDKNPM(workflowData) {
		copilotVersion = string(constants.DefaultCopilotSDKNPMCLIVersion)
		checksumsSHA256 = constants.DefaultCopilotSDKNPMCLIChecksumsSHA256
	}

	// Use the installer script for global installation
	copilotInstallLog.Print("Using new installer script for Copilot installation")
	// Unprivileged native runners and ARC/DinD runners may not have sudo.
	// Pass --rootless so the script installs to ${RUNNER_TEMP}/gh-aw/bin without sudo.
	// The "Copy Copilot CLI to daemon-visible path" step in nodejs.go only copies
	// when the CLI is not already at the daemon-visible destination where AWF expects it.
	rootless := useRootlessCLIInstallation(workflowData)
	compiledVersion := workflowData.CompiledVersion
	npmSteps := generateCopilotInstallerSteps(copilotVersion, "Install GitHub Copilot CLI", rootless, compiledVersion, string(constants.CopilotSessionIDMinVersion), getNVXGuestLibc(workflowData), checksumsSHA256, resolveEngineCooldownDays(workflowData))
	if len(inlineDriverWriteStep) > 0 {
		npmSteps = append(npmSteps, inlineDriverWriteStep)
	}
	if len(sdkInstallStep) > 0 {
		npmSteps = append(npmSteps, sdkInstallStep)
	}
	steps := buildNpmEngineInstallStepsWithAWF(npmSteps, workflowData, true)

	return appendCopilotLSPInstallSteps(steps, workflowData)
}

func getCustomCopilotCommandInstallationSteps(workflowData *WorkflowData, inlineDriverWriteStep, sdkInstallStep GitHubActionStep) []GitHubActionStep {
	var steps []GitHubActionStep
	if len(inlineDriverWriteStep) > 0 {
		steps = append(steps, inlineDriverWriteStep)
	}
	if len(sdkInstallStep) > 0 {
		steps = append(steps, sdkInstallStep)
	}

	if isFirewallEnabled(workflowData) {
		copilotInstallLog.Printf("Skipping Copilot CLI installation: custom command specified (%s); keeping AWF runtime installation because firewall is enabled", workflowData.EngineConfig.Command)
		return appendCopilotLSPInstallSteps(buildNpmEngineInstallStepsWithAWF(steps, workflowData, false), workflowData)
	}
	if len(sdkInstallStep) > 0 {
		copilotInstallLog.Printf("Skipping Copilot CLI installation: custom command specified (%s); keeping Copilot SDK install step", workflowData.EngineConfig.Command)
	} else {
		copilotInstallLog.Printf("Skipping installation steps: custom command specified (%s)", workflowData.EngineConfig.Command)
	}
	return appendCopilotLSPInstallSteps(steps, workflowData)
}

func appendCopilotLSPInstallSteps(steps []GitHubActionStep, workflowData *WorkflowData) []GitHubActionStep {
	if workflowData == nil {
		return steps
	}
	manager := NewLSPManager(workflowData.LSP)
	lspSteps := manager.GenerateInstallSteps(workflowData)
	if len(lspSteps) == 0 {
		return steps
	}
	copilotInstallLog.Printf("Adding %d LSP dependency installation step(s)", len(lspSteps))
	return append(steps, lspSteps...)
}

func buildCopilotSDKInstallStep(workflowData *WorkflowData) GitHubActionStep {
	spec := selectCopilotSDKInstallSpec(workflowData)
	if spec.stepName == "" {
		return nil
	}
	copilotInstallLog.Printf("copilot-sdk enabled; runtime=%s", spec.runtimeID)
	return specToInstallStep(spec)
}

func usesDefaultCopilotSDKNPM(data *WorkflowData) bool {
	if data.EngineConfig == nil || data.EngineConfig.Command != "" {
		return false
	}
	project := selectCopilotSDKInstallSpec(data).npm
	return project != nil && (project.version == "" || project.version == string(constants.DefaultCopilotSDKNPMVersion))
}

func selectCopilotSDKInstallSpec(workflowData *WorkflowData) copilotSDKInstallSpec {
	if workflowData == nil || workflowData.EngineConfig == nil || !workflowData.EngineConfig.CopilotSDK {
		return copilotSDKInstallSpec{}
	}
	spec := selectDefaultCopilotSDKInstallSpec(workflowData)
	if pin := workflowData.EngineConfig.CopilotSDKPin; pin != nil && spec.npm != nil {
		if !pin.valid() {
			return copilotSDKInstallSpec{
				stepName: spec.stepName,
				command:  `echo "::error::Invalid engine.copilot-sdk version or sha256" >&2; exit 1`,
			}
		}
		spec.npm = &copilotSDKNPMProject{variant: spec.npm.variant, digest: pin.SHA256, version: pin.Version}
	}
	return spec
}

func selectDefaultCopilotSDKInstallSpec(workflowData *WorkflowData) copilotSDKInstallSpec {
	if inlineRuntimeID := copilotSDKInlineDriverRuntimeID(workflowData); inlineRuntimeID != "" {
		return getInlineCopilotSDKInstallSpec(inlineRuntimeID)
	}
	// When a custom SDK driver is configured without a custom engine command, use the driver's
	// file extension to determine which language SDK to install. This ensures the correct SDK
	// package manager command is generated (e.g., pip for .py drivers, ruby/gem for .rb drivers).
	command := workflowData.EngineConfig.Command
	if command == "" && workflowData.EngineConfig.Driver != "" {
		command = sdkDriverInstallCommand(workflowData.EngineConfig.Driver)
	}
	return getCopilotSDKInstallSpec(command)
}

// specToInstallStep converts a copilotSDKInstallSpec into a GitHubActionStep.
// When the spec has runLines set it emits a "run: |" multi-line block; otherwise
// it emits a single "run: <command>" line.
func specToInstallStep(spec copilotSDKInstallSpec) GitHubActionStep {
	if spec.npm != nil {
		return GitHubActionStep{
			"      - name: " + spec.stepName,
			"        shell: bash",
			"        run: " + spec.npm.installCommand(),
		}
	}
	if len(spec.runLines) > 0 {
		step := GitHubActionStep{
			"      - name: " + spec.stepName,
			"        run: |",
		}
		for _, line := range spec.runLines {
			step = append(step, "          "+line)
		}
		return step
	}
	return GitHubActionStep{
		"      - name: " + spec.stepName,
		"        run: " + spec.command,
	}
}

// sdkDriverInstallCommand returns a synthetic command string for the given driver filename
// that can be passed to getCopilotSDKInstallSpec/detectRuntimeFromCopilotCommand to select
// the correct SDK package manager. Python and Ruby extensions need special handling;
// JS, TypeScript, and arbitrary commands (no extension) fall back to the Node.js default.
// TypeScript uses Node.js native support (Node 24+) so no extra toolchain install is needed.
func sdkDriverInstallCommand(driverName string) string {
	ext := strings.ToLower(filepath.Ext(driverName))
	switch ext {
	case ".py":
		return "python3 " + driverName
	case ".rb":
		return "ruby " + driverName
	default:
		// .js/.cjs/.mjs, .ts/.mts, and no-extension (arbitrary commands) default to Node.js.
		return ""
	}
}

func getCopilotSDKInstallSpec(command string) copilotSDKInstallSpec {
	runtimeID := detectRuntimeFromCopilotCommand(command)
	version := string(constants.DefaultCopilotSDKVersion)

	spec := copilotSDKInstallSpec{
		runtimeID: runtimeID,
		stepName:  "Install GitHub Copilot SDK (Node.js)",
	}

	switch runtimeID {
	case "python":
		spec.stepName = "Install GitHub Copilot SDK (Python)"
		spec.command = workspaceCommandPrefix + fmt.Sprintf(
			`mkdir -p "%[1]s" && python3 -m pip install --disable-pip-version-check --target "%[1]s" github-copilot-sdk==%[2]s`,
			copilotSDKPythonTargetDir,
			version,
		)
	case "typescript":
		spec.stepName = "Install GitHub Copilot SDK (TypeScript)"
		spec.npm = copilotSDKTypeScriptProject
	case "go":
		spec.stepName = "Install GitHub Copilot SDK (Go)"
		spec.command = workspaceCommandPrefix + "go get github.com/github/copilot-sdk/go@v" + version
	case "rust":
		spec.stepName = "Install GitHub Copilot SDK (Rust)"
		spec.command = workspaceCommandPrefix + "cargo add github-copilot-sdk@" + version
	case "dotnet":
		spec.stepName = "Install GitHub Copilot SDK (.NET)"
		spec.command = workspaceCommandPrefix + "dotnet add package GitHub.Copilot.SDK --version " + version
	case "java":
		spec.stepName = "Install GitHub Copilot SDK (Java)"
		spec.command = workspaceCommandPrefix + "mvn -q org.apache.maven.plugins:maven-dependency-plugin:3.8.1:get -Dartifact=com.github:copilot-sdk-java:" + version
	default:
		spec.npm = copilotSDKNodeProject
	}

	return spec
}

func getInlineCopilotSDKInstallSpec(runtimeID string) copilotSDKInstallSpec {
	version := string(constants.DefaultCopilotSDKVersion)

	spec := copilotSDKInstallSpec{
		runtimeID: runtimeID,
		stepName:  "Install GitHub Copilot SDK (Node.js)",
	}

	switch runtimeID {
	case "python":
		spec.stepName = "Install GitHub Copilot SDK (Python)"
		spec.command = workspaceCommandPrefix + fmt.Sprintf(
			`mkdir -p "%[1]s" && python3 -m pip install --disable-pip-version-check --target "%[1]s" github-copilot-sdk==%[2]s`,
			copilotSDKPythonTargetDir,
			version,
		)
	case "go":
		spec.stepName = "Install GitHub Copilot SDK (Go)"
		// Fetch the SDK and compile the driver to a binary in one step.
		// Using a pre-compiled binary eliminates per-invocation `go run` recompilation
		// and removes the Go toolchain requirement from the agent's runtime path.
		goSrcFile := inlineCopilotSDKDriverGoPath[strings.LastIndex(inlineCopilotSDKDriverGoPath, "/")+1:]
		goBinFile := inlineCopilotSDKDriverGoBinPath[strings.LastIndex(inlineCopilotSDKDriverGoBinPath, "/")+1:]
		spec.command = fmt.Sprintf(
			`mkdir -p "${GITHUB_WORKSPACE}/%[1]s" && cd "${GITHUB_WORKSPACE}/%[1]s" && go get github.com/github/copilot-sdk/go@v%[2]s && go build -o "%[4]s" "./%[3]s"`,
			inlineCopilotSDKDriverDir,
			version,
			goSrcFile,
			goBinFile,
		)
	case "java":
		spec.stepName = "Install GitHub Copilot SDK (Java)"
		classpathFile := inlineCopilotSDKDriverJavaClassPath[strings.LastIndex(inlineCopilotSDKDriverJavaClassPath, "/")+1:]
		spec.runLines = []string{
			`# Bootstrap Maven if not already available (e.g. self-hosted runners).`,
			`# GitHub-hosted runners have Maven pre-installed; this is a no-op there.`,
			`if ! command -v mvn >/dev/null 2>&1; then`,
			`  MAVEN_HOME="${RUNNER_TEMP:-/tmp}/apache-maven-` + inlineMavenVersion + `"`,
			`  if [ ! -d "${MAVEN_HOME}" ]; then`,
			`    curl -fsSL "https://repo.maven.apache.org/maven2/org/apache/maven/apache-maven/` + inlineMavenVersion + `/apache-maven-` + inlineMavenVersion + `-bin.tar.gz" \`,
			`      | tar -xzf - -C "${RUNNER_TEMP:-/tmp}"`,
			`  fi`,
			`  export PATH="${MAVEN_HOME}/bin:${PATH}"`,
			`fi`,
			fmt.Sprintf(`cd "${GITHUB_WORKSPACE}/%s" && mvn -q dependency:build-classpath -Dmdep.outputFile="%s"`,
				inlineCopilotSDKDriverDir,
				classpathFile,
			),
		}
	default:
		spec.npm = copilotSDKNodeProject
	}

	return spec
}

func detectRuntimeFromCopilotCommand(command string) string {
	token := firstCommandToken(command)
	if token == "" {
		return "node"
	}

	runtime, found := commandToRuntime[token]
	if found && runtime.ID != "" {
		return runtime.ID
	}

	switch token {
	case "ts-node":
		return "typescript"
	case "cargo", "rustc":
		return "rust"
	case "mvnw":
		return "java"
	}
	return "node"
}

func firstCommandToken(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	token := ""
	for _, field := range fields {
		token = normalizeCommandToken(field)
		break
	}
	if token != "env" {
		return token
	}
	// Shell-form commands sometimes start with `env` wrappers:
	//   env FOO=bar python app.py
	// Skip env assignments/flags and return the first executable token.
	for _, field := range fields[1:] {
		if strings.Contains(field, "=") || strings.HasPrefix(field, "-") {
			continue
		}
		return normalizeCommandToken(field)
	}
	return ""
}

func normalizeCommandToken(token string) string {
	trimmed := strings.Trim(token, `"'`)
	if trimmed == "" {
		return ""
	}
	return strings.ToLower(filepath.Base(trimmed))
}

// generateAWFInstallationStep creates a GitHub Actions step to install the AWF binary
// with SHA256 checksum verification to protect against supply chain attacks.
//
// The installation logic is implemented in a separate shell script (install_awf_binary.sh)
// which downloads the binary directly from GitHub releases, verifies its checksum against
// the official checksums.txt file, and installs it. This approach:
// - Eliminates trust in the installer script itself
// - Provides full transparency of the installation process
// - Protects against tampered or compromised installer scripts
// - Verifies the binary integrity before execution
//
// If a custom command is specified in the agent config, the installation is skipped
// as the custom command replaces the AWF binary.
func generateAWFInstallationStep(version string, agentConfig *AgentSandboxConfig) GitHubActionStep {
	// If custom command is specified, skip installation (command replaces binary)
	if agentConfig != nil && agentConfig.Command != "" {
		copilotInstallLog.Print("Skipping AWF binary installation (custom command specified)")
		// Return empty step - custom command will be used in execution
		return GitHubActionStep([]string{})
	}

	// Use default version for logging when not specified
	if version == "" {
		version = string(constants.DefaultFirewallVersion)
	}

	installCmd := "bash \"${RUNNER_TEMP}/gh-aw/actions/install_awf_binary.sh\" " + version
	if agentConfig != nil && agentConfig.ChecksumsSHA256 != "" {
		installCmd += " --checksums-sha256 " + agentConfig.ChecksumsSHA256
	}
	// Rootless runtime profiles run AWF as the runner user: pass --rootless so the
	// install script installs into $HOME/.local/{bin,lib/awf} (always writable, even on
	// standard GitHub-hosted runners where /usr/local is root-owned) and exports
	// $GITHUB_PATH so the bare awf invocation in later steps resolves correctly.
	//
	// Exceptions: the docker-sudo-iptables and cloud-hypervisor profiles use privileged
	// AWF invocations, so the binary must be installed to /usr/local/bin to be on
	// sudo's secure_path.
	if agentConfig != nil && !agentConfig.Disabled && resolveSandboxRuntimeProfile(agentConfig).Rootless {
		installCmd += " --rootless"
	}

	stepLines := []string{
		"      - name: Install AWF binary",
		"        run: " + installCmd,
	}

	return GitHubActionStep(stepLines)
}

// generateSandboxedRunAWFInstallationStep installs a native AWF executable in
// runner-temp storage that is not mounted into sandboxed steps. It deliberately
// does not add the private directory to PATH; callers use its absolute path.
func generateSandboxedRunAWFInstallationStep(version string, agentConfig *AgentSandboxConfig) GitHubActionStep {
	if version == "" {
		version = string(constants.DefaultFirewallVersion)
	}

	installCmd := "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin /bin/bash \"${RUNNER_TEMP}/gh-aw/actions/install_awf_binary.sh\" " + version
	if agentConfig != nil && agentConfig.ChecksumsSHA256 != "" {
		installCmd += " --checksums-sha256 " + agentConfig.ChecksumsSHA256
	}
	installCmd += " --rootless --sandboxed-run"

	step := GitHubActionStep{
		"      - name: Install AWF binary for sandboxed run steps",
		"        if: always()",
		"        shell: /bin/bash --noprofile --norc -e -o pipefail {0}",
		"        env:",
	}
	for _, name := range sandboxedRunStepHostStartupEnvVarNames {
		step = append(step, "          "+name+": ''")
	}
	return append(step,
		"        run: |",
		"          test ! -e \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\"",
		"          test ! -L \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\"",
		"          umask 077",
		"          mkdir \"$RUNNER_TEMP/gh-aw-sandboxed-run-events\"",
		"          "+installCmd,
	)
}

// Docker enclaves keep the orchestrator rootless and delegate storage operations
// only to the authenticated, version-matched upstream helper.
const dockerEnclaveHelperInstallerSHA = "cff7d304f9a3fa7240dda32a101aef1bf2dad828759f8d1ecddea22ea2798cb7"

func generateDockerEnclaveStorageHelperInstallStep(version string, agentConfig *AgentSandboxConfig) GitHubActionStep {
	if agentConfig != nil && agentConfig.Command != "" {
		return GitHubActionStep{}
	}
	if version == "" {
		version = string(constants.DefaultFirewallVersion)
	}
	version = "v" + strings.TrimPrefix(version, "v")
	if !versionAtLeast(version, string(constants.DefaultFirewallVersion), string(constants.AWFDockerEnclaveSetupMinVersion)) {
		return GitHubActionStep{}
	}
	step := GitHubActionStep{
		"      - name: Install authenticated Docker enclave storage helper",
		"        shell: bash",
		"        env:",
		"          AWF_HELPER_VERSION: " + version,
	}
	if agentConfig != nil && agentConfig.ChecksumsSHA256 != "" {
		step = append(step, "          AWF_HELPER_CHECKSUMS_SHA256: "+agentConfig.ChecksumsSHA256)
	}
	step = append(step, "        run: |")
	step = append(step, dockerEnclaveStorageHelperSetupLines()...)
	step = append(step, dockerEnclaveStorageHelperReleaseLines()...)
	step = append(step, dockerEnclaveStorageHelperInstallLines()...)
	step = append(step, dockerEnclaveStorageHelperProbeLines()...)
	return step
}

func dockerEnclaveStorageHelperSetupLines() []string {
	return []string{
		`          set -euo pipefail`,
		`          test "$(/usr/bin/id -u)" -ne 0`,
		`          test -x /usr/bin/python3`,
		`          test -x /usr/bin/sudo`,
		`          test -x /usr/sbin/visudo`,
		`          source "${RUNNER_TEMP}/gh-aw/actions/release_integrity.sh"`,
		`          checksums_sha256=$(release_artifact_sha256 github/gh-aw-firewall "$AWF_HELPER_VERSION" checksums.txt "${AWF_HELPER_CHECKSUMS_SHA256:-}")`,
		`          install_dir="${RUNNER_TEMP}/awf-helper-install-$$-${RANDOM}"`,
		`          mkdir -m 700 "$install_dir"`,
		`          installer_dir=""`,
		`          cleanup() {`,
		`            rm -f "$install_dir/checksums.txt" "$install_dir/enclave-storage-helper.py"`,
		`            rmdir "$install_dir"`,
		`            if [[ -n "$installer_dir" ]]; then /usr/bin/sudo -n /usr/bin/rm -rf -- "$installer_dir"; fi`,
		`          }`,
		`          trap cleanup EXIT`,
	}
}

func dockerEnclaveStorageHelperReleaseLines() []string {
	return []string{
		`          curl --proto '=https' --proto-redir '=https' -fsSL --retry 8 --retry-max-time 180 --connect-timeout 15 --max-time 60 \`,
		`            "https://github.com/github/gh-aw-firewall/releases/download/$AWF_HELPER_VERSION/checksums.txt" \`,
		`            -o "$install_dir/checksums.txt"`,
		`          verify_release_digest "$install_dir/checksums.txt" "$checksums_sha256"`,
		`          helper_sha256=$(awk '$2 == "enclave-storage-helper.py" { count++; digest = $1 } END { if (count != 1 || digest !~ /^[0-9a-f]{64}$/) exit 1; print digest }' "$install_dir/checksums.txt")`,
		`          curl --proto '=https' --proto-redir '=https' -fsSL --retry 8 --retry-max-time 180 --connect-timeout 15 --max-time 60 \`,
		`            "https://github.com/github/gh-aw-firewall/releases/download/$AWF_HELPER_VERSION/enclave-storage-helper.py" \`,
		`            -o "$install_dir/enclave-storage-helper.py"`,
		`          verify_release_digest "$install_dir/enclave-storage-helper.py" "$helper_sha256"`,
	}
}

func dockerEnclaveStorageHelperInstallLines() []string {
	return []string{
		`          installer_dir=$(/usr/bin/sudo -n /usr/bin/mktemp -d /var/lib/awf-helper-install.XXXXXX)`,
		`          [[ "$installer_dir" == /var/lib/awf-helper-install.* ]]`,
		`          installer_path="$installer_dir/install_awf_enclave_helper.py"`,
		`          /usr/bin/sudo -n /usr/bin/install -o root -g root -m 0500 -- "${RUNNER_TEMP}/gh-aw/actions/install_awf_enclave_helper.py" "$installer_path"`,
		`          installer_sha256=$(/usr/bin/sudo -n /usr/bin/sha256sum "$installer_path")`,
		`          [[ "${installer_sha256%% *}" == "` + dockerEnclaveHelperInstallerSHA + `" ]]`,
		`          runner_uid=$(/usr/bin/id -u)`,
		`          /usr/bin/env -i PATH=/usr/bin:/bin LANG=C LC_ALL=C /usr/bin/sudo -n -- /usr/bin/python3 -I "$installer_path" "$install_dir/checksums.txt" "$install_dir/enclave-storage-helper.py" "$checksums_sha256" "$helper_sha256" "${AWF_HELPER_VERSION#v}" "$runner_uid"`,
	}
}

func dockerEnclaveStorageHelperProbeLines() []string {
	return []string{
		`          /usr/bin/env -i PATH=/usr/bin:/bin LANG=C LC_ALL=C /usr/bin/sudo -n -- \`,
		`            /usr/bin/python3 -I /var/lib/awf/enclave-storage-helper.py probe "${AWF_HELPER_VERSION#v}" \`,
		`            | /usr/bin/python3 -I -c 'import json, os, sys; p = json.load(sys.stdin); assert p == {"version": sys.argv[1], "uid": os.getuid(), "maxBytes": 4 * 1024**3, "stateRoot": "/var/lib/awf/enclave-storage/" + str(os.getuid()) + "/host-state"}, p' "${AWF_HELPER_VERSION#v}"`,
	}
}

// generateDockerComposeInstallStep creates a step that installs the Docker Compose
// CLI plugin. ARC/DinD runners may not have Docker Compose pre-installed, but AWF
// requires it to orchestrate the squid-proxy, agent, and api-proxy containers.
func generateDockerComposeInstallStep() GitHubActionStep {
	return GitHubActionStep([]string{
		"      - name: Install Docker Compose plugin",
		"        shell: bash",
		"        run: |",
		`          set -euo pipefail`,
		`          export DOCKER_CONFIG="${DOCKER_CONFIG:-$HOME/.docker}"`,
		`          mkdir -p "$DOCKER_CONFIG/cli-plugins"`,
		`          arch="$(uname -m)"`,
		`          case "$arch" in x86_64|amd64) arch="x86_64"; digest="9040bd35b2cc0783ce6c5de491de7e52e24d4137dbfc5de8a524f718fc23556c" ;; aarch64|arm64) arch="aarch64"; digest="d1148609319706a57b755ff0f61d604a63a8cf57adb24c17535baa766ff14b4f" ;; *) echo "Unsupported architecture for docker compose plugin: $arch" >&2; exit 1 ;; esac`,
		`          download="$(mktemp)"`,
		`          trap 'rm -f "$download"' EXIT`,
		`          curl --proto '=https' --proto-redir '=https' -fsSL "https://github.com/docker/compose/releases/download/v2.36.2/docker-compose-linux-$arch" -o "$download"`,
		`          if command -v sha256sum >/dev/null 2>&1; then`,
		`            actual="$(sha256sum "$download")"`,
		`          elif command -v shasum >/dev/null 2>&1; then`,
		`            actual="$(shasum -a 256 "$download")"`,
		`          else`,
		`            echo "ERROR: No sha256sum or shasum found" >&2; exit 1`,
		`          fi`,
		`          if [[ "${actual%% *}" != "$digest" ]]; then`,
		`            echo "ERROR: Trusted SHA256 verification failed for Docker Compose; refusing installation" >&2; exit 1`,
		`          fi`,
		`          install -m 0755 "$download" "$DOCKER_CONFIG/cli-plugins/docker-compose"`,
		`          docker compose version`,
	})
}
