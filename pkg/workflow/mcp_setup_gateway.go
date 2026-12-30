package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/setutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
	"github.com/github/gh-aw/pkg/workflow/feature/sandbox"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
	"github.com/github/gh-aw/pkg/workflow/mcpconfig"
)

const mcpGatewayCustomEnvNamesVar = "GH_AW_MCP_GATEWAY_CUSTOM_ENV_NAMES"
const mcpGatewayCustomEnvTransportPrefix = "GH_AW_MCP_GATEWAY_ENV_"
const mcpGatewayReservedEnvPrefix = "GH_AW_MCP_GATEWAY_"
const mcpGatewayCustomEnvMarker = "__GH_AW_MCP_GATEWAY_CUSTOM_ENV__"
const mcpGatewayConfiguredAgentIDVar = "GH_AW_MCP_GATEWAY_CONFIGURED_AGENT_ID"
const mcpDebugEnv = "${{ env.DEBUG || runner.debug == '1' && '*' || '' }}"

var optionalPRHeadEnvVars = []string{
	"GH_AW_PR_HEAD_BASE_BRANCH",
	"GH_AW_PR_HEAD_BASE_SHA",
	"GH_AW_PR_HEAD_BASE_REPO",
	"GH_AW_PR_HEAD_BASE_PR_NUMBER",
	"GH_AW_PR_HEAD_BASE_REF",
	"GH_AW_PR_HEAD_REPO",
}

func generateMCPGatewaySetupWithPins(result *agentResult, tools map[string]any, mcpTools []string, engine CodingAgentEngine, workflowData *WorkflowData, hasAgenticWorkflows bool, safeOutputsInputEnvVars map[string]string, pins actionPinServices) error {
	for _, name := range mcpTools {
		config, ok := tools[name].(map[string]any)
		if !ok {
			continue
		}
		if _, hasCA := config["ca-cert-file"]; hasCA &&
			!versionAtLeast(effectiveMCPGatewayVersion(workflowData.Sandbox.MCP, workflowData.Enclaves.DynamicPolicyEnabled()), string(constants.DefaultMCPGatewayVersion), "v0.4.35") {
			return fmt.Errorf("mcp-servers.%s.ca-cert-file requires MCP Gateway v0.4.35 or newer; update sandbox.mcp.version", name)
		}
	}
	// If the engine provides an MCP config-adapter script (e.g. Goose), write it to disk
	// before starting the gateway so that start_mcp_gateway.cjs can execute it once the
	// gateway has produced its output configuration.
	if imported, ok := engine.(*BehaviorDefinedEngine); ok {
		if step := imported.mcpConfigAdapterStep(); step != nil {
			result.add(step)
		}
	} else if adapterProvider, ok := engine.(MCPConfigAdapterProvider); ok {
		if adapterStep := adapterProvider.GetMCPConfigAdapterWriteStep(); len(adapterStep) > 0 {
			result.steps.Append(result.external.Steps([]GitHubActionStep{adapterStep}))
		}
	}
	mcpEnvVars := collectMCPEnvironmentVariables(tools, mcpTools, workflowData, hasAgenticWorkflows, pins.trial)
	run := pins.settings(workflowData).WithGatewaySandbox(resolvedMCPGatewaySandbox(workflowData))
	var expiryScript string
	if dynamic := workflowData.Enclaves.DynamicPolicyEntry(); dynamic != nil {
		var err error
		expiryScript, err = buildDynamicEnclaveExpiryScript(workflowData.TimeoutMinutes, dynamic)
		if err != nil {
			return err
		}
	}
	// The engine continues the same shell step to provide the gateway config on stdin.
	step := actions.RunStep{}
	step.Name = "Start MCP Gateway"
	step.ID = "start-mcp-gateway"
	var script strings.Builder
	if err := writeGatewayBootstrap(&step, &script, gatewayBootstrap{
		run: run, engine: engine, servers: gatewayServers{names: mcpTools, tools: tools},
		mcpEnvVars: mcpEnvVars, safeOutputsInputEnvVars: safeOutputsInputEnvVars, pins: pins,
		otel:              observabilityPrimaryEndpoint(workflowData).URL != "",
		arcExchange:       usesArcDindSafeOutputsExchange(workflowData),
		staticEnclaveOnly: githubBackendIsStaticEnclaveDelegationOnly(workflowData),
		expiryScript:      expiryScript,
	}); err != nil {
		return err
	}
	var engineConfig strings.Builder
	if err := renderEngineMCPConfig(engine, &engineConfig, tools, mcpTools, workflowData, mcpRenderInputs{
		pins: pins, safeOutputInputs: safeOutputsInputEnvVars,
	}); err != nil {
		return err
	}
	// External engines implement RenderMCPConfig with the original run-block
	// indent. Remove only that prefix, preserving indentation within the config.
	for line := range strings.Lines(engineConfig.String()) {
		script.WriteString(strings.TrimPrefix(line, "          "))
	}
	step.Run = script.String()
	result.steps.Append(gatewayStep(step, run))
	return nil
}

type gatewayBootstrap struct {
	run                     *EngineRun
	engine                  CodingAgentEngine
	servers                 gatewayServers
	mcpEnvVars              map[string]string
	safeOutputsInputEnvVars map[string]string
	pins                    actionPinServices
	otel                    bool
	arcExchange             bool
	staticEnclaveOnly       bool
	expiryScript            string
}

