package workflow

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	tokenperms "github.com/github/gh-aw/pkg/workflow/permissions"
)

func (c *compilation) buildAgentRateLimitSteps(data *WorkflowData) executionStepPair {
	setup := gatewaySetupServers(data)
	if !slices.Contains(setup.names, "github") {
		return executionStepPair{}
	}
	// Both snapshots must observe the same identity and token precedence as GitHub MCP.
	token := collectMCPEnvironmentVariables(setup.tools, setup.names, data, false)["GITHUB_MCP_SERVER_TOKEN"]
	pin := c.getCachedActionPin("actions/github-script", data)
	snapshot := func(phase, condition string) string {
		return "      - name: Log GitHub rate limits at agent " + phase + "\n" + condition +
			"        continue-on-error: true\n" +
			"        uses: " + pin + "\n" +
			"        with:\n" +
			"          github-token: " + token + "\n" +
			"          script: |\n" +
			"            const { setupGlobals } = require('" + path.Join(SetupActionDestination, "setup_globals.cjs") + "');\n" +
			"            setupGlobals(core, github, context, exec, io, getOctokit);\n" +
			"            const { fetchAndLogRateLimit } = require('" + path.Join(SetupActionDestination, "github_rate_limit_logger.cjs") + "');\n" +
			"            await fetchAndLogRateLimit(github, 'agent_" + phase + "', true);\n"
	}
	return executionStepPair{before: snapshot("start", ""), after: snapshot("end", "        if: always()\n")}
}

// githubLockdownDetectionStepEnabled reports whether the determine-automatic-lockdown step
// is generated for a workflow. Consumers that reference the step outputs (guard policies,
// guard environment variables) must check this first: a GitHub MCP server can also be
// rendered purely to serve an enclave identity, in which case the step is absent and its
// outputs would expand to empty strings at runtime.
// Dynamic enclaves also need the workflow repository's visibility for Safe Outputs.
func githubLockdownDetectionStepEnabled(data *WorkflowData) bool {
	if data == nil {
		return false
	}
	if enclaveDynamicRepositoryPolicyEnabled(data) {
		return true
	}
	// A static enclave-only GitHub backend still needs the target repository's visibility
	// for its safe-outputs write-sink policy, even when the primary agent has no GitHub
	// MCP access at all (tools.github: false). Generate the step in that case too, so the
	// write-sink policy's sink-visibility field always has a valid producer step.
	//
	// This intentionally checks staticEnclaveWriteSinkGuardPolicy(data) != nil rather than
	// the broader githubBackendIsEnclaveOnly(data) helper: the latter is true whenever an
	// enclave-only backend exists at all, even one with no allowed repos (in which case
	// staticEnclaveWriteSinkGuardPolicy returns nil because there is no write-sink policy to
	// populate). Using the broader helper here would generate this step needlessly for those
	// repo-less configurations. githubBackendIsEnclaveOnly remains the right check for the
	// separate question of "does the primary GitHub MCP server's own guard policy come from
	// this step's outputs" (see githubGuardPoliciesFromStep and collectMCPEnvironmentVariables),
	// which is unrelated to whether the step itself needs to exist for sink-visibility.
	if staticEnclaveWriteSinkGuardPolicy(data) != nil {
		return true
	}
	tools := data.EffectiveTools()
	if tools.GitHub != nil {
		return true
	}
	// Default-tool resolution removes the "github" key when tools.github is false, so an
	// absent key is only a refusal when it was explicitly disabled in the frontmatter.
	_, explicitlyDisabled := tools.ExplicitlyDisabledTools["github"]
	return !explicitlyDisabled && !tools.IsDisabled("github")
}

// githubLockdownStepConfiguredGuardValues extracts the guard policy configuration already
// present in the GitHub tool config, so the determine-automatic-lockdown step can detect
// which fields are configured and avoid overriding them.
func githubLockdownStepConfiguredGuardValues(githubTool any) (minIntegrity string, repos string, privateToPublicFlowsAllow bool) {
	toolConfig, ok := githubTool.(map[string]any)
	if !ok {
		return "", "", false
	}
	if v, exists := toolConfig["min-integrity"]; exists {
		minIntegrity = serializeEnvStringValue(v)
	}
	if v, exists := githubGuardRepositoryScope(toolConfig); exists {
		repos = serializeEnvStringValue(v)
	}
	// Detect private-to-public-flows: allow to inform the default repos value.
	// When set to "allow", the user has explicitly opted in to cross-visibility data
	// flows, so the repos default should be "all" rather than "public" even for
	// public repositories.
	if ptpFlows, _ := toolConfig["private-to-public-flows"].(string); ptpFlows == "allow" {
		privateToPublicFlowsAllow = true
	}
	return minIntegrity, repos, privateToPublicFlowsAllow
}

