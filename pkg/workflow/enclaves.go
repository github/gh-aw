package workflow

import (
	stdcmp "cmp"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/feature/enclaves"
)

var enclavesLog = logger.New("workflow:enclaves")

const (
	enclaveMCPServerName          = "awf-enclave"
	enclaveMCPUpstreamURL         = "http://awf-enclave-mcp:8080/mcp"
	enclaveMCPCapabilityEnv       = "AWF_ENCLAVE_MCP_CAPABILITY"
	enclaveMCPGatewayContainerEnv = "AWF_ENCLAVE_MCP_GATEWAY_CONTAINER"
	enclaveMCPGatewayEndpointEnv  = "AWF_ENCLAVE_MCP_GATEWAY_ENDPOINT"
	enclaveMCPGatewayIdentityEnv  = "AWF_ENCLAVE_MCP_GATEWAY_IDENTITY"
	enclaveGitHubMCPAgentIDEnv    = "AWF_ENCLAVE_GITHUB_MCP_AGENT_ID"
	enclaveMCPReadinessTimeoutEnv = "AWF_ENCLAVE_MCP_READINESS_TIMEOUT_MS"
	enclaveMCPDeferredServersEnv  = "GH_AW_MCP_DEFERRED_SERVERS"
	enclaveGitHubDelegationEnv    = "AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_CAPABILITY"
	// enclaveGitHubDelegationControlEndpointEnv identifies the AWF-private control
	// endpoint for mcpg's github-repository-delegation-v1 controller. This is
	// distinct from enclaveMCPGatewayEndpointEnv, which identifies the
	// executor-facing /mcp/awf-enclave data plane. Only the AWF host process
	// receives this variable; it must never reach the primary agent or the
	// enclave executor.
	enclaveGitHubDelegationControlEndpointEnv = "AWF_ENCLAVE_GITHUB_DELEGATION_CONTROL_ENDPOINT"
	enclaveMCPGatewayRunLabel                 = "com.github.gh-aw.mcpg.run"
	enclaveMCPGatewayContainer                = "awmg-mcpg"
	enclaveGitHubIssuesProfile                = enclaves.GitHubIssuesProfile
	enclaveDynamicGitHubPolicy                = enclaves.DynamicGitHubPolicy
	enclaveDynamicController                  = "github-repository-delegation-v1"
	// enclaveDelegationControlAPIBasePath is the fixed HTTP path prefix under which
	// the pinned mcpg build serves its delegation control API, regardless of which
	// controller (e.g. enclaveDynamicController) is being driven. It is not keyed
	// by controller name.
	enclaveDelegationControlAPIBasePath = "/internal/awf-enclave-mcp-control"
	enclaveMCPConnectTimeout            = 120
	enclaveMCPReadinessTimeoutMS        = 120000
	maxEnclaveTimingBucketSeconds       = 4800
	maxDynamicEnclaveTimeoutSeconds     = enclaves.MaxDynamicTimeoutSeconds
	enclaveMCPTransportAllowance        = 60
	// enclaveDelegationControlPortOffset is added to the job's MCP gateway data-plane
	// port to derive the listener port for mcpg's github-repository-delegation-v1
	// control plane. Deriving it from the (per-job configurable) data-plane port,
	// rather than a single fixed literal, avoids a port collision on self-hosted
	// runners that execute multiple concurrent jobs with distinct gateway ports on
	// the same host. The control port is bound separately from MCP_GATEWAY_PORT and
	// published only to host loopback; in bridge mode, co-attached containers can
	// still reach the in-container listener directly, so capability authentication
	// is the enforced control.
	//
	// Contract: this offset only avoids collisions between a single job's own
	// data-plane and control ports. Operators running self-hosted runners with
	// multiple concurrent jobs on the same host must still choose distinct
	// sandbox.mcp.port values that are not exactly enclaveDelegationControlPortOffset
	// apart (e.g. do not pair 8080 and 8090), or the second job's data port
	// collides with the first job's control port; this cross-job collision is an
	// operator responsibility and is not detected or rejected at compile time.
	// validateSandboxConfig only rejects the separate, detectable failure mode of
	// a configured port that would push the derived control port out of the
	// valid TCP range.
	enclaveDelegationControlPortOffset = 10
	// enclaveDelegationStateDir is the protected, persistent mount used for mcpg
	// delegation controller state so that it survives an in-run restart.
	enclaveDelegationStateDir = "${RUNNER_TEMP}/gh-aw/mcpg-delegation"
	// enclaveDelegationRunID is the runtime-resolved identifier for the active
	// envelope's run_id field: "${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}". run_id is
	// a free-form string in mcpg's wire contract, so the hyphenated run/attempt
	// pair is safe here; it uniquely distinguishes this envelope from any stale
	// envelope left in a persistent state directory by a prior, unrelated run.
	enclaveDelegationRunID = "${GITHUB_RUN_ID}-${GITHUB_RUN_ATTEMPT}"
	// enclaveDelegationGeneration is the runtime-resolved monotonic policy
	// generation mcpg parses from MCP_GATEWAY_DELEGATION_GENERATION with
	// strconv.ParseUint(..., 10, 64), so it must be a plain decimal value: a
	// hyphenated identifier (like enclaveDelegationRunID) would fail to parse.
	// GITHUB_RUN_ATTEMPT alone satisfies this: it is stable across an in-attempt
	// restart/recovery within the run, and increments for reruns, giving mcpg a
	// monotonically increasing generation for the lifetime of a persistent state
	// directory.
	enclaveDelegationGeneration = "${GITHUB_RUN_ATTEMPT}"
	// enclaveDelegationExpiresAtEnv holds the runtime-resolved RFC3339 envelope
	// expiry: min(enclaves[].dynamic.expires-at, job-start + enclave.timeout).
	// This keeps checked-in workflows valid without requiring a short-lived
	// absolute compile-time timestamp.
	enclaveDelegationExpiresAtEnv = "MCP_GATEWAY_DELEGATION_EXPIRES_AT"
)