func writeGatewayBootstrap(step *actions.RunStep, script *strings.Builder, setup gatewayBootstrap) error {
	run := setup.run
	config := *run.Sandbox().MCP
	gatewayConfig := &config
	stepEnvVars := maps.Clone(setup.mcpEnvVars)
	bind := func(input string) string {
		value, bindings := mcpconfig.ReplaceExpressions(input, false)
		// Unlike the config heredoc, both the mount roots and Docker command
		// expand these references in the host shell.
		for key, expression := range bindings {
			name, compound := launchEnvReference(expression)
			switch {
			case compound:
				value = strings.ReplaceAll(value, `\${`+key+`}`, expression)
			case name != "":
				value = strings.ReplaceAll(value, `\${`+key+`}`, `${`+name+`}`)
			default:
				stepEnvVars[key] = expression
				value = strings.ReplaceAll(value, `\${`+key+`}`, `${`+key+`}`)
			}
		}
		return value
	}
	config.Mounts = slices.Clone(config.Mounts)
	for i, mount := range config.Mounts {
		config.Mounts[i] = bind(mount)
	}
	stepEnvVars["DEBUG"] = mcpDebugEnv
	customGatewayEnvNames := sanitizedGatewayEnvNames(gatewayConfig.Env)
	if setup.otel {
		for _, name := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS"} {
			if !slices.Contains(customGatewayEnvNames, name) {
				step.ExporterEnv = append(step.ExporterEnv, name)
			}
		}
	}

	script.WriteString("set -eo pipefail\n")
	script.WriteString("mkdir -p \"${RUNNER_TEMP}/gh-aw/mcp-config\"\n")
	if setup.arcExchange {
		fmt.Fprintf(script, "mkdir -m 700 %q\n", arcDindSafeOutputsExchangeDir)
	}
	script.WriteString("if [ -n \"${GITHUB_EVENT_PATH:-}\" ] && [ -r \"${GITHUB_EVENT_PATH}\" ]; then\n")
	script.WriteString("  GH_AW_SAFEOUTPUTS_EVENT_PATH=\"${RUNNER_TEMP}/gh-aw/safeoutputs/github_event.json\"\n")
	script.WriteString("  cp \"${GITHUB_EVENT_PATH}\" \"${GH_AW_SAFEOUTPUTS_EVENT_PATH}\"\n")
	script.WriteString("  export GITHUB_EVENT_PATH=\"${GH_AW_SAFEOUTPUTS_EVENT_PATH}\"\n")
	script.WriteString("fi\n")
	if slices.Contains(setup.servers.names, "playwright") {
		script.WriteString("mkdir -p /tmp/gh-aw/mcp-logs/playwright\n")
		script.WriteString("chmod 777 /tmp/gh-aw/mcp-logs/playwright\n")
	}
	port, domain, payloadDir, payloadPathPrefix, payloadSizeThreshold := resolveMCPGatewayValues(run, gatewayConfig)
	githubToolRaw, hasGitHub := setup.servers.tools["github"]
	githubTool, _ := githubToolRaw.(map[string]any)
	if err := writeMCPGatewayExports(script, writeMCPGatewayExportsOptions{
		engine:               setup.engine,
		run:                  run,
		staticEnclaveOnly:    setup.staticEnclaveOnly,
		expiryScript:         setup.expiryScript,
		gatewayConfig:        gatewayConfig,
		tools:                setup.servers.tools,
		hasGitHub:            hasGitHub,
		githubTool:           githubTool,
		port:                 port,
		domain:               domain,
		payloadDir:           payloadDir,
		payloadPathPrefix:    payloadPathPrefix,
		payloadSizeThreshold: payloadSizeThreshold,
	}); err != nil {
		return err
	}
	containerCmd := buildMCPGatewayContainerCommand(buildMCPGatewayContainerCommandOptions{
		bind:                    bind,
		engine:                  setup.engine,
		otel:                    setup.otel,
		run:                     run,
		gatewayConfig:           gatewayConfig,
		mcpEnvVars:              setup.mcpEnvVars,
		payloadDir:              payloadDir,
		payloadPathPrefix:       payloadPathPrefix,
		hasGitHub:               hasGitHub,
		githubTool:              githubTool,
		tools:                   setup.servers.tools,
		safeOutputsInputEnvVars: setup.safeOutputsInputEnvVars,
		customGatewayEnvNames:   customGatewayEnvNames,
		actionPins:              setup.pins,
	})
	script.WriteString("MCP_GATEWAY_UID=$(id -u 2>/dev/null || echo '0')\n")
	script.WriteString("MCP_GATEWAY_GID=$(id -g 2>/dev/null || echo '0')\n")
	// Resolve Docker socket path and GID using the dedicated shell script.
	// The script handles override variables (GH_AW_DOCKER_SOCK_PATH, GH_AW_DOCKER_SOCK_GID),
	// DOCKER_HOST parsing, stat -Lc symlink following, and numeric validation.
	// See actions/setup/sh/resolve_docker_socket_gid.sh for implementation details.
	script.WriteString("source \"${RUNNER_TEMP}/gh-aw/actions/resolve_docker_socket_gid.sh\"\n")
	cmdWithExpandableVars := buildDockerCommandWithExpandableVars(containerCmd)
	script.WriteString("export MCP_GATEWAY_DOCKER_COMMAND=" + cmdWithExpandableVars + "\n")
	script.WriteString("\n")
	setGatewayEnv(step, stepEnvVars, setup.safeOutputsInputEnvVars, gatewayConfig.Env, customGatewayEnvNames, gatewayConfig.AgentID)
	return nil
}

func gatewayStep(step actions.RunStep, data *EngineRun) jobsteps.List {
	var options jobsteps.GeneratedOptions
	const key = "GITHUB_MCP_SERVER_TOKEN"
	fallback := resolveGitHubToken("")
	if step.Env[key] == actions.Literal(fallback) && usesDefaultGatewayToken(data) {
		options.Tokens = map[string]jobsteps.TokenField{key: {Fallback: fallback, Minted: combineTokenExpressions(mintedToken, fallback)}}
	}
	return jobsteps.Generated(actions.WithAuthorText(step), &options)
}

func setGatewayEnv(step *actions.RunStep, mcpEnvVars, safeOutputsInputEnvVars, gatewayEnvVars map[string]string, customEnvVarNames []string, configuredAgentID string) {
	overriddenNames := make(map[string]struct{}, len(customEnvVarNames))
	for _, name := range customEnvVarNames {
		overriddenNames[name] = struct{}{}
	}
	// Write MCP env vars first (sorted)
	envVarNames := sliceutil.MapKeys(mcpEnvVars)
	slices.Sort(envVarNames)
	for _, envVarName := range envVarNames {
		if setutil.Contains(overriddenNames, envVarName) {
			continue
		}
		if isReservedMCPGatewayEnvVar(envVarName) {
			continue
		}
		step.SetEnv(envVarName, actions.Literal(mcpEnvVars[envVarName]))
	}
	// Write safe-outputs input env vars (sorted); these must also be present in the
	// runner step environment so the docker -e flag can forward them to the container.
	inputVarNames := sliceutil.SortedKeys(safeOutputsInputEnvVars)
	for _, envVarName := range inputVarNames {
		if setutil.Contains(overriddenNames, envVarName) {
			continue
		}
		if isReservedMCPGatewayEnvVar(envVarName) {
			continue
		}
		step.SetEnv(envVarName, actions.Literal(safeOutputsInputEnvVars[envVarName]))
	}
	// Use compiler-controlled transport names so special environment variables such
	// as BASH_ENV cannot affect the host shell before the run script starts.
	if len(customEnvVarNames) > 0 {
		customEnvNamesJSON, err := json.Marshal(customEnvVarNames)
		if err != nil {
			// Build-time invariant: customEnvVarNames is a []string, which json.Marshal
			// always serialises successfully; this branch is unreachable in practice.
			panic(fmt.Sprintf("BUG: failed to marshal MCP gateway environment variable names: %v", err))
		}
		step.SetEnv(mcpGatewayCustomEnvNamesVar, actions.Literal(string(customEnvNamesJSON)))
		for i, envVarName := range customEnvVarNames {
			step.SetEnv(mcpGatewayCustomEnvTransportName(i), actions.Literal(gatewayEnvVars[envVarName]))
		}
	}
	if configuredAgentID != "" {
		step.SetEnv(mcpGatewayConfiguredAgentIDVar, actions.Literal(configuredAgentID))
	}
}

