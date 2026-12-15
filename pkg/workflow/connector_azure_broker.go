package workflow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
)

const connectorAzureSocketPrefix = "GH_AW_CONNECTOR_CREDENTIAL_SOCKET_"

func (config *WorkflowConnector) azureRoute(secret string) *ConnectorAzureOIDC {
	for name, azure := range config.AzureOIDC {
		if connectorAppSecret(config.Alias, name) == secret {
			return azure
		}
	}
	return nil
}

func connectorAzureDirectory(secret string) string {
	return "steps." + connectorAppStepID(secret) + ".outputs.directory"
}

func connectorAzureMount(secret string) string {
	const mountRoot = "/run/gh-aw-azure/"
	return mountRoot + secret
}

func connectorAzureReaderSecrets(input engineInput) []string {
	data := engineSettings(input)
	if data == nil || workflowRunPhase(data) == runPhaseDetection || workflowRunPhase(data) == runPhaseEvals {
		return nil
	}
	var secrets []string
	for _, alias := range sliceutil.SortedKeys(data.Connectors.Resolved) {
		config := data.Connectors.Resolved[alias]
		if config.Agent == nil {
			continue
		}
		for _, secret := range config.Agent.Secrets() {
			if config.azureRoute(secret) != nil {
				secrets = append(secrets, secret)
			}
		}
	}
	slices.Sort(secrets)
	return slices.Compact(secrets)
}

func connectorAzurePrivateDirEnv(index int) string {
	return fmt.Sprintf("GH_AW_PRIVATE_CONNECTOR_SOCKET_DIR_%d", index)
}

// Each broker handles one fixed credential. Only its directory (never an
// assertion, token or OIDC request pair) crosses the runner/adapter boundary.
func (c *Compiler) connectorAzureBrokerSteps(data *WorkflowData, phase string, teardown bool) []string {
	var steps []string
	var peers []string
	if !teardown {
		readers, writers, agentIdentity := c.connectorAzureTierIdentities(data)
		if agentIdentity {
			peers = writers
			if phase == "safe-output" {
				peers = readers
			}
		}
	}
	for _, alias := range sliceutil.SortedKeys(data.Connectors.Resolved) {
		config := data.Connectors.Resolved[alias]
		plan := config.Agent
		if phase == "safe-output" {
			plan = config.SafeOutputs
		}
		if plan == nil {
			continue
		}
		for _, name := range sliceutil.SortedKeys(config.AzureOIDC) {
			secret := connectorAppSecret(alias, name)
			if !slices.Contains(plan.Secrets(), secret) {
				continue
			}
			condition, staged, enabled := connectorCredentialMintCondition(c, data, config, secret, phase)
			if !enabled {
				continue
			}
			if teardown {
				directory := connectorAzureDirectory(secret)
				steps = append(steps, fmt.Sprintf("      - name: Stop connector Azure OIDC broker %s/%s\n", alias, name),
					"        id: "+connectorAppStepID(secret)+"_stop\n",
					"        if: ${{ always() && "+directory+" != '' }}\n",
					"        env:\n", formatYAMLEnv("          ", "GH_AW_CONNECTOR_BROKER_DIRECTORY", "${{ "+directory+" }}"),
					"        run: node \"$RUNNER_TEMP/gh-aw/actions/connector_azure_oidc.cjs\" stop\n")
				continue
			}
			timeout := resolveAgentJobTimeoutValue(data, c.effectiveUseSamples(data))
			if phase == "safe-output" {
				timeout = strconv.Itoa(safeOutputsJobTimeoutMinutes(data))
				if override, ok := builtinJobTimeoutOverride(data, string(constants.SafeOutputsJobName)); ok {
					timeout = override
				}
			}
			azure := config.AzureOIDC[name]
			steps = append(steps, fmt.Sprintf("      - name: Start connector Azure OIDC broker %s/%s\n", alias, name),
				"        id: "+connectorAppStepID(secret)+"\n", condition, "        env:\n",
				formatYAMLEnv("          ", "GH_AW_CONNECTOR_BROKER_TIMEOUT_MINUTES", timeout),
				formatYAMLEnv("          ", "GH_AW_AZURE_TENANT_ID", azure.TenantID),
				formatYAMLEnv("          ", "GH_AW_AZURE_CLIENT_ID", azure.ClientID),
				formatYAMLEnv("          ", "GH_AW_AZURE_SCOPE", azure.Scope))
			if azure.Cloud != "" {
				steps = append(steps, formatYAMLEnv("          ", "GH_AW_AZURE_CLOUD", azure.Cloud))
			}
			if azure.Audience != "" {
				steps = append(steps, formatYAMLEnv("          ", "GH_AW_AZURE_AUDIENCE", azure.Audience))
			}
			// Step-level values for both settings on every route, so a plain route
			// never inherits an Agent ID from workflow, job or runner environment.
			agentRequired := "false"
			if azure.AgentID != "" {
				// Literal marker so an agent ID that resolves empty at runtime fails
				// closed instead of falling back to the blueprint client.
				agentRequired = "true"
			}
			steps = append(steps, formatYAMLEnv("          ", "GH_AW_AZURE_AGENT_ID", azure.AgentID),
				formatYAMLEnv("          ", "GH_AW_AZURE_AGENT_ID_REQUIRED", agentRequired))
			if len(peers) > 0 {
				// The compiler only compares expressions; the broker compares the
				// resolved values so two vars holding the same ID still fail closed.
				steps = append(steps, formatYAMLEnv("          ", "GH_AW_AZURE_PEER_IDS", strings.Join(peers, ",")))
			}
			if condition != "" {
				steps = append(steps, formatYAMLEnv("          ", "GH_AW_CONNECTOR_STAGED", staged))
			}
			steps = append(steps, "        run: node \"$RUNNER_TEMP/gh-aw/actions/connector_azure_oidc.cjs\" start\n")
		}
	}
	return steps
}