// Type aliases to the enclaves feature slice for compiler adapter and test callers.
type (
	EnclaveRepository            = enclaves.Repository
	EnclaveConfig                = enclaves.Entry
	ScriptEnclaveConfig          = enclaves.ScriptConfig
	AgentEnclaveConfig           = enclaves.AgentConfig
	AgentEnclaveGitHubConfig     = enclaves.AgentGitHubConfig
	AgentEnclaveToolsConfig      = enclaves.AgentToolsConfig
	AgentEnclaveGitHubToolConfig = enclaves.AgentGitHubToolConfig
	DynamicEnclavePolicy         = enclaves.DynamicPolicy
	DynamicEnclaveQuotas         = enclaves.DynamicQuotas
)

func resolveEnclaves(frontmatter map[string]any) (enclaves.Config, error) {
	return decodeSection(frontmatter, enclaves.FieldName, enclaves.Decode)
}

func enclaveGitHubMCPAgentPolicy(workflowData *WorkflowData) MCPGatewayAgentPolicy {
	repos := make([]string, 0)
	tools := enclaves.DefaultAgentGitHubTools()
	minIntegrity := string(GitHubIntegrityApproved)
	if enclave := enclaveStaticGitHubAgentConfig(workflowData); enclave != nil {
		repos = enclave.GitHubAllowedRepos()
		if github := enclave.GitHubTools(); github != nil {
			tools = append([]string(nil), github.Allowed...)
			if github.MinIntegrity != "" {
				minIntegrity = github.MinIntegrity
			}
		}
	}
	return MCPGatewayAgentPolicy{
		Servers: []string{"github"},
		Tools:   map[string][]string{"github": tools},
		AllowOnly: map[string]any{
			"repos":         repos,
			"min-integrity": minIntegrity,
		},
	}
}