// sanitizedGatewayEnvNames returns the sorted subset of user-supplied gateway
// environment variable names that are safe to emit.
//
// Names are already constrained by the frontmatter schema and by
// validateSandboxConfig, but this is the last boundary before a name is handed
// to the runtime launcher (which turns it into a `docker run -e NAME=value`
// argument). Re-checking here guarantees that a name can never carry shell or
// Docker argument metacharacters, even if an earlier validation path is
// bypassed. Values need no such filtering: they are transported through
// compiler-controlled GH_AW_MCP_GATEWAY_ENV_<n> variables and never appear in
// the generated shell script or in the Docker command string.
func sanitizedGatewayEnvNames(gatewayEnvVars map[string]string) []string {
	names := make([]string, 0, len(gatewayEnvVars))
	for _, name := range sliceutil.SortedKeys(gatewayEnvVars) {
		if isReservedMCPGatewayEnvVar(name) {
			mcpSetupGeneratorLog.Printf("Skipping reserved MCP gateway environment variable name: %s", name)
			continue
		}
		if !mcpGatewayEnvNamePattern.MatchString(name) {
			mcpSetupGeneratorLog.Printf("Skipping invalid MCP gateway environment variable name: %s", name)
			continue
		}
		names = append(names, name)
	}
	return names
}

func usesDefaultGatewayToken(data *EngineRun) bool {
	if data == nil || getEngineEnvOverrides(data)["GITHUB_MCP_SERVER_TOKEN"] != "" {
		return false
	}
	github := data.EffectiveTools().GitHub
	return github == nil || github.GitHubToken == ""
}

func mcpGatewayCustomEnvTransportName(index int) string {
	return fmt.Sprintf("%s%d", mcpGatewayCustomEnvTransportPrefix, index)
}

func isReservedMCPGatewayEnvVar(name string) bool {
	return strings.HasPrefix(name, mcpGatewayReservedEnvPrefix)
}

func resolveMCPGatewayValues(workflowData *EngineRun, gatewayConfig *sandbox.MCPConfig) (int, string, string, string, int) {
	port := gatewayConfig.Port
	if port == 0 {
		port = int(DefaultMCPGatewayPort)
	}
	domain := gatewayConfig.Domain
	if domain == "" {
		if workflowData != nil && workflowData.Sandbox().AgentDisabled() {
			domain = "localhost"
		} else if isAWFNetworkIsolationEnabled(workflowData) {
			domain = "awmg-mcpg"
		} else {
			domain = "host.docker.internal"
		}
	}
	payloadDir := gatewayConfig.PayloadDir
	if payloadDir == "" {
		payloadDir = constants.DefaultMCPGatewayPayloadDir
	}
	payloadSizeThreshold := gatewayConfig.PayloadSizeThreshold
	if payloadSizeThreshold == 0 {
		payloadSizeThreshold = constants.DefaultMCPGatewayPayloadSizeThreshold
	}
	return port, domain, payloadDir, gatewayConfig.PayloadPathPrefix, payloadSizeThreshold
}

// writeMCPGatewayExportsOptions holds configuration for writeMCPGatewayExports.
type writeMCPGatewayExportsOptions struct {
	engine               CodingAgentEngine
	run                  *EngineRun
	staticEnclaveOnly    bool
	expiryScript         string
	gatewayConfig        *sandbox.MCPConfig
	tools                map[string]any
	hasGitHub            bool
	githubTool           map[string]any
	port                 int
	domain               string
	payloadDir           string
	payloadPathPrefix    string
	payloadSizeThreshold int
}