// generateGitHubMCPLockdownDetectionStep generates a step to determine the repository visibility
// and automatic guard policy for the GitHub MCP server.
// This step is added when GitHub tool is enabled. It always runs to:
//   - Output the repository visibility (used as sink-visibility in the mcpg config at runtime)
//   - Auto-configure guard policies (min-integrity, repos) when not explicitly set in the workflow
//
// For public repositories, the step automatically sets min-integrity to "approved" and
// repos to "all" if they are not already configured.
// This applies regardless of whether a GitHub App token is configured, because repo-scoping
// is not a substitute for author-integrity filtering inside a repository.
func (c *compilation) generateGitHubMCPLockdownDetectionStep(yaml *strings.Builder, data *WorkflowData) error {
	githubTool := data.EffectiveTools().GitHub.ToMap()
	if !githubLockdownDetectionStepEnabled(data) {
		githubConfigLog.Print("Skipping GitHub MCP lockdown detection step: GitHub tool not enabled")
		return nil
	}

	// NOTE: Do NOT skip this step when guard policies are explicitly configured.
	// Even when min-integrity/repos are hardcoded, the step must still run to output
	// the repository visibility via steps.determine-automatic-lockdown.outputs.visibility,
	// which is referenced as sink-visibility in safe-outputs and other MCP server guard
	// policies. Removing the step while leaving those references in place breaks workflows
	// at runtime with undefined step output errors.
	githubConfigLog.Print("Generating automatic guard policy determination step for GitHub MCP server")

	// Resolve the latest version of actions/github-script
	actionRepo := "actions/github-script"
	actionVersion := string(constants.DefaultGitHubScriptVersion)
	pinnedAction, err := c.getActionPinWithData(actionRepo, actionVersion, data)
	if err != nil {
		githubConfigLog.Printf("Failed to resolve %s@%s: %v", actionRepo, actionVersion, err)
		if c.pinServices().hasExactActionPinMapping(actionRepo, actionVersion, data) {
			return fmt.Errorf("failed to resolve mapped action %s@%s: %w", actionRepo, actionVersion, err)
		} else {
			// In strict mode, this error would have been returned by getActionPinWithData.
			// In normal mode, we fall back to using the version tag without pinning.
			pinnedAction = fmt.Sprintf("%s@%s", actionRepo, actionVersion)
		}
	}
	if pinnedAction == "" && c.pinServices().hasExactActionPinMapping(actionRepo, actionVersion, data) {
		return fmt.Errorf("failed to resolve mapped action %s@%s: target has no available pin", actionRepo, actionVersion)
	}

	configuredMinIntegrity, configuredRepos, privateToPublicFlowsAllow := githubLockdownStepConfiguredGuardValues(githubTool)

	// Generate the step using the determine_automatic_lockdown.cjs action
	stepName := "      - name: Determine automatic lockdown mode for GitHub MCP Server"
	if c.pinServices().hasExactActionPinMapping(actionRepo, actionVersion, data) {
		stepName += exactPinMappingMarker
	}
	yaml.WriteString(stepName + "\n")
	yaml.WriteString("        id: determine-automatic-lockdown\n")
	fmt.Fprintf(yaml, "        uses: %s\n", pinnedAction)
	yaml.WriteString("        env:\n")
	yaml.WriteString("          GH_AW_GITHUB_TOKEN: ${{ secrets.GH_AW_GITHUB_TOKEN }}\n")
	yaml.WriteString("          GH_AW_GITHUB_MCP_SERVER_TOKEN: ${{ secrets.GH_AW_GITHUB_MCP_SERVER_TOKEN }}\n")
	if configuredMinIntegrity != "" {
		fmt.Fprintf(yaml, "          GH_AW_GITHUB_MIN_INTEGRITY: %s\n", quoteYAMLEnvValue(configuredMinIntegrity))
	}
	if configuredRepos != "" {
		fmt.Fprintf(yaml, "          GH_AW_GITHUB_REPOS: %s\n", quoteYAMLEnvValue(configuredRepos))
	}
	if privateToPublicFlowsAllow {
		yaml.WriteString("          GH_AW_PRIVATE_TO_PUBLIC_FLOWS: " + quoteYAMLEnvValue("allow") + "\n")
	}
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const determineAutomaticLockdown = require('${{ runner.temp }}/gh-aw/actions/determine_automatic_lockdown.cjs');\n")
	yaml.WriteString("            await determineAutomaticLockdown(github, context, core);\n")
	return nil
}