func enclavesEnabled(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.Enclaves().Enabled()
}

func enclaveGitHubIssuesEnabled(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.Enclaves().GitHubIssuesEnabled()
}

func enclaveDynamicRepositoryPolicyConfig(workflowData *WorkflowData) *EnclaveConfig {
	if workflowData == nil {
		return nil
	}
	return workflowData.Enclaves.DynamicPolicyEntry()
}

func enclaveDynamicRepositoryPolicyEnabled(input engineInput) bool {
	workflowData := engineSettings(input)
	return workflowData != nil && workflowData.Enclaves().DynamicPolicyEnabled()
}

func enclaveGitHubDelegationEnabled(workflowData *WorkflowData) bool {
	return workflowData != nil && workflowData.Enclaves.GitHubDelegationEnabled()
}

func enclaveStaticGitHubAgentConfig(workflowData *WorkflowData) *EnclaveConfig {
	if workflowData == nil {
		return nil
	}
	return workflowData.Enclaves.StaticGitHubAgent()
}

func enabledEnclaveTools(workflowData *WorkflowData) []string {
	if workflowData == nil {
		return nil
	}
	return workflowData.Enclaves.EnabledTools()
}

func enclaveReadinessTimeoutMS(server *enclaves.ServerConfig) int {
	if server == nil || server.Browser == nil {
		return enclaveMCPReadinessTimeoutMS
	}
	// AWF starts both VMs sequentially and rejects gateway waits over ten minutes.
	seconds := stdcmp.Or(server.ReadinessTimeout, 30) + stdcmp.Or(server.Browser.ReadinessTimeout, 60) + enclaveMCPTransportAllowance
	return min(600000, max(enclaveMCPReadinessTimeoutMS, seconds*1000))
}

func enclaveToolTimeout(workflowData *WorkflowData) int {
	if !enclavesEnabled(workflowData) {
		return 0
	}
	return maxEnclaveTimingBucketSeconds + enclaveMCPTransportAllowance
}

func validateEnclavesConfig(workflowData *WorkflowData) error {
	if !enclavesEnabled(workflowData) {
		return nil
	}
	enclavesLog.Printf("Validating %d enclave config(s)", len(workflowData.Enclaves.Entries))
	if err := validateCloudHypervisorEnclavePrimaryRuntime(workflowData); err != nil {
		return err
	}
	if !isAWFNetworkIsolationEnabled(workflowData) {
		enclavesLog.Print("Rejecting enclaves: AWF network isolation is not enabled")
		return errors.New("enclaves requires AWF network isolation; enable the agent sandbox with a network-isolated runtime such as sandbox.agent.runtime: docker")
	}
	if !workflowFirewallEnabled(workflowData) {
		return errors.New("enclaves requires the AWF firewall; enable network.firewall or remove its false setting")
	}
	if err := workflowData.Enclaves.Validate(); err != nil {
		return err
	}
	if err := validateCloudHypervisorEnclaves(workflowData); err != nil {
		return err
	}
	if !awfSupportsExcludeEnv(getFirewallConfig(workflowData)) {
		return fmt.Errorf("enclaves requires AWF %s or newer to exclude gateway credentials from the agent; update sandbox.agent.version", constants.AWFExcludeEnvMinVersion)
	}
	if server := workflowData.Enclaves.Server(); server != nil {
		// HTTP responses are unmetered. Neither AWF's server broker nor MCPG's
		// repository guards can enforce a finite disclosure budget on them.
		switch server.Sensitivity {
		case "public", "trusted":
			if server.Browser != nil {
				if err := validateEnclaveBrowserImageCompatibility(workflowData); err != nil {
					return err
				}
				return validateEnclaveComponentVersions(workflowData, "enclaves[].server.browser", constants.AWFBrowserEnclaveMinVersion, constants.MCPGServerEnclaveMinVersion)
			}
			return validateEnclaveComponentVersions(workflowData, "enclaves[].server", constants.AWFServerEnclaveMinVersion, constants.MCPGServerEnclaveMinVersion)
		default:
			return fmt.Errorf("enclaves[].server.sensitivity %q requires disclosure controls unavailable for HTTP responses; use a repository enclave for restricted data", server.Sensitivity)
		}
	}
	if err := validateEnclaveTrustedSensitivityVersion(workflowData); err != nil {
		return err
	}
	if err := validateEnclaveGitHubIssuesVersions(workflowData); err != nil {
		return err
	}
	return nil
}