func (c *Compiler) connectorAzureBrokerAuditSteps(data *WorkflowData, phase string) ([]string, []string) {
	var started, clean, directories []string
	for _, alias := range sliceutil.SortedKeys(data.Connectors.Resolved) {
		config := data.Connectors.Resolved[alias]
		plan := config.Agent
		if phase == "safe-output" {
			plan = config.SafeOutputs
		}
		if plan == nil {
			continue
		}
		for _, name := range sliceutil.SortedKeys(config.AzureOIDC) {
			secret := connectorAppSecret(alias, name)
			if !slices.Contains(plan.Secrets(), secret) {
				continue
			}
			if _, _, enabled := connectorCredentialMintCondition(c, data, config, secret, phase); !enabled {
				continue
			}
			step := "steps." + connectorAppStepID(secret)
			started = append(started, step+".outcome == 'success'")
			clean = append(clean, "("+step+".outcome == 'skipped' || ("+step+".outcome == 'success' && "+step+"_stop.outcome == 'success'))")
			directories = append(directories, connectorAzureDirectory(secret))
		}
	}
	if len(started) == 0 {
		return nil, nil
	}
	publish := []string{
		"      - name: Publish sanitized Azure token broker evidence\n",
		"        id: publish_azure_broker_audit\n",
		"        if: always()\n",
		"        continue-on-error: true\n",
		"        env:\n",
	}
	for i, directory := range directories {
		publish = append(publish, formatYAMLEnv("          ", fmt.Sprintf("GH_AW_CONNECTOR_AUDIT_DIRECTORY_%d", i), "${{ "+directory+" }}"))
	}
	publish = append(publish,
		"        run: node \"$RUNNER_TEMP/gh-aw/actions/connector_azure_oidc.cjs\" publish\n",
	)
	upload := []string{
		"      - name: Upload Azure token broker " + phase + " evidence\n",
		"        if: ${{ always() && steps.publish_azure_broker_audit.outcome == 'success' && steps.publish_azure_broker_audit.outputs.path != '' && (" + strings.Join(started, " || ") + ") && " + strings.Join(clean, " && ") + " }}\n",
		"        continue-on-error: true\n",
		"        uses: " + c.getActionPin("actions/upload-artifact") + "\n",
		"        with:\n",
		"          name: " + artifactPrefixExprForDownstreamJob(data) + "azure-token-broker-" + phase + "\n",
		"          path: ${{ steps.publish_azure_broker_audit.outputs.path }}\n",
		"          if-no-files-found: ignore\n",
	}
	return publish, upload
}