// serializeEnvStringValue converts a workflow config value to a string suitable for a
// YAML env variable. Strings are returned as-is; slices are JSON-encoded so that
// e.g. ["github/gh-aw", "github/*"] becomes `["github/gh-aw","github/*"]`.
func serializeEnvStringValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(encoded)
	}
}

// quoteYAMLEnvValue wraps a string in single quotes for safe use as a YAML scalar env value.
// This prevents YAML from misinterpreting values that look like sequences (e.g. JSON arrays).
// Single quotes in the value are escaped by doubling them per YAML 1.2 spec.
func quoteYAMLEnvValue(s string) string {
	// Escape embedded single quotes by doubling them
	escaped := strings.ReplaceAll(s, "'", "''")
	return "'" + escaped + "'"
}

// generateGitHubMCPAppTokenMintingSteps returns the YAML steps to mint a GitHub App token
// for the GitHub MCP server. The steps are generated with id: github-mcp-app-token and
// permissions derived from the agent job's declared permissions plus any extra permissions
// configured under tools.github.github-app.permissions.
//
// The returned steps are added directly to the agent job so that the minted token is
// available as steps.github-mcp-app-token.outputs.token within that job.
// Minting happens inside the agent job (not the activation job) because
// actions/create-github-app-token calls ::add-mask:: on the produced token, and the
// GitHub Actions runner silently drops masked values when used as job outputs (runner v2.308+).
func (c *compilation) generateGitHubMCPAppTokenMintingSteps(data *WorkflowData) []string {
	if usesTokenBrokerGitHubTool(data) {
		return c.buildGitHubBrokerTokenStep(data, "github-mcp-app-token")
	}
	if data.Tools == nil || data.Tools.GitHub == nil || data.Tools.GitHub.GitHubApp == nil {
		githubConfigLog.Print("Skipping GitHub MCP app token minting: no github-app configuration on GitHub tool")
		return nil
	}

	app := data.Tools.GitHub.GitHubApp
	if isGitHubAppTokenForCLIProxy(data) && isCliProxyNeeded(data) && app.ShouldIgnoreMissingKey() {
		appCopy := *app
		appCopy.IgnoreIfMissing = false
		app = &appCopy
	}
	githubConfigLog.Printf("Generating GitHub App token minting step for GitHub MCP server: client-id=%s", app.AppID)

	// App overrides must not change the workflow or agent permissions.
	permissions := data.Permissions.Clone()

	// Apply extra permissions from github-app.permissions (nested wins over job-level)
	if len(app.Permissions) > 0 {
		githubConfigLog.Printf("Applying %d extra permissions from github-app.permissions", len(app.Permissions))
		for key, val := range app.Permissions {
			scope := tokenperms.ParseScope(key)
			if scope == "" {
				msg := fmt.Sprintf("Unknown permission scope %q in tools.github.github-app.permissions. Valid scopes include: members, organization-administration, team-discussions, organization-members, administration, etc.", key)
				c.emitDiagnostic(console.FormatWarningMessage(msg))
				continue
			}
			level := strings.ToLower(strings.TrimSpace(val))
			if level != string(PermissionRead) && level != string(PermissionNone) {
				msg := fmt.Sprintf("Unknown permission level %q for scope %q in tools.github.github-app.permissions. Valid levels are: read, none.", val, key)
				c.emitDiagnostic(console.FormatWarningMessage(msg))
				continue
			}
			permissions.Set(scope, PermissionLevel(level))
		}
	}

	// Generate the token minting step using the existing helper from safe_outputs_app.go
	rawSteps := c.buildGitHubAppTokenMintStepForJob(
		"agent",
		app,
		permissions,
		"",
		inferSingleCheckoutRepositoryForGitHubAppOwner(data),
		"Generate GitHub App token",
		"github-mcp-app-token",
	)
	return rawSteps
}