func validateEnclaveBrowserImageCompatibility(workflowData *WorkflowData) error {
	firewall := getFirewallConfig(workflowData)
	awfVersion := getAWFImageTag(firewall)
	if !pinnedReleaseVersionPattern.MatchString(awfVersion) {
		return fmt.Errorf("enclaves[].server.browser requires a pinned AWF release; set sandbox.agent.version to a concrete semantic version at least %s", constants.AWFBrowserEnclaveMinVersion)
	}

	if agent := getAgentConfig(workflowData); agent != nil {
		if image, ok := agent.Images[awfImageRoleEnclaveMcpServer]; ok {
			tag, found := imageReferenceTag(image)
			if !found || !pinnedReleaseVersionPattern.MatchString(tag) ||
				!versionAtLeast(tag, "", string(constants.AWFBrowserEnclaveMinVersion)) {
				return fmt.Errorf("enclaves[].server.browser requires sandbox.agent.images.enclave-mcp-server to use a concrete image tag %s or newer; got %q", constants.AWFBrowserEnclaveMinVersion, image)
			}
		}
	}

	return nil
}

// staticEnclaveGitHubScopeOverrideWarning returns a warning when a static GitHub agent
// enclave shares the GitHub MCP server with a GitHub-enabled primary agent, and an empty
// string otherwise. The gateway's forcePublicRepos safety net can only be disabled for the
// whole gateway, so it must stay enabled to protect the primary agent's read path. In a
// public repository that override rewrites the enclave's allow-only scope to repos="public",
// which silently discards enclaves[].agent.tools.github.allowed-repos and leaves the enclave
// unable to read the declared private repositories.
func staticEnclaveGitHubScopeOverrideWarning(workflowData *WorkflowData) string {
	if !enclaveGitHubIssuesEnabled(workflowData) || !primaryGitHubMCPEnabled(workflowData) {
		return ""
	}
	return "enclaves: a static GitHub agent enclave is combined with primary 'tools.github'. In a public repository " +
		"the MCP gateway forces the GitHub allow-only scope to repos=\"public\", discarding the enclave scope from " +
		"enclaves[].agent.tools.github.allowed-repos (or enclaves[].repos when it is omitted), so the enclave reads " +
		"nothing. Remove primary 'tools.github' (set 'github: false') so the GitHub MCP server serves the enclave " +
		"identity only."
}

func validateEnclaveGitHubIssuesVersions(workflowData *WorkflowData) error {
	if enclave := enclaveStaticGitHubAgentConfig(workflowData); enclave != nil {
		awfMinVersion := constants.AWFEnclaveGitHubIssuesMinVersion
		mcpgMinVersion := constants.MCPGEnclaveGitHubIssuesMinVersion
		fieldPath := fmt.Sprintf("enclaves[].agent.github.cli %q", enclaveGitHubIssuesProfile)
		if enclave.GitHubTools() != nil {
			awfMinVersion = constants.AWFEnclaveAgentToolsMinVersion
			mcpgMinVersion = constants.MCPGEnclaveAgentToolsMinVersion
			fieldPath = "enclaves[].agent.tools.github"
		}
		if err := validateEnclaveComponentVersions(workflowData, fieldPath, awfMinVersion, mcpgMinVersion); err != nil {
			return err
		}
	}
	if enclaveDynamicRepositoryPolicyEnabled(workflowData) {
		return validateEnclaveComponentVersions(
			workflowData,
			"enclaves[].dynamic",
			constants.AWFDynamicRepositoryEnclaveMinVersion,
			constants.MCPGDynamicRepositoryDelegationMinVersion,
		)
	}
	return nil
}

