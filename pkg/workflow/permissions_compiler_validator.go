// This file contains the validatePermissions compiler validator, extracted from
// compiler_validators.go for single-responsibility maintenance per AGENTS.md.
//
// # Permission Validation
//
// validatePermissions orchestrates all permission-related checks in the compilation
// pipeline. It is called from validateWorkflowData (compiler_orchestrator.go) and
// returns the parsed *Permissions object for reuse in later validation steps.
//
// # Validation Sequence
//
// The following checks are performed in order:
//
//  1. Dangerous permissions — rejects globally-dangerous permission combinations.
//  2. GitHub App-only permissions — ensures a GitHub App is configured when
//     App-only permission scopes are requested.
//  3. GitHub MCP App write restriction — rejects "write" in
//     tools.github.github-app.permissions.
//  4. Unsupported github-app.permissions contexts — emits a warning when the
//     github-app.permissions field is used in a context that does not support it.
//  5. workflow_run branch restrictions — validates that workflow_run triggers carry
//     explicit branch filters to prevent untrusted-code execution.
//  6. pull_request_target security — warns (strict) or errors when checkout is not
//     disabled, because running with write permissions on untrusted PR code is a
//     critical "pwn request" vulnerability.
//  7. GitHub MCP toolset permission alignment — validates that the workflow's
//     declared permissions cover the read/write requirements of all enabled toolsets.
//  8. id-token: write permission enforcement — rejects workflows that use OIDC auth
//     (native engine, HTTP MCP server, or OTLP) without `permissions.id-token: write`.
//     Selected connector inference instead grants this permission on the executing jobs.
//  9. HTTP MCP OIDC AWF version gate — rejects legacy firewall.version pins when an
//     HTTP MCP server uses `auth.type: github-oidc`, because --exclude-env (required
//     to keep Actions OIDC credentials out of the agent container) is only available
//     in AWF v0.25.3+.
//  10. id-token: write info — emits a security reminder when OIDC tokens are
//     requested, because they can be used to authenticate to cloud providers.
//
// # Strict Mode
//
// When the Compiler is running in strict mode (c.effectiveStrictMode() == true), missing
// permissions for GitHub MCP toolsets are promoted to hard errors, except when all
// enabled toolsets are default-only toolsets (which are downgraded back to warnings
// to avoid blocking legacy workflows that relied on automatic permission injection).
package workflow

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

var permissionsCompilerLog = logger.New("workflow:permissions_compiler_validator")