func writeMCPGatewayExports(script *strings.Builder, opts writeMCPGatewayExportsOptions) error { //nolint:largefunc // Existing export generation keeps related runtime variables together.
	engine := opts.engine
	run := opts.run
	gatewayConfig := opts.gatewayConfig
	tools := opts.tools
	hasGitHub := opts.hasGitHub
	githubTool := opts.githubTool
	port := opts.port
	domain := opts.domain
	payloadDir := opts.payloadDir
	payloadPathPrefix := opts.payloadPathPrefix
	payloadSizeThreshold := opts.payloadSizeThreshold
	script.WriteString("\n")
	script.WriteString("# Export gateway environment variables for MCP config and gateway script\n")
	script.WriteString("export MCP_GATEWAY_PORT=\"" + strconv.Itoa(port) + "\"\n")
	script.WriteString("export MCP_GATEWAY_DOMAIN=\"" + domain + "\"\n")
	// MCP_GATEWAY_HOST_DOMAIN is the domain used by host-side clients (e.g. Gemini CLI).
	// When MCP_GATEWAY_DOMAIN is host.docker.internal (only reachable from containers),
	// or when network isolation is active (gateway on bridge; host reaches it via the
	// published 127.0.0.1 port), use localhost instead; otherwise inherit the domain.
	// Exception: for Gemini under network isolation, use the topology hostname (awmg-mcpg)
	// instead of localhost. The Gemini CLI honors HTTP_PROXY but ignores NO_PROXY, so
	// localhost:8080 would be tunneled through the squid egress proxy and denied. The
	// awmg-mcpg topology hostname is already in the firewall allowlist.
	hostDomain := domain
	isolated := isAWFNetworkIsolationEnabled(run)
	useTopologyHost := isolated && builtinEngineCapabilities(engine.GetID()).MCPGatewayTopologyHost
	if !useTopologyHost && (domain == "host.docker.internal" || isolated) {
		hostDomain = "localhost"
	}
	script.WriteString("export MCP_GATEWAY_HOST_DOMAIN=\"" + hostDomain + "\"\n")
	if gatewayConfig.AgentID == "" {
		script.WriteString("MCP_GATEWAY_AGENT_ID=$(openssl rand -base64 45 | tr -d '/+=')\n")
		script.WriteString("echo \"::add-mask::${MCP_GATEWAY_AGENT_ID}\"\n")
		script.WriteString("export MCP_GATEWAY_AGENT_ID\n")
	} else {
		script.WriteString("export MCP_GATEWAY_AGENT_ID=\"${" + mcpGatewayConfiguredAgentIDVar + "}\"\n")
		script.WriteString("echo \"::add-mask::${MCP_GATEWAY_AGENT_ID}\"\n")
	}
	script.WriteString("export MCP_GATEWAY_PAYLOAD_DIR=\"" + payloadDir + "\"\n")
	script.WriteString("mkdir -p \"${MCP_GATEWAY_PAYLOAD_DIR}\"\n")
	if payloadPathPrefix != "" {
		script.WriteString("export MCP_GATEWAY_PAYLOAD_PATH_PREFIX=\"" + payloadPathPrefix + "\"\n")
	}
	script.WriteString("export MCP_GATEWAY_PAYLOAD_SIZE_THRESHOLD=\"" + strconv.Itoa(payloadSizeThreshold) + "\"\n")
	// Allow read-write access to the host paths our built-in MCP servers mount
	// (workspace, safe-outputs runtime dir, temp dir); see buildMCPGatewayAllowedMountRoots.
	script.WriteString("export MCP_GATEWAY_ALLOWED_MOUNT_ROOTS=\"" + escapeMCPMountRootsShell(buildMCPGatewayAllowedMountRoots(tools, gatewayConfig)) + "\"\n")
	// These values are populated only for pull request checkouts, but the safe-outputs
	// server config always references them. Export empty defaults so Docker forwards
	// defined values and strict gateway config expansion also works for other triggers.
	for _, envVar := range optionalPRHeadEnvVars {
		fmt.Fprintf(script, "export %s=\"${%s:-}\"\n", envVar, envVar)
	}
	script.WriteString("export GH_AW_TARGET_REPO_SLUG=\"${GH_AW_TARGET_REPO_SLUG:-}\"\n")
	enclaves := run.Enclaves()
	if enclaves.Enabled() {
		script.WriteString("AWF_ENCLAVE_MCP_CAPABILITY=$(openssl rand -hex 32)\n")
		script.WriteString("echo \"::add-mask::${AWF_ENCLAVE_MCP_CAPABILITY}\"\n")
		script.WriteString("export AWF_ENCLAVE_MCP_CAPABILITY\n")
		script.WriteString("export AWF_ENCLAVE_MCP_GATEWAY_IDENTITY=\"gh-aw-${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}-${GITHUB_JOB}\"\n")
		script.WriteString("export AWF_ENCLAVE_MCP_GATEWAY_CONTAINER=\"awmg-mcpg\"\n")
		script.WriteString("export AWF_ENCLAVE_MCP_GATEWAY_ENDPOINT=\"http://localhost:${MCP_GATEWAY_PORT}/mcp/awf-enclave\"\n")
		fmt.Fprintf(script, "export %s=\"%d\"\n", enclaveMCPReadinessTimeoutEnv, enclaveReadinessTimeoutMS(enclaves.Server()))
		if enclaves.DynamicPolicyEnabled() {
			script.WriteString("AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY=$(openssl rand -hex 32)\n")
			script.WriteString("echo \"::add-mask::${AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY}\"\n")
			script.WriteString("export AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY\n")
			// mcpg's github-repository-delegation-v1 controller is bootstrapped as one
			// atomic configuration: envelope, control key, state path, generation, and a
			// control listener bound separately from the executor-facing data plane.
			script.WriteString("export MCP_GATEWAY_DELEGATION_CONTROL_KEY=\"${AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY}\"\n")
			script.WriteString("mkdir -p \"" + enclaveDelegationStateDir + "\"\n")
			script.WriteString("chmod 700 \"" + enclaveDelegationStateDir + "\"\n")
			script.WriteString("export MCP_GATEWAY_DELEGATION_STATE_PATH=\"" + enclaveDelegationStateDir + "/state.json\"\n")
			script.WriteString("export MCP_GATEWAY_DELEGATION_GENERATION=\"" + enclaveDelegationGeneration + "\"\n")
			// The in-container listener must bind to a bridge-reachable address in
			// bridge (network-isolation) mode: Docker's -p publish NATs the host port
			// to the container's bridge IP, which cannot reach a listener bound to the
			// container's own 127.0.0.1. In --network host mode the container shares
			// the host's network namespace, so 127.0.0.1 works directly and is kept
			// tightest-scoped. The host-side publication (see buildMCPGatewayContainerCommand)
			// stays on 127.0.0.1 either way, so the control port is never reachable from
			// outside the host regardless of the in-container bind address. Note this
			// says nothing about container-to-container reachability: in bridge mode a
			// peer co-attached to a network mcpg joins can dial this 0.0.0.0 listener on
			// the container IP directly. The capability is what guards the control API;
			// see the -p comment in buildMCPGatewayContainerCommand and github/gh-aw#59268.
			controlListenHost := "127.0.0.1"
			if isolated {
				controlListenHost = "0.0.0.0"
			}
			script.WriteString("export MCP_GATEWAY_DELEGATION_CONTROL_LISTEN=\"" + controlListenHost + ":" + strconv.Itoa(port+enclaveDelegationControlPortOffset) + "\"\n")
			if dynamicEnclave := enclaves.DynamicPolicyEntry(); dynamicEnclave != nil {
				script.WriteString(opts.expiryScript)
				envelopeJSON, err := json.Marshal(buildMCPGatewayDelegationEnvelope(dynamicEnclave))
				if err != nil {
					return fmt.Errorf("failed to marshal MCP gateway delegation envelope: %w", err)
				}
				script.WriteString("export MCP_GATEWAY_DELEGATION_ENVELOPE=" + shellEscapeArgWithVarsPreserved(string(envelopeJSON), enclaveDelegationExpiresAtEnv, "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT") + "\n")
			}
			// AWF-only private handoff: the control endpoint is never published to the
			// primary-agent network, the enclave executor network, or the general MCP
			// route, and is kept out of the primary agent's environment via --exclude-env.
			// The pinned mcpg controller serves control operations under the fixed
			// enclaveDelegationControlAPIBasePath, not a path keyed by controller name.
			fmt.Fprintf(script, "export AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_ENDPOINT=\"http://127.0.0.1:%d%s/%s\"\n", port+enclaveDelegationControlPortOffset, enclaveDelegationControlAPIBasePath, enclaveDynamicController)
		}
		if enclaves.GitHubIssuesEnabled() {
			script.WriteString("AWF_ENCLAVE_GITHUB_MCP_AGENT_ID=$(openssl rand -base64 45 | tr -d '/+=')\n")
			script.WriteString("echo \"::add-mask::${AWF_ENCLAVE_GITHUB_MCP_AGENT_ID}\"\n")
			script.WriteString("export AWF_ENCLAVE_GITHUB_MCP_AGENT_ID\n")
			if opts.staticEnclaveOnly {
				script.WriteString("export GH_AW_MCP_GITHUB_CHECK_AGENT_ID=\"${AWF_ENCLAVE_GITHUB_MCP_AGENT_ID}\"\n")
			}
		}
		script.WriteString("# The eager checker runs inside start_mcp_gateway.cjs in this step.\n")
		fmt.Fprintf(script, "export %s=%q\n", enclaveMCPDeferredServersEnv, enclaveMCPServerName)
		// Masked values may be suppressed as GitHub Actions step outputs. Enclave host setup
		// therefore carries the gateway agent ID through the same GITHUB_ENV channel as its other
		// AWF-only handoffs; --exclude-env keeps it out of the primary agent.
		script.WriteString("{\n")
		script.WriteString("  printf '%s=%s\\n' MCP_GATEWAY_AGENT_ID \"$MCP_GATEWAY_AGENT_ID\"\n")
		script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_MCP_CAPABILITY \"$AWF_ENCLAVE_MCP_CAPABILITY\"\n")
		script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_MCP_GATEWAY_IDENTITY \"$AWF_ENCLAVE_MCP_GATEWAY_IDENTITY\"\n")
		script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_MCP_GATEWAY_CONTAINER \"$AWF_ENCLAVE_MCP_GATEWAY_CONTAINER\"\n")
		script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_MCP_GATEWAY_ENDPOINT \"$AWF_ENCLAVE_MCP_GATEWAY_ENDPOINT\"\n")
		script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_MCP_READINESS_TIMEOUT_MS \"$AWF_ENCLAVE_MCP_READINESS_TIMEOUT_MS\"\n")
		if enclaves.DynamicPolicyEnabled() {
			script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY \"$AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY\"\n")
			script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_ENDPOINT \"$AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_ENDPOINT\"\n")
		}
		if enclaves.GitHubIssuesEnabled() {
			script.WriteString("  printf '%s=%s\\n' AWF_ENCLAVE_GITHUB_MCP_AGENT_ID \"$AWF_ENCLAVE_GITHUB_MCP_AGENT_ID\"\n")
		}
		script.WriteString("} >> \"$GITHUB_ENV\"\n")
	}
	script.WriteString("export GH_AW_ENGINE=\"" + engine.GetID() + "\"\n")
	if run.EffectiveTools().LSP.MCPEnabled() {
		script.WriteString("export GH_AW_MCP_GATEWAY_WARM_LSP=1\n")
	}
	if usesWebFetchMCPForEngine(engine, run) {
		script.WriteString("export GH_AW_WEB_FETCH_MCP=1\n")
		if isNVXRuntime(getAgentConfig(run)) {
			script.WriteString("export GH_AW_WEB_FETCH_MCP_NVX=1\n")
		} else {
			script.WriteString("export GH_AW_WEB_FETCH_MCP_NVX=0\n")
		}
	}
	if adapterProvider, ok := engine.(MCPConfigAdapterProvider); ok {
		if adapterFilename := adapterProvider.GetMCPConfigAdapterFilename(); adapterFilename != "" {
			script.WriteString("export GH_AW_MCP_CONFIG_ADAPTER=\"" + adapterFilename + "\"\n")
		}
	}
	if cliServers := getMCPCLIExcludeFromAgentConfig(run); len(cliServers) > 0 {
		cliServersJSON, err := json.Marshal(cliServers)
		if err == nil {
			escapedCLIServersJSON := shellEscapeArg(string(cliServersJSON))
			script.WriteString("export GH_AW_MCP_CLI_SERVERS=" + escapedCLIServersJSON + "\n")
		}
	}
	if needsRemoteGitHubTokenAlias(engine, hasGitHub, githubTool) {
		script.WriteString("export GITHUB_PERSONAL_ACCESS_TOKEN=\"$GITHUB_MCP_SERVER_TOKEN\"\n")
	}
	return nil
}