func validateEnclaveComponentVersions(workflowData *WorkflowData, fieldPath string, awfMinVersion, mcpgMinVersion constants.Version) error {
	firewallConfig := getFirewallConfig(workflowData)
	if !awfVersionAtLeast(firewallConfig, awfMinVersion) {
		effectiveVersion := string(constants.DefaultFirewallVersion)
		if firewallConfig != nil && firewallConfig.Version != "" {
			effectiveVersion = firewallConfig.Version
		}
		return fmt.Errorf("%s requires AWF %s or newer, but the effective version is %s", fieldPath, awfMinVersion, effectiveVersion)
	}

	effectiveVersion := effectiveMCPGatewayVersion(workflowData.Sandbox.MCP, workflowData.Enclaves.DynamicPolicyEnabled())
	if !versionAtLeast(effectiveVersion, defaultMCPGatewayVersion(workflowData.Enclaves.DynamicPolicyEnabled()), string(mcpgMinVersion)) {
		return fmt.Errorf("%s requires MCPG %s or newer, but the effective version is %s; set sandbox.mcp.version to %s or newer", fieldPath, mcpgMinVersion, effectiveVersion, mcpgMinVersion)
	}
	return nil
}

func validateEnclaveTrustedSensitivityVersion(workflowData *WorkflowData) error {
	if workflowData == nil || !workflowData.Enclaves.HasTrustedSensitivity() {
		return nil
	}
	firewallConfig := getFirewallConfig(workflowData)
	if !awfVersionAtLeast(firewallConfig, constants.AWFEnclaveTrustedSensitivityMinVersion) {
		effectiveVersion := string(constants.DefaultFirewallVersion)
		if firewallConfig != nil && firewallConfig.Version != "" {
			effectiveVersion = firewallConfig.Version
		}
		return fmt.Errorf("enclaves[].repos sensitivity %q requires AWF %s or newer, but the effective version is %s", "trusted", constants.AWFEnclaveTrustedSensitivityMinVersion, effectiveVersion)
	}
	return nil
}

func buildAWFEnclavesConfig(config enclaves.Config) []map[string]any {
	if !config.Enabled() {
		return nil
	}
	result := make([]map[string]any, 0, len(config.Entries))
	for _, enclave := range config.Entries {
		enclaveType, ok := enclave.Executor()
		if !ok {
			continue
		}
		values := make(map[string]any)
		addEnclaveInt(values, "timeout", enclave.Timeout)
		if enclave.Server != nil {
			values["server"] = enclave.Server.AWFConfig()
			result = append(result, values)
			continue
		}
		if enclave.Dynamic != nil {
			values["dynamic"] = buildAWFDynamicEnclavePolicy(enclave)
		} else {
			repos := make([]map[string]any, 0, len(enclave.Repos))
			for _, repo := range enclave.Repos {
				repos = append(repos, map[string]any{"repo": repo.Repo, "sensitivity": repo.Sensitivity})
			}
			values["repos"] = repos
		}
		addEnclaveString(values, "runtime", enclave.Runtime)
		addEnclaveString(values, "image", enclave.Image)
		addEnclaveString(values, "memoryLimit", enclave.MemoryLimit)
		addEnclaveString(values, "cpuLimit", enclave.CPULimit)
		addEnclaveInt(values, "pidsLimit", enclave.PIDsLimit)
		addEnclaveString(values, "tmpfsLimit", enclave.TmpfsLimit)
		addEnclaveInt(values, "maxOutputBytes", enclave.MaxOutputBytes)
		addEnclaveInt(values, "maxInvocations", enclave.MaxInvocations)
		if enclaveType == "script" {
			script := make(map[string]any)
			addEnclaveInt(script, "maxScriptBytes", enclave.Script.MaxScriptBytes)
			values["script"] = script
		} else {
			agent := make(map[string]any)
			addEnclaveString(agent, "engine", enclave.Agent.Engine)
			addEnclaveString(agent, "profile", enclave.Agent.Profile)
			addEnclaveString(agent, "model", enclave.Agent.Model)
			addEnclaveInt(agent, "maxTaskBytes", enclave.Agent.MaxTaskBytes)
			addEnclaveInt(agent, "maxModelRequests", enclave.Agent.MaxModelRequests)
			addEnclaveInt(agent, "maxModelTokens", enclave.Agent.MaxModelTokens)
			if githubTools := enclave.GitHubTools(); githubTools != nil {
				github := map[string]any{
					"allowed":      stringSliceOrEmpty(githubTools.Allowed),
					"allowedRepos": stringSliceOrEmpty(enclave.GitHubAllowedRepos()),
				}
				addEnclaveString(github, "minIntegrity", githubTools.MinIntegrity)
				agent["tools"] = map[string]any{"github": github}
			} else if enclave.Agent.GitHub != nil {
				agent["github"] = map[string]any{"cli": enclave.Agent.GitHub.CLI}
			}
			values["agent"] = agent
		}
		result = append(result, values)
	}
	enclavesLog.Printf("Built %d AWF enclave config(s) from %d entries", len(result), len(config.Entries))
	return result
}