// validatePermissions validates all permission-related configuration: dangerous
// permissions, GitHub App-only constraints, MCP app write restrictions, workflow_run
// branch security, GitHub MCP toolset permissions, and the id-token write reminder.
// It returns the parsed *Permissions for reuse in subsequent validation steps.
func (c *compilation) validatePermissions(workflowData *WorkflowData, markdownPath string) (*Permissions, error) { //nolint:largefunc // Orchestrates the ordered permission validation pipeline.
	workflowPermissions := workflowData.Permissions
	if workflowPermissions == nil {
		workflowPermissions = permissions.New()
	}

	// Validate permission scope names for typos (e.g. "contnts" → "contents")
	workflowLog.Printf("Validating permission scope names")
	scopeErr := workflowPermissions.ScopeErr
	if scopeErr == nil {
		scopeErr = validatePermissionScopeNames(workflowPermissions.Permissions)
	}
	if scopeErr != nil {
		return nil, formatCompilerError(markdownPath, "error", scopeErr.Error(), scopeErr)
	}

	// Validate dangerous permissions
	workflowLog.Printf("Validating dangerous permissions")
	if err := validateDangerousPermissions(workflowData.Permissions); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Validate GitHub App-only permissions require a GitHub App to be configured
	workflowLog.Printf("Validating GitHub App-only permissions")
	if err := validateGitHubAppOnlyPermissions(workflowData, workflowPermissions); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Validate tools.github.github-app.permissions does not use "write"
	workflowLog.Printf("Validating GitHub MCP app permissions (no write)")
	if err := validateGitHubMCPAppPermissionsNoWrite(workflowData.Tools); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateMentionGitHubAppPermissionsReadOnly(workflowData.SafeOutputs); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Warn when github-app.permissions is set in contexts that don't support it
	warnGitHubAppPermissionsUnsupportedContexts(diagnosticSink(c.settings.report.Sink), workflowData)

	// Validate workflow_run triggers have branch restrictions
	workflowLog.Printf("Validating workflow_run triggers for branch restrictions")
	if err := validateWorkflowRunBranches(&c.settings.report, c.settings.effectiveStrictMode(), c.settings.verbose, workflowData.Triggers.YAML, markdownPath); err != nil {
		return nil, err
	}
	warnWorkflowRunDispatchToken(&c.settings.report, workflowData, markdownPath)

	// Validate pull_request_target trigger security
	workflowLog.Printf("Validating pull_request_target trigger security")
	if err := c.validatePullRequestTargetTrigger(workflowData, markdownPath); err != nil {
		return nil, err
	}

	// Validate permissions against GitHub MCP toolsets
	workflowLog.Printf("Validating permissions for GitHub MCP toolsets")
	if workflowData.Tools != nil && workflowData.Tools.GitHub != nil {
		// Check if GitHub tool was explicitly configured in frontmatter
		// If permissions exist but tools.github was NOT explicitly configured,
		// skip validation and let the GitHub MCP server handle permission issues
		hasPermissions := workflowData.Permissions != nil

		workflowLog.Printf("Permission validation check: hasExplicitGitHubTool=%v, hasPermissions=%v",
			workflowData.EffectiveTools().HasExplicitGitHubTool, hasPermissions)

		// Skip validation if permissions exist but GitHub tool was auto-added (not explicit)
		if hasPermissions && !workflowData.EffectiveTools().HasExplicitGitHubTool {
			workflowLog.Printf("Skipping permission validation: permissions exist but tools.github not explicitly configured")
		} else {
			// Validate permissions using the typed GitHub tool configuration.
			toolsets := ParseGitHubToolsets(workflowData.Tools.GitHub.GetToolsets())
			validationResult := ValidatePermissions(workflowPermissions, workflowData.Tools.GitHub, toolsets)

			if validationResult.HasValidationIssues {
				// Format the validation message
				message := FormatValidationMessage(validationResult, c.settings.effectiveStrictMode())

				if len(validationResult.MissingPermissions) > 0 {
					downgradeToWarning := c.settings.effectiveStrictMode() && shouldDowngradeDefaultToolsetPermissionError(workflowData.Tools.GitHub)
					if c.settings.effectiveStrictMode() && !downgradeToWarning {
						// In strict mode, missing permissions are errors
						return nil, formatCompilerError(markdownPath, "error", message, nil)
					}

					if downgradeToWarning {
						message += "\n\n" + missingPermissionsDefaultToolsetWarning
					}

					c.emitPermissionWarning(markdownPath, workflowData.Document.FrontmatterHash, message)
					c.settings.report.IncrementWarningCount()
				}
			}
		}
	}

	// Enforce required id-token: write permission for OIDC auth users.
	if err := validateOIDCPermissions(workflowData, workflowPermissions); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Reject legacy AWF pins when HTTP MCP OIDC is configured: --exclude-env is required to
	// keep Actions OIDC credentials out of the agent container, and that flag only exists in
	// AWF v0.25.3+. Compilation must fail rather than silently expose the credentials.
	if err := validateHTTPMCPOIDCAwfVersion(workflowData); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateHTTPMCPAzureOIDCGateway(workflowData); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateCodexCopilotAwfVersion(workflowData); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateTokenBrokerRequestPermissions(workflowData.TokenBroker.CopilotRequest, workflowPermissions); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateTokenBrokerInference(workflowEngineSettings(workflowData)); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateTokenBrokerGitHubConfig(workflowData); err != nil {
		return nil, formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	workflowLog.Printf("Checking for id-token: write permission")
	if level, exists := workflowPermissions.Get(PermissionIdToken); exists && level == PermissionWrite {
		infoMsg := `This workflow grants id-token: write permission
OIDC tokens can authenticate to cloud providers (AWS, Azure, GCP).
Ensure proper audience validation and trust policies are configured.`
		c.settings.report.Notice(formatCompilerMessage(markdownPath, "info", infoMsg))
	}
	if (!c.settings.quiet || c.settings.batchMode) && shouldEmitCopilotRequestsEnableTip(workflowData.Engine, workflowPermissions) && !c.repositoryOwnerIsIndividualUser() {
		if c.settings.batchMode {
			c.settings.report.CopilotTipNeeded = true
		} else {
			tipMsg := `Tip: set permissions.copilot-requests: write to use GitHub Actions token-based inference with the Copilot engine instead of a personal access token (COPILOT_GITHUB_TOKEN). This option requires that your organization has centralized Copilot billing enabled and may not be available in all organizations. To suppress this tip when using a PAT, set permissions.copilot-requests: none — see https://github.github.com/gh-aw/reference/billing/ for details.`
			emitTipOnce(&c.settings.report, c.settings.quiet, markdownPath, tipMsg)
		}
	}
	if shouldWarnClaudeCopilotRequestsPermission(workflowData, workflowPermissions) {
		warnMsg := `Claude engine with model-provider: github uses the COPILOT_GITHUB_TOKEN secret because this workflow does not grant permissions: { copilot-requests: write }. Personal access tokens may be rejected by the Copilot model catalog (401 from /models), which leaves Claude-on-Copilot without models. Set permissions: { copilot-requests: write } to use ${{ github.token }} instead — see https://github.github.com/gh-aw/reference/billing/ for details. To keep using COPILOT_GITHUB_TOKEN and silence this warning, set permissions.copilot-requests: none.`
		c.settings.report.Warning(formatCompilerMessage(markdownPath, "warning", warnMsg))
	}

	return workflowPermissions, nil
}

type ownerTypeCache struct {
	mu      sync.Mutex
	entries map[string]string
}

// Count every occurrence, but only publish a changed fingerprint for each path.
func (c *compilation) emitPermissionWarning(path, fingerprint, message string) {
	if fingerprint == "" {
		fingerprint = message
	}
	if c.settings.report.PermissionWarningShown[path] == fingerprint {
		return
	}
	c.settings.report.PermissionWarningShown[path] = fingerprint
	if c.worker != nil {
		c.worker.enqueue(func(parent *Compiler) {
			parent.standaloneSteps().emitPermissionWarning(path, fingerprint, message)
		})
		return
	}
	c.settings.report.Notice(formatCompilerMessage(path, "warning", message))
}

// repositoryOwnerIsIndividualUser reports whether the repository owner is confirmed
// to be an individual user account (as opposed to an organization).
//
// It returns true only when the GitHub API confirms the owner type is "User". It
// returns false when the owner is an organization, when no repository slug is set, or
// when the API call fails (e.g. no authentication, network error). This fail-safe
// default ensures the copilot-requests tip continues to be shown whenever the owner
// type cannot be determined, preserving prior behavior.
func (c *compilation) repositoryOwnerIsIndividualUser() bool {
	slug := c.settings.repositorySlug
	owner, repo, ok := strings.Cut(slug, "/")
	if !ok || owner == "" || repo == "" {
		workflowLog.Printf("Skipping owner-type check: slug %q is not in owner/repo format", slug)
		return false
	}

	// A batch normally has one owner. Keep the lock through the API call so
	// concurrent misses share even a failed lookup.
	cache := c.settings.ownerTypeCache
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if ownerType, cached := cache.entries[owner]; cached {
		permissionsCompilerLog.Printf("Owner type cache hit: owner=%s type=%q", owner, ownerType)
		return ownerType == "User"
	}
	workflowLog.Printf("Checking owner type for: %s", owner)
	output, err := c.runMetadataGH("Checking repository owner type...", "api", "/users/"+owner, "--jq", ".type")
	if err != nil {
		workflowLog.Printf("Could not determine owner type for %q: %v", owner, err)
		cache.entries[owner] = ""
		return false
	}
	ownerType := string(bytes.TrimSpace(output))
	cache.entries[owner] = ownerType
	workflowLog.Printf("Owner type for %q: %s", owner, ownerType)
	return ownerType == "User"
}

func shouldEmitCopilotRequestsEnableTip(engine *EngineConfig, workflowPermissions *Permissions) bool {
	if workflowPermissions == nil {
		return false
	}
	if engine == nil || engine.ID != "copilot" {
		return false
	}
	if level, exists := workflowPermissions.GetExplicit(PermissionCopilotRequests); exists && level == PermissionNone {
		return false
	}
	return !workflowPermissions.HasCopilotRequestsWrite()
}

// shouldWarnClaudeCopilotRequestsPermission reports whether a Claude workflow that
// resolves to the GitHub/Copilot provider falls back to the COPILOT_GITHUB_TOKEN
// secret because permissions.copilot-requests: write is not granted.
func shouldWarnClaudeCopilotRequestsPermission(workflowData *WorkflowData, workflowPermissions *Permissions) bool {
	run := workflowEngineSettings(workflowData)
	if workflowData == nil || workflowPermissions == nil {
		return false
	}
	if workflowData.EngineID() != "claude" || tokenBrokerRequestEnabled(run) {
		return false
	}
	if NewClaudeEngine().ResolveLLMProvider(run) != LLMProviderGitHub {
		return false
	}
	if level, exists := workflowPermissions.GetExplicit(PermissionCopilotRequests); exists && level == PermissionNone {
		return false
	}
	return !workflowPermissions.HasCopilotRequestsWrite()
}

func validateOIDCPermissions(workflowData *WorkflowData, workflowPermissions *Permissions) error {
	if workflowData == nil {
		return nil
	}

	requiresIDTokenWrite := false
	errorPrefix := ""

	if workflowData.Engine != nil && workflowData.Engine.Auth != nil && workflowData.Engine.Auth.Type == "github-oidc" && !usesConnectorInferenceOIDC(workflowData) {
		requiresIDTokenWrite = true
		errorPrefix = "engine.auth.type: github-oidc"
	}

	if !requiresIDTokenWrite && hasGitHubOIDCAuthInTools(workflowData.Tools.MCPConnectionTools()) {
		requiresIDTokenWrite = true
		errorPrefix = "mcp-servers.<name>.auth.type: github-oidc"
	}

	// observability.otlp.workload-identity does not require a user-declared permission:
	// ensureOTLPOIDCJobPermissions grants id-token: write to every job that mints the token.
	if !requiresIDTokenWrite && requiresOTLPUserIDTokenPermission(workflowData.Observability) {
		requiresIDTokenWrite = true
		errorPrefix = "observability.otlp.github-app"
	}

	if !requiresIDTokenWrite {
		return nil
	}

	permissionsCompilerLog.Printf("OIDC permission check: requiresIDTokenWrite=true prefix=%q", errorPrefix)

	if workflowPermissions == nil {
		return errors.New(errorPrefix + " requires permissions.id-token: write")
	}

	if level, exists := workflowPermissions.Get(PermissionIdToken); !exists || level != PermissionWrite {
		return errors.New(errorPrefix + " requires permissions.id-token: write")
	}

	return nil
}

// validateHTTPMCPOIDCAwfVersion rejects workflows that configure HTTP MCP OIDC auth on an AWF
// version that predates --exclude-env support (v0.25.3+). Without --exclude-env, the
// Actions OIDC token request URL and token are visible to the agent container, breaking the
// runner→gateway-only credential boundary. Compilation must fail so the exposure is never
// silently accepted.
func validateHTTPMCPOIDCAwfVersion(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}
	if !hasGitHubOIDCAuthInTools(workflowData.Tools.MCPConnectionTools()) {
		return nil
	}
	firewallConfig := effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network)
	if awfSupportsExcludeEnv(firewallConfig) {
		return nil
	}
	return buildAWFExcludeEnvVersionError(
		"mcp-servers.<name>.auth.type: github-oidc",
		"Actions OIDC credentials",
		firewallConfig,
	)
}

func validateCodexCopilotAwfVersion(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.Engine == nil ||
		workflowData.Engine.ID != string(constants.CodexEngine) ||
		NewCodexEngine().ResolveLLMProvider(workflowEngineSettings(workflowData)) != LLMProviderGitHub {
		return nil
	}
	firewallConfig := effectiveFirewallConfig(workflowData.Sandbox, workflowData.Network)
	if awfSupportsExcludeEnv(firewallConfig) {
		return nil
	}
	return buildAWFExcludeEnvVersionError(
		"codex with the GitHub provider",
		"GitHub credentials",
		firewallConfig,
	)
}

func buildAWFExcludeEnvVersionError(subject, credentials string, firewallConfig *FirewallConfig) error {
	effectiveVersion := string(constants.DefaultFirewallVersion)
	if firewallConfig != nil && firewallConfig.Version != "" {
		effectiveVersion = firewallConfig.Version
	}
	return fmt.Errorf(
		"%s requires AWF %s or newer to keep %s out of the agent container.\n\nThe effective AWF version is %s. Set firewall.version to %s or newer",
		subject,
		constants.AWFExcludeEnvMinVersion,
		credentials,
		effectiveVersion,
		constants.AWFExcludeEnvMinVersion,
	)
}