func needsRemoteGitHubTokenAlias(engine CodingAgentEngine, hasGitHub bool, githubTool map[string]any) bool {
	return hasGitHub && getGitHubType(githubTool) == GitHubMCPModeRemote && builtinEngineCapabilities(engine.GetID()).RemoteGitHubTokenAlias
}

// buildMCPGatewayContainerCommandOptions holds configuration for buildMCPGatewayContainerCommand.
type buildMCPGatewayContainerCommandOptions struct {
	bind                    func(string) string
	engine                  CodingAgentEngine
	otel                    bool
	run                     *EngineRun
	gatewayConfig           *sandbox.MCPConfig
	mcpEnvVars              map[string]string
	payloadDir              string
	payloadPathPrefix       string
	hasGitHub               bool
	githubTool              map[string]any
	tools                   map[string]any
	safeOutputsInputEnvVars map[string]string
	customGatewayEnvNames   []string
	actionPins              actionPinServices
}

func buildMCPGatewayContainerCommand(opts buildMCPGatewayContainerCommandOptions) string { //nolint:largefunc // Existing docker command assembly keeps flag ordering stable.
	run := opts.run
	gatewayConfig := opts.gatewayConfig
	mcpEnvVars := opts.mcpEnvVars
	payloadDir := opts.payloadDir
	payloadPathPrefix := opts.payloadPathPrefix
	safeOutputsInputEnvVars := opts.safeOutputsInputEnvVars
	containerImage := gatewayConfig.Container
	if gatewayConfig.Version != "" {
		containerImage += ":" + gatewayConfig.Version
	} else {
		containerImage += ":" + runMCPGatewayVersion(run)
	}
	containerImage = resolveContainerImageWithPins(containerImage, run, opts.actionPins)
	if opts.bind != nil {
		containerImage = opts.bind(containerImage)
	}
	enclaves := run.Enclaves()
	flags := gatewayEnvFlags{
		enclaves:   enclaves.Enabled(),
		dynamic:    enclaves.DynamicPolicyEnabled(),
		tokenAlias: needsRemoteGitHubTokenAlias(opts.engine, opts.hasGitHub, opts.githubTool),
		scripts:    run.MCPScripts().Enabled(),
		otel:       opts.otel,
		oidc:       hasGitHubOIDCAuthInTools(opts.tools),
		custom:     opts.customGatewayEnvNames,
	}
	var containerCmd strings.Builder
	// Pre-size the builder to avoid reallocations. The base flags from
	// appendMCPGatewayBaseEnvFlags alone write ~2KB of -e flags; allocating
	// 2048 bytes upfront covers the common case without overcommitting.
	containerCmd.Grow(2048)
	containerCmd.WriteString("docker run -i --rm")
	if isAWFNetworkIsolationEnabled(run) {
		containerCmd.WriteString(" --network bridge")
		// Publish the gateway port to the host so host-side clients (e.g. Gemini CLI)
		// can reach the gateway at localhost:${MCP_GATEWAY_PORT}.
		containerCmd.WriteString(" -p 127.0.0.1:${MCP_GATEWAY_PORT}:${MCP_GATEWAY_PORT}")
		if flags.dynamic {
			// Unlike the data plane above, this -p flag always publishes to the host's
			// 127.0.0.1, never 0.0.0.0, so the control port is not reachable from
			// outside the runner and AWF reaches it over host loopback.
			//
			// This publication scope is deliberately NOT relied on as a
			// container-to-container isolation boundary, and must not be described as
			// one. The in-container bind address (the right-hand side of
			// MCP_GATEWAY_DELEGATION_CONTROL_LISTEN, set in writeMCPGatewayExports) is
			// 0.0.0.0 in bridge mode because Docker NATs a published port to the
			// container's bridge IP and a container-local 127.0.0.1 bind would be
			// unreachable. A peer co-attached to any network mcpg joins can therefore
			// address the container IP and this port directly, without traversing the
			// published host port -- co-attachment, not publication scope, determines
			// container-to-container reachability.
			//
			// The enforced control on this listener is authentication, by design (see
			// github/gh-aw#59268): every request must present the 256-bit AWF-only
			// capability minted in writeMCPGatewayExports, which is never placed in any
			// primary-agent, enclave-executor, or model-sidecar environment or mount.
			// mcpg verifies it in constant time against a stored SHA-256 digest, before
			// any control routing, on a handler kept separate from the executor-facing
			// data plane, so a valid executor bearer cannot reach control operations.
			containerCmd.WriteString(" -p 127.0.0.1:${MCP_GATEWAY_DELEGATION_CONTROL_LISTEN#*:}:${MCP_GATEWAY_DELEGATION_CONTROL_LISTEN#*:}")
		}
	} else {
		containerCmd.WriteString(" --network host")
	}
	containerCmd.WriteString(" --name awmg-mcpg")
	if flags.enclaves {
		containerCmd.WriteString(" --label " + enclaveMCPGatewayRunLabel + "=${AWF_ENCLAVE_MCP_GATEWAY_IDENTITY}")
	}
	if !isAWFNetworkIsolationEnabled(run) {
		containerCmd.WriteString(" --add-host host.docker.internal:127.0.0.1")
	} else if !run.Sandbox().AgentDisabled() {
		// In bridge (network-isolation) mode the container's loopback differs from the
		// host's, so host.docker.internal:127.0.0.1 would not resolve to the host.
		// Use host-gateway (Docker 20.10+) instead so the gateway container can reach
		// any host-side server (mcp-scripts HTTP server, custom HTTP MCP tools with
		// localhost URLs) that is running directly on the runner host.
		containerCmd.WriteString(" --add-host host.docker.internal:host-gateway")
	}
	containerCmd.WriteString(" --user ${MCP_GATEWAY_UID}:${MCP_GATEWAY_GID}")
	containerCmd.WriteString(" --group-add ${DOCKER_SOCK_GID}")
	containerCmd.WriteString(" -v ${DOCKER_SOCK_PATH}:/var/run/docker.sock")
	appendMCPGatewayBaseEnvFlags(&containerCmd, payloadPathPrefix)
	appendMCPGatewayConditionalEnvFlags(&containerCmd, flags)
	appendMCPGatewaySafeOutputsInputEnvFlags(&containerCmd, safeOutputsInputEnvVars)
	appendMCPGatewayCustomAndHTTPEnvFlags(&containerCmd, flags, mcpEnvVars)
	if payloadDir != "" {
		containerCmd.WriteString(" -v " + payloadDir + ":" + payloadDir + ":rw")
	}
	if flags.dynamic {
		// Protected, persistent mount for mcpg delegation controller state so that it
		// survives an in-run restart; restricted to owner-only permissions on the host.
		containerCmd.WriteString(" -v " + enclaveDelegationStateDir + ":" + enclaveDelegationStateDir + ":rw")
	}
	for _, mount := range gatewayConfig.Mounts {
		containerCmd.WriteString(" -v " + mount)
	}
	if gatewayConfig.Entrypoint != "" {
		containerCmd.WriteString(" --entrypoint " + shellArgument(gatewayConfig.Entrypoint, opts.bind))
	}
	containerCmd.WriteString(" " + containerImage)
	for _, arg := range gatewayConfig.EntrypointArgs {
		containerCmd.WriteString(" " + shellArgument(arg, opts.bind))
	}
	for _, arg := range gatewayConfig.Args {
		containerCmd.WriteString(" " + shellArgument(arg, opts.bind))
	}
	return containerCmd.String()
}