func buildAWFDynamicEnclavePolicy(enclave *EnclaveConfig) map[string]any {
	policy := enclave.Dynamic
	return map[string]any{
		"allowedOwners":       stringSliceOrEmpty(policy.AllowedOwners),
		"allowedRepositories": stringSliceOrEmpty(policy.AllowedRepositories),
		"sensitivity":         policy.Sensitivity,
		"executor":            "agent",
		"githubPolicy": map[string]any{
			"version": enclaveDynamicGitHubPolicy,
			"tools":   enclaves.DefaultAgentGitHubTools(),
		},
		"maxRepositories": policy.MaxRepositories,
		"limits": map[string]any{
			"timeoutSeconds":   enclave.Timeout,
			"memoryLimit":      enclave.MemoryLimit,
			"cpuLimit":         enclave.CPULimit,
			"pidsLimit":        enclave.PIDsLimit,
			"tmpfsLimit":       enclave.TmpfsLimit,
			"maxOutputBytes":   enclave.MaxOutputBytes,
			"maxTaskBytes":     enclave.Agent.MaxTaskBytes,
			"maxModelRequests": enclave.Agent.MaxModelRequests,
			"maxModelTokens":   enclave.Agent.MaxModelTokens,
		},
		"quotas": map[string]any{
			"maxInvocations":      policy.Quotas.MaxInvocations,
			"maxOutputBytes":      policy.Quotas.MaxOutputBytes,
			"maxExecutionSeconds": policy.Quotas.MaxExecutionSeconds,
		},
		"auditLabels": append([]string(nil), policy.AuditLabels...),
		"expiresAt":   policy.ExpiresAt,
	}
}