func (c *Compiler) validateConnectorAzureBoundary(data *WorkflowData) error {
	readers, writers := map[string]struct{}{}, map[string]struct{}{}
	if data.EngineConfig != nil && data.EngineConfig.Auth != nil {
		auth := data.EngineConfig.Auth
		if auth.Type == "github-oidc" && auth.Provider == "azure" {
			readers[azureClientKey(auth.AzureClientID)] = struct{}{}
		}
	}
	for _, config := range data.Connectors.Resolved {
		if config.Inference != nil && config.Inference.Auth != nil {
			readers[azureClientKey(config.Inference.Auth.AzureClientID)] = struct{}{}
		}
		if config.Agent != nil {
			for _, secret := range config.Agent.Secrets() {
				if azure := config.azureRoute(secret); azure != nil {
					addAzureIdentities(readers, azure)
					if !isFirewallEnabled(data) {
						return errors.New("connector Azure OIDC brokers require an enabled sandbox.agent")
					}
					if c.dryRun {
						return errors.New("--dry-run cannot safely execute connector readers using Azure OIDC")
					}
					if err := validateConnectorAzureReaderHost(data); err != nil {
						return err
					}
				}
			}
		}
		if config.SafeOutputs != nil {
			for _, secret := range config.SafeOutputs.Secrets() {
				if azure := config.azureRoute(secret); azure != nil {
					if _, _, live := connectorCredentialMintCondition(c, data, config, secret, "safe-output"); !live {
						continue
					}
					if !isFirewallEnabled(data) {
						return errors.New("connector Azure OIDC brokers require an enabled sandbox.agent")
					}
					addAzureIdentities(writers, azure)
				}
			}
		}
	}
	for client := range writers {
		if _, shared := readers[client]; shared {
			return errors.New("connector Azure OIDC safe outputs require a separate client ID from readers and inference")
		}
	}
	return nil
}

// connectorAzureTierIdentities returns the raw reader and writer Azure identity
// values (client and agent IDs) and whether any connector uses Entra Agent ID.
func (c *Compiler) connectorAzureTierIdentities(data *WorkflowData) (readers, writers []string, agentIdentity bool) {
	readerSet, writerSet := map[string]string{}, map[string]string{}
	add := func(set map[string]string, id string) {
		// Only UUIDs or vars references; never forward other expressions (e.g. secrets) to another job.
		if id = strings.TrimSpace(id); connectorAzureID.MatchString(id) {
			set[azureClientKey(id)] = id
		}
	}
	addRoute := func(set map[string]string, azure *ConnectorAzureOIDC) {
		add(set, azure.ClientID)
		if azure.AgentID != "" {
			add(set, azure.AgentID)
			agentIdentity = true
		}
	}
	if data.EngineConfig != nil && data.EngineConfig.Auth != nil {
		if auth := data.EngineConfig.Auth; auth.Type == "github-oidc" && auth.Provider == "azure" {
			add(readerSet, auth.AzureClientID)
		}
	}
	for _, config := range data.Connectors.Resolved {
		if config.Inference != nil && config.Inference.Auth != nil {
			add(readerSet, config.Inference.Auth.AzureClientID)
		}
		if config.Agent != nil {
			for _, secret := range config.Agent.Secrets() {
				if azure := config.azureRoute(secret); azure != nil {
					addRoute(readerSet, azure)
				}
			}
		}
		if config.SafeOutputs != nil {
			for _, secret := range config.SafeOutputs.Secrets() {
				if azure := config.azureRoute(secret); azure != nil {
					if _, _, live := connectorCredentialMintCondition(c, data, config, secret, "safe-output"); live {
						addRoute(writerSet, azure)
					}
				}
			}
		}
	}
	for _, key := range sliceutil.SortedKeys(readerSet) {
		readers = append(readers, readerSet[key])
	}
	for _, key := range sliceutil.SortedKeys(writerSet) {
		writers = append(writers, writerSet[key])
	}
	return readers, writers, agentIdentity
}

// addAzureIdentities records both the federated client and, when set, the
// Entra agent identity so readers and writers never share either.
func addAzureIdentities(set map[string]struct{}, azure *ConnectorAzureOIDC) {
	set[azureClientKey(azure.ClientID)] = struct{}{}
	if azure.AgentID != "" {
		set[azureClientKey(azure.AgentID)] = struct{}{}
	}
}

func azureClientKey(id string) string {
	return strings.ToLower(strings.Join(strings.Fields(id), ""))
}

func (c *Compiler) validateConnectorAzureBrokerRunners(data *WorkflowData) error {
	for _, phase := range []struct{ name, job string }{
		{"agent", string(constants.AgentJobName)},
		{"safe-output", string(constants.SafeOutputsJobName)},
	} {
		if len(c.connectorAzureBrokerSteps(data, phase.name, false)) == 0 {
			continue
		}
		job, ok := c.jobManager.GetJob(phase.job)
		if ok && strings.TrimSpace(strings.TrimPrefix(job.RunsOn, "runs-on:")) == "windows-latest" {
			return fmt.Errorf("connector Azure OIDC %s requires a non-Windows runner; Windows WSL broker lifecycle is not supported", phase.name)
		}
	}
	return nil
}