func appendMCPGatewayBaseEnvFlags(containerCmd *strings.Builder, payloadPathPrefix string) {
	containerCmd.WriteString(" -e MCP_GATEWAY_PORT")
	containerCmd.WriteString(" -e MCP_GATEWAY_DOMAIN")
	containerCmd.WriteString(" -e MCP_GATEWAY_AGENT_ID")
	containerCmd.WriteString(" -e MCP_GATEWAY_PAYLOAD_DIR")
	if payloadPathPrefix != "" {
		containerCmd.WriteString(" -e MCP_GATEWAY_PAYLOAD_PATH_PREFIX")
	}
	containerCmd.WriteString(" -e MCP_GATEWAY_PAYLOAD_SIZE_THRESHOLD")
	// Override DOCKER_HOST inside the gateway to match the fixed mount destination,
	// regardless of what the runner's DOCKER_HOST was (custom path, tcp://, etc.).
	containerCmd.WriteString(" -e DOCKER_HOST=unix:///var/run/docker.sock")
	containerCmd.WriteString(" -e DEBUG")
	containerCmd.WriteString(" -e MCP_GATEWAY_LOG_DIR")
	containerCmd.WriteString(" -e GH_AW_MCP_LOG_DIR")
	containerCmd.WriteString(" -e GH_AW_SAFE_OUTPUTS")
	containerCmd.WriteString(" -e GH_AW_SAFE_OUTPUTS_CONFIG_PATH")
	containerCmd.WriteString(" -e GH_AW_SAFE_OUTPUTS_TOOLS_PATH")
	containerCmd.WriteString(" -e GH_AW_TARGET_REPO_SLUG")
	for _, envVar := range optionalPRHeadEnvVars {
		containerCmd.WriteString(" -e " + envVar)
	}
	containerCmd.WriteString(" -e " + compilerenv.PolicyAllowCreatePullRequest)
	for _, name := range objectPackLimitEnvNames {
		containerCmd.WriteString(" -e " + name)
	}
	containerCmd.WriteString(" -e GH_AW_ASSETS_BRANCH")
	containerCmd.WriteString(" -e GH_AW_ASSETS_MAX_SIZE_KB")
	containerCmd.WriteString(" -e GH_AW_ASSETS_ALLOWED_EXTS")
	containerCmd.WriteString(" -e DEFAULT_BRANCH")
	containerCmd.WriteString(" -e GITHUB_MCP_SERVER_TOKEN")
	containerCmd.WriteString(" -e GITHUB_MCP_GUARD_MIN_INTEGRITY")
	containerCmd.WriteString(" -e GITHUB_MCP_GUARD_REPOS")
	containerCmd.WriteString(" -e " + sinkVisibilityEnvVar)
	containerCmd.WriteString(" -e GITHUB_REPOSITORY")
	containerCmd.WriteString(" -e GITHUB_SERVER_URL")
	containerCmd.WriteString(" -e GITHUB_SHA")
	containerCmd.WriteString(" -e GITHUB_WORKSPACE")
	containerCmd.WriteString(" -e GITHUB_TOKEN")
	containerCmd.WriteString(" -e GITHUB_RUN_ID")
	containerCmd.WriteString(" -e GITHUB_RUN_NUMBER")
	containerCmd.WriteString(" -e GITHUB_RUN_ATTEMPT")
	containerCmd.WriteString(" -e GITHUB_JOB")
	containerCmd.WriteString(" -e GITHUB_ACTION")
	containerCmd.WriteString(" -e GITHUB_EVENT_NAME")
	containerCmd.WriteString(" -e GITHUB_EVENT_PATH")
	containerCmd.WriteString(" -e GITHUB_ACTOR")
	containerCmd.WriteString(" -e GITHUB_ACTOR_ID")
	containerCmd.WriteString(" -e GITHUB_TRIGGERING_ACTOR")
	containerCmd.WriteString(" -e GITHUB_WORKFLOW")
	containerCmd.WriteString(" -e GITHUB_WORKFLOW_REF")
	containerCmd.WriteString(" -e GITHUB_WORKFLOW_SHA")
	containerCmd.WriteString(" -e GITHUB_REF")
	containerCmd.WriteString(" -e GITHUB_REF_NAME")
	containerCmd.WriteString(" -e GITHUB_REF_TYPE")
	containerCmd.WriteString(" -e GITHUB_HEAD_REF")
	containerCmd.WriteString(" -e GITHUB_BASE_REF")
	containerCmd.WriteString(" -e RUNNER_TEMP")
	containerCmd.WriteString(" -e RUNNER_TOOL_CACHE")
	containerCmd.WriteString(" -e MCP_GATEWAY_ALLOWED_MOUNT_ROOTS")
}