// buildMCPGatewayDelegationEnvelope produces the immutable envelope handed to mcpg's
// github-repository-delegation-v1 controller via MCP_GATEWAY_DELEGATION_ENVELOPE.
// The envelope represents owner-scoped runtime discovery, an optional exact repository
// allowlist, the bounded dynamic schema-hash capacity, the exact v1 tool policy, the
// maximum identity TTL, and the runtime expiry, without broadening authority beyond
// what enclaves[].dynamic declares at compile time.
//
// Field names and shape match mcpg's delegation.Envelope wire contract exactly:
// mcpg decodes this JSON with DisallowUnknownFields, so any key outside this exact
// snake_case set (run_id, enclave_backend, allowed_owners, allowed_repositories,
// tool_policy, allowed_schema_hashes, max_dynamic_schema_hashes, max_identity_ttl,
// expires_at) causes the gateway to reject the envelope at startup.
//
// max_identity_ttl uses seconds, matching enclaves[].timeout and the mcpg
// delegation wire contract. The runtime envelope expiry clamp (expires_at /
// MCP_GATEWAY_DELEGATION_EXPIRES_AT / buildDynamicEnclaveExpiryScript) uses
// the workflow timeout instead, so the envelope remains valid for the job.
func buildMCPGatewayDelegationEnvelope(enclave *EnclaveConfig) map[string]any {
	policy := enclave.Dynamic
	return map[string]any{
		"run_id":               enclaveDelegationRunID,
		"enclave_backend":      "github",
		"allowed_owners":       stringSliceOrEmpty(policy.AllowedOwners),
		"allowed_repositories": stringSliceOrEmpty(policy.AllowedRepositories),
		"tool_policy":          enclaveDynamicGitHubPolicy,
		// allowed_schema_hashes starts empty: mcpg's controller admits schema
		// hashes dynamically at runtime, up to max_dynamic_schema_hashes, rather
		// than requiring them to be pre-enumerated at compile time.
		"allowed_schema_hashes": []string{},
		// max_dynamic_schema_hashes bounds the number of distinct runtime schema
		// hashes mcpg may admit for this envelope; it is sourced from the compiled
		// enclaves[].dynamic.max-repositories limit (DynamicEnclavePolicy.MaxRepositories),
		// since each admitted repository corresponds to exactly one schema hash.
		"max_dynamic_schema_hashes": policy.MaxRepositories,
		"max_identity_ttl":          enclave.Timeout,
		"expires_at":                "${" + enclaveDelegationExpiresAtEnv + "}",
	}
}