func validateConnectorAzureReaderHost(data *WorkflowData) error {
	errHost := errors.New("connector Azure OIDC readers require a built-in sandboxed engine, standard AWF docker runtime and trusted MCP gateway (no custom host access)")
	engine := data.EngineConfig
	if isArcDindTopology(data) {
		return errors.New("connector Azure OIDC readers require privileged local Docker; remove runner.topology: arc-dind")
	}
	if !slices.Contains([]string{"copilot", "claude", "codex", "gemini", "pi"}, ResolveEngineID(data)) ||
		(engine != nil && (engine.IsInlineDefinition || engine.Command != "")) || !isFirewallEnabled(data) ||
		data.Container != "" || data.Services != "" || enclavesEnabled(data) {
		return errHost
	}
	if connectorAzureReaderHasRunnerHooks(data) {
		return errors.New("connector Azure OIDC readers cannot grant job credentials to authored runner steps")
	}
	if engine != nil && len(engine.Env) != 0 {
		return errors.New("connector Azure OIDC readers cannot share a job with engine.env")
	}
	for name := range data.EnvSources {
		if name != "DEBUG" {
			return errors.New("connector Azure OIDC readers permit only DEBUG in workflow env")
		}
	}
	if data.Slices.MCPScripts.Enabled() {
		return errors.New("connector Azure OIDC readers cannot share a job with mcp-scripts")
	}
	firewall := getFirewallConfig(data)
	version := string(constants.DefaultFirewallVersion)
	if firewall != nil && firewall.Version != "" {
		version = firewall.Version
	}
	if !pinnedReleaseVersionPattern.MatchString(version) || !awfVersionAtLeast(firewall, constants.AWFPrivateHostSocketDirsMinVersion) {
		return fmt.Errorf("connector Azure OIDC readers require a pinned AWF release %s or newer for private socket isolation", constants.AWFPrivateHostSocketDirsMinVersion)
	}
	if !awfSupportsExcludeEnv(firewall) {
		return fmt.Errorf("connector Azure OIDC readers require AWF %s or newer to exclude Actions OIDC credentials", constants.AWFExcludeEnvMinVersion)
	}
	if firewall != nil && len(firewall.Args) > 0 {
		return errHost
	}
	if agent := getAgentConfig(data); agent != nil &&
		((agent.ID != "" && agent.ID != "awf") || (agent.Runtime != "" && agent.Runtime != AgentRuntimeDocker) ||
			agent.Command != "" || len(agent.Args)+len(agent.Env)+len(agent.Mounts)+len(agent.Images)+len(agent.AllowHostPorts) != 0) {
		return errHost
	}
	if gateway := data.Slices.Sandbox.MCP; gateway != nil {
		if (gateway.Container != "" && gateway.Container != constants.DefaultMCPGatewayContainer) ||
			gateway.Entrypoint != "" || len(gateway.Args)+len(gateway.EntrypointArgs)+len(gateway.Env)+len(gateway.Mounts) != 0 {
			return errHost
		}
	}
	return validateConnectorAzureReaderTools(data)
}

func validateConnectorAzureReaderTools(data *WorkflowData) error {
	for name, raw := range data.Tools.mcpConnectionTools() {
		if config := data.Connectors.Resolved[name]; config != nil && config.Agent != nil {
			adapter, err := connectorAgentAdapter(config)
			if err != nil {
				return err
			}
			expected, err := json.Marshal(adapter)
			if err != nil {
				return err
			}
			actual, err := json.Marshal(raw)
			if err != nil || !bytes.Equal(expected, actual) {
				return fmt.Errorf("mcp-servers.%s must not override a compiler-owned connector adapter", name)
			}
			continue
		}
		tool, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if mcp, _ := hasMCPConfig(tool); mcp {
			return fmt.Errorf("connector Azure OIDC reader isolation does not permit sibling custom MCP server %q", name)
		}
		for _, field := range []string{"mounts", "args", "entrypointArgs", "proxy-args"} {
			if _, ok := tool[field]; ok {
				return fmt.Errorf("connector Azure OIDC readers cannot share a job with tools.%s.%s", name, field)
			}
		}
	}
	return nil
}

func connectorAzureReaderHasRunnerHooks(data *WorkflowData) bool {
	if data.PreSteps != "" || data.PreAgentSteps != "" || data.PostSteps != "" || data.CustomSteps != "" ||
		hasSecretMaskingSteps(data) {
		return true
	}
	if agentJob, ok := data.Jobs["agent"].(map[string]any); ok {
		_, setupSteps := agentJob["setup-steps"]
		_, preSteps := agentJob["pre-steps"]
		return setupSteps || preSteps
	}
	return false
}