// buildMCPGatewayAllowedMountRoots computes the value of the gateway's
// MCP_GATEWAY_ALLOWED_MOUNT_ROOTS environment variable. Since gh-aw-mcpg
// enforces a trusted host-path mount policy before launching containerized
// backend MCP servers (safe-outputs, agentic-workflows, custom mcp-servers, ...),
// and defaults to read-only access for $GITHUB_WORKSPACE and the working
// directory, we must explicitly allow read-write access to the host paths our
// built-in MCP servers mount (workspace, safe-outputs runtime dir, temp dir)
// plus every other host mount surface the compiler supports: custom gateway
// mounts (sandbox.mcp.mounts), per-server "mounts" arrays (mcp-servers.<name>.mounts,
// tools.github.mounts, ...), and "-v"/"--volume" flags embedded in a server's
// "args"/"entrypointArgs". Once this variable is set, mcpg treats it as the
// complete policy, so any host mount the compiler configures for a backend MCP
// server must be reflected here or that server fails to register with a
// "mount policy violation" error.
func buildMCPGatewayAllowedMountRoots(tools map[string]any, gatewayConfig *sandbox.MCPConfig) string {
	rootModes := make(map[string]string)
	addRoot := func(path, mode string) {
		if path == "" {
			return
		}
		if existing, ok := rootModes[path]; ok && (existing == "rw" || mode == "ro") {
			return
		}
		rootModes[path] = mode
	}
	addMount := func(mount string) {
		source, mode, ok := parseMCPGatewayAllowlistMount(mount)
		if !ok {
			return
		}
		addRoot(source, mode)
	}

	// Built-in MCP servers (safe-outputs, agentic-workflows) mount these paths;
	// see mcp_renderer_builtin.go and constants.Default*Mount. Only the
	// safe-outputs runtime subdirectory needs read-write access; the rest of the
	// gh-aw runtime tree (generated action scripts, etc.) stays read-only so
	// backend MCP containers cannot tamper with it.
	addRoot("${GITHUB_WORKSPACE}", "rw")
	addRoot(constants.GhAwRootDirShell, "ro")
	addRoot(constants.GhAwRootDirShell+"/safeoutputs", "rw")
	addRoot("/tmp", "rw")
	addRoot(constants.GhCLIPath, "ro")

	if gatewayConfig != nil {
		for _, mount := range gatewayConfig.Mounts {
			addMount(mount)
		}
	}

	for _, mount := range collectMCPServerConfiguredMounts(tools) {
		// Reuse the config's step environment bindings rather than interpolating
		// authored Actions expressions into the allowlist export's shell source.
		mount, _ = mcpconfig.ReplaceExpressions(mount, false)
		addMount(mount)
	}

	roots := sliceutil.SortedKeys(rootModes)
	entries := make([]string, 0, len(roots))
	for _, root := range roots {
		entries = append(entries, root+":"+rootModes[root])
	}
	return strings.Join(entries, ",")
}

// parseMCPGatewayAllowlistMount parses a "source:dest[:mode]" mount string (Docker
// bind-mount / MCP Gateway mount syntax) and returns the host source path and the
// effective access mode. Docker treats a mount without an explicit mode as
// read-write, so mode-less mounts must not be downgraded to "ro" here.
//
// Mount sources may use a backslash-escaped "\${VAR}" form (e.g. in imported
// partials, to survive GitHub Actions expression interpolation during import
// merging); the gateway/runtime unescapes this to "${VAR}" before substitution,
// so we normalize it here too, or the allowlist would gain a spurious entry
// that never matches the real mounted path.
func parseMCPGatewayAllowlistMount(mount string) (string, string, bool) {
	mount = strings.ReplaceAll(mount, `\${`, "${")
	parts := strings.SplitN(mount, ":", 3)
	if len(parts) < 2 || parts[0] == "" {
		return "", "", false
	}
	mode := "rw"
	if len(parts) == 3 && parts[2] == "ro" {
		mode = "ro"
	}
	return parts[0], mode, true
}