// generateParseGuardVarsStep generates a step that parses the blocked-users, trusted-users, and
// approval-labels variables at runtime into proper JSON arrays.
//
// The step is only emitted when explicit guard policies are configured (min-integrity or
// allowed-repos set), because only then does the guard-policies block reference
// `steps.parse-guard-vars.outputs.*`.
//
// The step runs parse_guard_list.sh which:
//   - Accepts GH_AW_BLOCKED_USERS_EXTRA / GH_AW_TRUSTED_USERS_EXTRA / GH_AW_APPROVAL_LABELS_EXTRA
//     for compile-time static items or user-provided expressions.
//   - Accepts GH_AW_BLOCKED_USERS_VAR / GH_AW_TRUSTED_USERS_VAR / GH_AW_APPROVAL_LABELS_VAR for
//     the GH_AW_GITHUB_* org/repo variable fallbacks.
//   - Splits all inputs on commas and newlines, trims whitespace, removes empty entries.
//   - Outputs `blocked_users`, `trusted_users`, and `approval_labels` as JSON arrays via $GITHUB_OUTPUT.
//   - Fails the step if any item is invalid.
//
// parseGuardVarsStepExtraValues resolves the compile-time values of the integrity filter
// lists. Static frontmatter lists are joined as comma-separated values, while user-provided
// GitHub Actions expressions are passed verbatim so GitHub Actions evaluates them.
func parseGuardVarsStepExtraValues(data *WorkflowData) (blockedUsers string, trustedUsers string, approvalLabels string) {
	if data.Tools == nil || data.Tools.GitHub == nil {
		return "", "", ""
	}
	gh := data.Tools.GitHub
	switch {
	case len(gh.BlockedUsers) > 0:
		blockedUsers = strings.Join(gh.BlockedUsers, ",")
	case gh.BlockedUsersExpr != "":
		blockedUsers = gh.BlockedUsersExpr
	}
	switch {
	case len(gh.TrustedUsers) > 0:
		trustedUsers = strings.Join(gh.TrustedUsers, ",")
	case gh.TrustedUsersExpr != "":
		trustedUsers = gh.TrustedUsersExpr
	}
	switch {
	case len(gh.ApprovalLabels) > 0:
		approvalLabels = strings.Join(gh.ApprovalLabels, ",")
	case gh.ApprovalLabelsExpr != "":
		approvalLabels = gh.ApprovalLabelsExpr
	}
	return blockedUsers, trustedUsers, approvalLabels
}

func (c *compilerInputs) generateParseGuardVarsStep(yaml *strings.Builder, data *WorkflowData) {
	githubToolMap := data.EffectiveTools().GitHub.ToMap()
	if githubToolMap == nil {
		githubConfigLog.Print("Skipping parse-guard-vars step: GitHub tool not enabled")
		return
	}

	// Only generate the step when guard policies are configured.
	if len(getGitHubGuardPolicies(githubToolMap)) == 0 {
		githubConfigLog.Print("Skipping parse-guard-vars step: no explicit guard policies configured")
		return
	}

	githubConfigLog.Print("Generating parse-guard-vars step for blocked-users, trusted-users and approval-labels")

	// Determine the compile-time static values (or user expression) for each field.
	// These come from the parsed tools config so we don't lose data from the raw map.
	blockedUsersExtra, trustedUsersExtra, approvalLabelsExtra := parseGuardVarsStepExtraValues(data)

	yaml.WriteString("      - name: Parse integrity filter lists\n")
	yaml.WriteString("        id: parse-guard-vars\n")
	yaml.WriteString("        env:\n")

	if blockedUsersExtra != "" {
		fmt.Fprintf(yaml, "          GH_AW_BLOCKED_USERS_EXTRA: %s\n", blockedUsersExtra)
	}
	fmt.Fprintf(yaml, "          GH_AW_BLOCKED_USERS_VAR: ${{ vars.%s || '' }}\n", constants.EnvVarGitHubBlockedUsers)

	if trustedUsersExtra != "" {
		fmt.Fprintf(yaml, "          GH_AW_TRUSTED_USERS_EXTRA: %s\n", trustedUsersExtra)
	}
	fmt.Fprintf(yaml, "          GH_AW_TRUSTED_USERS_VAR: ${{ vars.%s || '' }}\n", constants.EnvVarGitHubTrustedUsers)

	if approvalLabelsExtra != "" {
		fmt.Fprintf(yaml, "          GH_AW_APPROVAL_LABELS_EXTRA: %s\n", approvalLabelsExtra)
	}
	fmt.Fprintf(yaml, "          GH_AW_APPROVAL_LABELS_VAR: ${{ vars.%s || '' }}\n", constants.EnvVarGitHubApprovalLabels)

	yaml.WriteString("        run: bash \"${RUNNER_TEMP}/gh-aw/actions/parse_guard_list.sh\"\n")
}