// buildDynamicEnclaveExpiryScript emits the shell lines that resolve the
// runtime/job-relative envelope expiry contract: the effective expiry is the
// earlier of the compiled enclaves[].dynamic.expires-at upper bound and
// job-start + workflow timeout, so it can never exceed the job lifetime
// regardless of how stale a checked-in absolute timestamp has grown.
func buildDynamicEnclaveExpiryScript(workflowData *WorkflowData, enclave *EnclaveConfig) (string, error) {
	var script strings.Builder
	// Canonicalize the compiled expires-at to a UTC whole-second RFC3339 "...Z"
	// value before embedding it: validateEnclavesConfig accepts any RFC3339
	// timestamp (including non-UTC offsets and fractional seconds), but the BSD
	// date fallback below only parses that exact whole-second UTC form. Doing the
	// canonicalization here in Go (rather than widening the BSD date format
	// string) keeps the fallback exact and covers the full accepted syntax.
	// validateEnclavesConfig already guarantees enclave.Dynamic.ExpiresAt parses as
	// RFC3339, so a failure here indicates an internal invariant violation, not a
	// user error; surface it rather than silently falling back to the raw,
	// possibly non-canonical value (which would reintroduce the BSD parsing bug).
	parsed, err := time.Parse(time.RFC3339, enclave.Dynamic.ExpiresAt)
	if err != nil {
		return "", fmt.Errorf("internal error: enclaves[].dynamic.expires-at %q failed RFC3339 parsing after compile-time validation: %w", enclave.Dynamic.ExpiresAt, err)
	}
	expiresAt := parsed.UTC().Truncate(time.Second).Format("2006-01-02T15:04:05Z")
	escapedExpiresAt := shellEscapeArg(expiresAt)
	fallbackTimeoutMinutes := int(constants.DefaultAgenticWorkflowTimeout / time.Minute)
	if timeoutValue := strings.TrimSpace(resolveStepTimeoutValue(workflowData.TimeoutMinutes)); timeoutValue != "" {
		if timeoutMinutes, err := strconv.Atoi(timeoutValue); err == nil && timeoutMinutes > 0 {
			fallbackTimeoutMinutes = timeoutMinutes
		}
	}
	fmt.Fprintf(&script, "          GH_AW_ENCLAVE_DYNAMIC_JOB_EXPIRES_EPOCH=$(( $(date -u +%%s) + (${GH_AW_TIMEOUT_MINUTES:-%d} * 60) ))\n", fallbackTimeoutMinutes)
	// date -u -d is GNU coreutils syntax (Linux runners); fall back to BSD date's
	// -j -f for portability, matching the pattern used elsewhere in this repo for
	// parsing RFC3339 timestamps into epoch seconds on macOS runners.
	fmt.Fprintf(&script, "          GH_AW_ENCLAVE_DYNAMIC_CONFIGURED_EXPIRES_EPOCH=$(date -u -d %s +%%s 2>/dev/null || date -u -j -f \"%%Y-%%m-%%dT%%H:%%M:%%SZ\" %s +%%s)\n", escapedExpiresAt, escapedExpiresAt)
	script.WriteString("          if [ \"$GH_AW_ENCLAVE_DYNAMIC_CONFIGURED_EXPIRES_EPOCH\" -lt \"$GH_AW_ENCLAVE_DYNAMIC_JOB_EXPIRES_EPOCH\" ]; then\n")
	script.WriteString("            GH_AW_ENCLAVE_DYNAMIC_EXPIRES_EPOCH=\"$GH_AW_ENCLAVE_DYNAMIC_CONFIGURED_EXPIRES_EPOCH\"\n")
	script.WriteString("          else\n")
	script.WriteString("            GH_AW_ENCLAVE_DYNAMIC_EXPIRES_EPOCH=\"$GH_AW_ENCLAVE_DYNAMIC_JOB_EXPIRES_EPOCH\"\n")
	script.WriteString("          fi\n")
	fmt.Fprintf(&script, "          %s=$(date -u -d \"@$GH_AW_ENCLAVE_DYNAMIC_EXPIRES_EPOCH\" +%%Y-%%m-%%dT%%H:%%M:%%SZ 2>/dev/null || date -u -r \"$GH_AW_ENCLAVE_DYNAMIC_EXPIRES_EPOCH\" +%%Y-%%m-%%dT%%H:%%M:%%SZ)\n", enclaveDelegationExpiresAtEnv)
	fmt.Fprintf(&script, "          export %s\n", enclaveDelegationExpiresAtEnv)
	return script.String(), nil
}

func stringSliceOrEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return append([]string(nil), values...)
}

func addEnclaveString(values map[string]any, key, value string) {
	if value != "" {
		values[key] = value
	}
}

func addEnclaveInt(values map[string]any, key string, value int) {
	if value != 0 {
		values[key] = value
	}
}

func writeEnclaveMCPJSON(yaml *strings.Builder, workflowData *WorkflowData, isLast bool) {
	fmt.Fprintf(yaml, "              %q: {\n", enclaveMCPServerName)
	yaml.WriteString("                \"type\": \"http\",\n")
	fmt.Fprintf(yaml, "                \"url\": %q,\n", enclaveMCPUpstreamURL)
	fmt.Fprintf(yaml, "                \"headers\": {\"Authorization\": \"Bearer \\${%s}\"},\n", enclaveMCPCapabilityEnv)
	fmt.Fprintf(yaml, "                \"tools\": [")
	for i, tool := range enabledEnclaveTools(workflowData) {
		if i > 0 {
			yaml.WriteString(", ")
		}
		fmt.Fprintf(yaml, "%q", tool)
	}
	yaml.WriteString("],\n")
	fmt.Fprintf(yaml, "                \"connectTimeout\": %d,\n", enclaveMCPConnectTimeout)
	fmt.Fprintf(yaml, "                \"toolTimeout\": %d\n", enclaveToolTimeout(workflowData))
	yaml.WriteString("              }")
	if !isLast {
		yaml.WriteString(",")
	}
	yaml.WriteString("\n")
}