// Only simple environment references may expand in this double-quoted export.
// In particular, authored computations and quotes must remain mount path data.
func escapeMCPMountRootsShell(roots string) string {
	escape := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`")
	var result strings.Builder
	remaining := roots
	for _, reference := range mcpconfig.ShellReferences(roots) {
		literal, rest, _ := strings.Cut(remaining, reference)
		result.WriteString(escape.Replace(normalizeMCPHeredocEscapes(literal)))
		if strings.HasPrefix(reference, `\$`) {
			result.WriteString(escape.Replace(reference[1:]))
		} else {
			result.WriteString(reference)
		}
		remaining = rest
	}
	result.WriteString(escape.Replace(normalizeMCPHeredocEscapes(remaining)))
	return result.String()
}

// collectMCPServerConfiguredMounts scans every configured MCP server (built-in
// and custom, e.g. tools.github, tools.playwright, mcp-servers.<name>) for host
// mount sources the compiler will pass into that server's container, so they
// can be reflected in the gateway's trusted mount allowlist. This covers
// explicit "mounts" arrays as well as "-v"/"--volume" flags embedded in
// "args"/"entrypointArgs" for containerized servers.
func collectMCPServerConfiguredMounts(tools map[string]any) []string {
	var mounts []string
	for _, toolValue := range tools {
		toolConfig, ok := toolValue.(map[string]any)
		if !ok {
			continue
		}
		mounts = append(mounts, extractMCPMountsField(toolConfig["mounts"])...)
		mounts = append(mounts, extractMCPVolumeArgMounts(toolConfig["args"])...)
		mounts = append(mounts, extractMCPVolumeArgMounts(toolConfig["entrypointArgs"])...)
	}
	return mounts
}

// extractMCPMountsField normalizes a raw "mounts" field value (as produced by
// YAML/JSON frontmatter parsing) into a slice of "source:dest[:mode]" strings.
func extractMCPMountsField(mountsRaw any) []string {
	switch v := mountsRaw.(type) {
	case []any:
		mounts := make([]string, 0, len(v))
		for _, item := range v {
			if str, ok := item.(string); ok {
				mounts = append(mounts, str)
			}
		}
		return mounts
	case []string:
		return v
	default:
		return nil
	}
}

// extractMCPVolumeArgMounts scans a raw "args"/"entrypointArgs" field value for
// Docker "-v"/"--volume" flags (both "-v host:dest:mode" and
// "--volume=host:dest:mode" forms) and returns the mount specs they declare.
func extractMCPVolumeArgMounts(argsRaw any) []string {
	var args []string
	switch v := argsRaw.(type) {
	case []any:
		args = make([]string, 0, len(v))
		for _, item := range v {
			if str, ok := item.(string); ok {
				args = append(args, str)
			}
		}
	case []string:
		args = v
	default:
		return nil
	}

	var mounts []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-v" || arg == "--volume":
			if i+1 < len(args) {
				mounts = append(mounts, args[i+1])
				i++
			}
		case strings.HasPrefix(arg, "--volume="):
			mounts = append(mounts, strings.TrimPrefix(arg, "--volume="))
		case strings.HasPrefix(arg, "-v="):
			mounts = append(mounts, strings.TrimPrefix(arg, "-v="))
		}
	}
	return mounts
}

type gatewayEnvFlags struct {
	enclaves, dynamic, tokenAlias bool
	scripts, otel, oidc           bool
	custom                        []string
}

func appendMCPGatewayConditionalEnvFlags(containerCmd *strings.Builder, flags gatewayEnvFlags) {
	if flags.enclaves {
		containerCmd.WriteString(" -e " + enclaveMCPCapabilityEnv)
		containerCmd.WriteString(" -e " + enclaveMCPDeferredServersEnv)
	}
	if flags.dynamic {
		containerCmd.WriteString(" -e MCP_GATEWAY_DELEGATION_ENVELOPE")
		containerCmd.WriteString(" -e MCP_GATEWAY_DELEGATION_CONTROL_KEY")
		containerCmd.WriteString(" -e MCP_GATEWAY_DELEGATION_STATE_PATH")
		containerCmd.WriteString(" -e MCP_GATEWAY_DELEGATION_GENERATION")
		containerCmd.WriteString(" -e MCP_GATEWAY_DELEGATION_CONTROL_LISTEN")
	}
	if flags.tokenAlias {
		containerCmd.WriteString(" -e GITHUB_PERSONAL_ACCESS_TOKEN")
	}
	if flags.scripts {
		containerCmd.WriteString(" -e GH_AW_MCP_SCRIPTS_PORT")
		containerCmd.WriteString(" -e GH_AW_MCP_SCRIPTS_API_KEY")
	}
	if flags.otel {
		containerCmd.WriteString(" -e GITHUB_AW_OTEL_TRACE_ID")
		containerCmd.WriteString(" -e GITHUB_AW_OTEL_PARENT_SPAN_ID")
		// Pass OTEL_EXPORTER_OTLP_HEADERS as an env var so that auth credentials
		// are not embedded in the stdin JSON config pipe. mcpg reads this env var
		// as the standard OTel mechanism for providing OTLP authentication headers.
		containerCmd.WriteString(" -e OTEL_EXPORTER_OTLP_HEADERS")
		if !slices.Contains(flags.custom, "OTEL_RESOURCE_ATTRIBUTES") {
			containerCmd.WriteString(" -e OTEL_RESOURCE_ATTRIBUTES")
		}
	}
	if flags.oidc {
		containerCmd.WriteString(" -e ACTIONS_ID_TOKEN_REQUEST_URL")
		containerCmd.WriteString(" -e ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	}
}

// appendMCPGatewaySafeOutputsInputEnvFlags adds -e flags for GH_AW_INPUT_* environment variables
// that are referenced by the safe-outputs config. These variables are written into config.json as
// ${GH_AW_INPUT_…} shell-style placeholders at compile time and must be resolvable inside the
// containerised safe-outputs MCP server at runtime.
func appendMCPGatewaySafeOutputsInputEnvFlags(containerCmd *strings.Builder, safeOutputsInputEnvVars map[string]string) {
	if len(safeOutputsInputEnvVars) == 0 {
		return
	}
	envVarNames := sliceutil.SortedKeys(safeOutputsInputEnvVars)
	for _, envVarName := range envVarNames {
		containerCmd.WriteString(" -e " + envVarName)
	}
}

func appendMCPGatewayCustomAndHTTPEnvFlags(containerCmd *strings.Builder, flags gatewayEnvFlags, mcpEnvVars map[string]string) {
	if len(flags.custom) > 0 {
		containerCmd.WriteString(" " + mcpGatewayCustomEnvMarker)
	}
	if len(mcpEnvVars) == 0 {
		return
	}
	addedEnvVars := buildAddedGatewayEnvVarSet(flags)
	var envVarNames []string
	for envVarName := range mcpEnvVars {
		if !setutil.Contains(addedEnvVars, envVarName) {
			envVarNames = append(envVarNames, envVarName)
		}
	}
	slices.Sort(envVarNames)
	for _, envVarName := range envVarNames {
		containerCmd.WriteString(" -e " + envVarName)
	}
	if mcpSetupGeneratorLog.Enabled() && len(envVarNames) > 0 {
		mcpSetupGeneratorLog.Printf("Added %d HTTP MCP environment variables to gateway container: %v", len(envVarNames), envVarNames)
	}
}

func buildAddedGatewayEnvVarSet(flags gatewayEnvFlags) map[string]struct{} {
	addedEnvVars := make(map[string]struct{})
	standardEnvVars := []string{
		"MCP_GATEWAY_PORT", "MCP_GATEWAY_DOMAIN", "MCP_GATEWAY_AGENT_ID", "MCP_GATEWAY_PAYLOAD_DIR", "DEBUG",
		"MCP_GATEWAY_LOG_DIR", "GH_AW_MCP_LOG_DIR", "GH_AW_SAFE_OUTPUTS",
		"GH_AW_SAFE_OUTPUTS_CONFIG_PATH", "GH_AW_SAFE_OUTPUTS_TOOLS_PATH", compilerenv.PolicyAllowCreatePullRequest,
		"GH_AW_ASSETS_BRANCH", "GH_AW_ASSETS_MAX_SIZE_KB", "GH_AW_ASSETS_ALLOWED_EXTS",
		"DEFAULT_BRANCH", "GITHUB_MCP_SERVER_TOKEN", "GITHUB_MCP_GUARD_MIN_INTEGRITY", "GITHUB_MCP_GUARD_REPOS",
		sinkVisibilityEnvVar,
		"GITHUB_REPOSITORY", "GITHUB_SERVER_URL", "GITHUB_SHA", "GITHUB_WORKSPACE",
		"RUNNER_TEMP", "RUNNER_TOOL_CACHE", "MCP_GATEWAY_ALLOWED_MOUNT_ROOTS",
		"GITHUB_TOKEN", "GITHUB_RUN_ID", "GITHUB_RUN_NUMBER", "GITHUB_RUN_ATTEMPT",
		"GITHUB_JOB", "GITHUB_ACTION", "GITHUB_EVENT_NAME", "GITHUB_EVENT_PATH",
		"GITHUB_ACTOR", "GITHUB_ACTOR_ID", "GITHUB_TRIGGERING_ACTOR",
		"GITHUB_WORKFLOW", "GITHUB_WORKFLOW_REF", "GITHUB_WORKFLOW_SHA",
		"GITHUB_REF", "GITHUB_REF_NAME", "GITHUB_REF_TYPE", "GITHUB_HEAD_REF", "GITHUB_BASE_REF",
	}
	for _, envVar := range standardEnvVars {
		addedEnvVars[envVar] = struct{}{}
	}
	for _, envVar := range objectPackLimitEnvNames {
		addedEnvVars[envVar] = struct{}{}
	}
	for _, envVar := range optionalPRHeadEnvVars {
		addedEnvVars[envVar] = struct{}{}
	}
	if flags.tokenAlias {
		addedEnvVars["GITHUB_PERSONAL_ACCESS_TOKEN"] = struct{}{}
	}
	if flags.scripts {
		addedEnvVars["GH_AW_MCP_SCRIPTS_PORT"] = struct{}{}
		addedEnvVars["GH_AW_MCP_SCRIPTS_API_KEY"] = struct{}{}
	}
	if flags.otel {
		addedEnvVars["GITHUB_AW_OTEL_TRACE_ID"] = struct{}{}
		addedEnvVars["GITHUB_AW_OTEL_PARENT_SPAN_ID"] = struct{}{}
		addedEnvVars["OTEL_EXPORTER_OTLP_HEADERS"] = struct{}{}
		addedEnvVars["OTEL_RESOURCE_ATTRIBUTES"] = struct{}{}
	}
	if flags.oidc {
		addedEnvVars["ACTIONS_ID_TOKEN_REQUEST_URL"] = struct{}{}
		addedEnvVars["ACTIONS_ID_TOKEN_REQUEST_TOKEN"] = struct{}{}
	}
	for _, envVarName := range flags.custom {
		addedEnvVars[envVarName] = struct{}{}
	}
	return addedEnvVars
}
