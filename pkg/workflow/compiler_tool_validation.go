package workflow

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
)

// validateFeatureConfig validates feature flags declared in the workflow frontmatter
// and applies any action-mode override specified via the "action-mode" feature flag.
func (c *Compiler) validateFeatureConfig(workflowData *WorkflowData, markdownPath string) error {
	if c.dryRun {
		if err := validateDryRunFeatures(workflowData.Features); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}
	// Validate feature flags
	workflowLog.Printf("Validating feature flags")
	if err := validateFeatures(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Check for action-mode feature flag override
	if workflowData.Features != nil {
		if actionModeVal, exists := workflowData.Features["action-mode"]; exists {
			if actionModeStr, ok := actionModeVal.(string); ok && actionModeStr != "" {
				mode := ActionMode(actionModeStr)
				if !mode.IsValid() {
					return formatCompilerError(markdownPath, "error", fmt.Sprintf("invalid action-mode feature flag '%s'. Must be 'dev', 'release', or 'script'", actionModeStr), nil)
				}
				workflowLog.Printf("Overriding action mode from feature flag: %s", mode)
				c.SetActionMode(mode)
			}
		}
	}

	return nil
}

// validateToolConfiguration validates safe-outputs settings, on.needs and safe-job
// declarations, sub-agent models, network configuration, labels, concurrency expressions, sandbox
// security constraints, GitHub tool-to-toolset alignment, the agentic-workflows
// permission requirement, and dispatch/call-workflow configurations.
// workflowPermissions is the *Permissions value returned by validatePermissions.
func (c *Compiler) validateToolConfiguration(workflowData *WorkflowData, markdownPath string, workflowPermissions *Permissions) error {
	if err := validateEngineCooldown(workflowData.EngineConfig); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	c.warnLegacyBehaviorInstallationCooldown(workflowData, markdownPath)
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil {
		if err := validateEngineCooldown(workflowData.SafeOutputs.ThreatDetection.EngineConfig); err != nil {
			return formatCompilerError(markdownPath, "error", "safe-outputs.threat-detection: "+err.Error(), err)
		}
	}
	workflowLog.Printf("Validating release checksum pins")
	if err := c.validateReleaseIntegrityPins(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := c.validateEngineReleaseCooldowns(workflowData, markdownPath); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateExperimentalSubagentModels(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	workflowLog.Printf("Validating agent file if specified")
	if err := c.validateAgentFile(workflowData, markdownPath); err != nil {
		return err
	}
	if err := c.validateCoreToolConfiguration(workflowData, markdownPath); err != nil {
		return err
	}
	if err := c.validatePrivateToPublicFlowsPolicy(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateSteeringIssuePermissions(workflowData, workflowPermissions); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := c.validateConcurrencyConfiguration(workflowData, markdownPath); err != nil {
		return err
	}
	c.emitGeneralToolWarnings(workflowData, markdownPath)
	c.resolveFrontmatterSkillRefs(workflowData, markdownPath)
	if err := c.validatePlugins(workflowData); err != nil {
		return err
	}
	if err := c.validatePluginSupport(workflowData); err != nil {
		return err
	}
	if err := c.resolveFrontmatterPluginRefs(workflowData); err != nil {
		return err
	}
	if err := c.validateThreatDetectionSandboxRequirement(workflowData, markdownPath); err != nil {
		return err
	}
	if err := c.validateGitHubToolsAndPermissions(workflowData, markdownPath, workflowPermissions); err != nil {
		return err
	}
	return c.validateResourcesAndDispatches(workflowData, markdownPath)
}

//nolint:largefunc // Keep the ordered core validation table and its dispatch together.
func (c *Compiler) validateCoreToolConfiguration(workflowData *WorkflowData, markdownPath string) error {
	validations := []struct {
		logMessage string
		validateFn func() error
	}{
		{logMessage: "Validating sandbox configuration", validateFn: func() error { return validateSandboxConfig(workflowData) }},
		{logMessage: "Validating GitHub CLI proxy version", validateFn: func() error { return validateGitHubCLIProxyVersion(workflowData) }},
		{logMessage: "Validating safe-outputs target fields", validateFn: func() error { return validateSafeOutputsTarget(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs required authors", validateFn: func() error { return validateSafeOutputsRequiredAuthors(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs max fields", validateFn: func() error { return validateSafeOutputsMax(workflowData.SafeOutputs) }},
		{logMessage: "Validating request-continuation authorization", validateFn: func() error { return validateRequestContinuationAuthorization(workflowData.SafeOutputs) }},
		{logMessage: "Validating steering issue configuration", validateFn: func() error { return validateSteeringIssue(workflowData) }},
		{logMessage: "Validating safe-outputs data schema", validateFn: func() error { return validateSafeOutputsDataSchema(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs samples entries against MCP tool schemas", validateFn: func() error { return validateSafeOutputsSamples(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs urls policy", validateFn: func() error { return validateSafeOutputsURLs(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs allowed-domains", validateFn: func() error { return c.validateSafeOutputsAllowedDomains(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs merge-pull-request", validateFn: func() error { return validateMergePullRequestPolicies(workflowData.SafeOutputs, workflowData.Name) }},
		{logMessage: "Validating safe-outputs add-labels permissions", validateFn: func() error { return validateAddLabelsPermissions(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs add-labels item schema and samples", validateFn: func() error { return validateAddLabelsItemSchemaAndSamples(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs remove-labels permissions", validateFn: func() error { return validateRemoveLabelsPermissions(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs needs declarations", validateFn: func() error { return validateSafeOutputsNeeds(workflowData) }},
		{logMessage: "Validating on.needs declarations", validateFn: func() error { return c.validateOnNeeds(workflowData) }},
		{logMessage: "Validating safe-job needs declarations", validateFn: func() error { return validateSafeJobNeeds(workflowData) }},
		{logMessage: "Validating safe-outputs allowed-labels glob scope", validateFn: func() error { return c.validateSafeOutputsAllowedLabelsGlobScope(workflowData.SafeOutputs) }},
		{logMessage: "Validating network allowed domains", validateFn: func() error { return c.validateNetworkAllowedDomains(workflowData.NetworkPermissions) }},
		{logMessage: "Validating hosted web policy", validateFn: func() error { return c.validateHostedWebPolicy(workflowData) }},
		{logMessage: "Validating network firewall configuration", validateFn: func() error { return validateNetworkFirewallConfig(workflowData.NetworkPermissions) }},
		{logMessage: "Validating safe-outputs allow-workflows", validateFn: func() error { return validateSafeOutputsAllowWorkflows(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs approve-workflow-run authentication", validateFn: func() error { return validateSafeOutputsApproveWorkflowRun(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs create-security-advisory authentication", validateFn: func() error { return validateSafeOutputsCreateSecurityAdvisory(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs add-security-advisory-comment authentication", validateFn: func() error { return validateSafeOutputsAddSecurityAdvisoryComment(workflowData.SafeOutputs) }},
		{logMessage: "Validating OTLP resource attributes", validateFn: func() error { return validateOTLPResourceAttributes(workflowData) }},
		{logMessage: "Validating labels", validateFn: func() error { return validateLabels(workflowData) }},
		{logMessage: "Validating workflow_dispatch input requirements for command triggers", validateFn: func() error { return validateCommandWorkflowDispatchInputs(workflowData) }},
		{logMessage: "Validating max-daily-ai-credits frontmatter", validateFn: func() error { return validateMaxDailyAICFrontmatter(workflowData) }},
		{logMessage: "Validating private-to-public-flows string value", validateFn: func() error { return validatePrivateToPublicFlowsStringValue(workflowData) }},
		{logMessage: "Validating private-to-public-flows server IDs", validateFn: func() error { return validatePrivateToPublicFlowsServerIDs(workflowData) }},
		{logMessage: "Validating WIF engine auth required fields", validateFn: func() error { return c.validateWIFEngineAuth(workflowData) }},
		{logMessage: "Validating OTLP workload identity configuration", validateFn: func() error { return validateOTLPWorkloadIdentity(workflowData) }},
		{logMessage: "Validating default AI credits pricing values", validateFn: func() error { return validateDefaultAiCreditsPricing(workflowData) }},
		{logMessage: "Validating enclaves configuration", validateFn: func() error { return validateEnclavesConfig(workflowData) }},
		{logMessage: "Validating drive-memory runtime", validateFn: func() error { return validateDriveMemoryRuntime(workflowData) }},
	}
	// This validation is intentionally outside the table below because strict mode
	// turns the same validation result into either an error or a warning.
	workflowLog.Printf("Validating safe-outputs steps for shell expansion patterns")
	if err := validateSafeOutputsStepsShellExpansion(workflowData.SafeOutputs); err != nil {
		if c.strictMode {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", err.Error()))
		c.IncrementWarningCount()
	}
	workflowLog.Printf("Validating BYOK provider host firewall coverage")
	if err := c.validateBYOKProviderHostAllowlist(workflowData, markdownPath); err != nil {
		return err
	}
	workflowLog.Printf("Validating cross-repo checkout paths")
	c.deriveAndWarnCrossRepoCheckoutPaths(workflowData.CheckoutConfigs, markdownPath)
	c.warnCheckoutRefWithSteps(workflowData, markdownPath)
	c.warnActivationContextCurrentPullRequest(workflowData, markdownPath)
	workflowLog.Printf("Validating push-to-pull-request-branch configuration")
	c.validatePushToPullRequestBranchWarnings(workflowData.SafeOutputs, workflowData.CheckoutConfigs)
	c.warnNestedPublicationAlerts(workflowData.SafeOutputs, markdownPath)
	for _, validation := range validations {
		workflowLog.Printf("%s", validation.logMessage)
		if err := validation.validateFn(); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}
	c.validateStaticEnclaveGitHubScopeOverrideWarning(workflowData)
	return nil
}

func (c *Compiler) validateStaticEnclaveGitHubScopeOverrideWarning(workflowData *WorkflowData) {
	if warning := staticEnclaveGitHubScopeOverrideWarning(workflowData); warning != "" {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(warning))
		c.IncrementWarningCount()
	}
}

func validateGitHubCLIProxyVersion(workflowData *WorkflowData) error {
	if !isGitHubCLIModeEnabled(workflowData) {
		return nil
	}
	firewallConfig := getFirewallConfig(workflowData)
	if awfVersionAtLeast(firewallConfig, constants.AWFCliProxyGHListMinVersion) {
		return nil
	}
	effectiveVersion := string(constants.DefaultFirewallVersion)
	if firewallConfig != nil && firewallConfig.Version != "" {
		effectiveVersion = firewallConfig.Version
	}
	return fmt.Errorf(
		"tools.github.mode: gh-proxy requires AWF %s or newer because earlier CLI proxy versions do not support gh issue list or gh pr list; the effective AWF version is %s",
		constants.AWFCliProxyGHListMinVersion,
		effectiveVersion,
	)
}

func (c *Compiler) validateThreatDetectionSandboxRequirement(workflowData *WorkflowData, markdownPath string) error {
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil && isAgentSandboxDisabled(workflowData) {
		return formatCompilerError(markdownPath, "error", "threat detection requires sandbox.agent to be enabled. Threat detection runs inside the agent sandbox (AWF) with fully blocked network. Either enable sandbox.agent or use 'threat-detection: false' to disable the threat-detection configuration in safe-outputs.", errors.New("threat detection requires sandbox.agent"))
	}
	return nil
}

func (c *Compiler) validateConcurrencyConfiguration(workflowData *WorkflowData, markdownPath string) error {
	workflowLog.Printf("Validating workflow-level concurrency configuration")
	if err := validateWorkflowConcurrency(workflowData, markdownPath); err != nil {
		return err
	}
	if workflowData.ConcurrencyJobDiscriminator != "" {
		if err := validateConcurrencyGroupExpression(workflowData.ConcurrencyJobDiscriminator); err != nil {
			return formatCompilerError(markdownPath, "error", "concurrency.job-discriminator validation failed: "+err.Error(), err)
		}
	}
	workflowLog.Printf("Validating engine-level concurrency configuration")
	if workflowData.EngineConfig != nil && workflowData.EngineConfig.Concurrency != "" {
		if err := validateConcurrencyQueueConfiguration(workflowData.EngineConfig.Concurrency); err != nil {
			return formatCompilerError(markdownPath, "error", "engine.concurrency validation failed: "+err.Error(), err)
		}
		groupExpr := extractConcurrencyGroupFromYAML(workflowData.EngineConfig.Concurrency)
		if groupExpr != "" {
			if err := validateConcurrencyGroupExpression(groupExpr); err != nil {
				return formatCompilerError(markdownPath, "error", "engine.concurrency validation failed: "+err.Error(), err)
			}
		}
	}
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ConcurrencyGroup != "" {
		if err := validateConcurrencyGroupExpression(workflowData.SafeOutputs.ConcurrencyGroup); err != nil {
			return formatCompilerError(markdownPath, "error", "safe-outputs.concurrency-group validation failed: "+err.Error(), err)
		}
	}
	return nil
}

func validateWorkflowConcurrency(workflowData *WorkflowData, markdownPath string) error {
	if workflowData.Concurrency == "" {
		return nil
	}
	if err := validateConcurrencyQueueConfiguration(workflowData.Concurrency); err != nil {
		return formatCompilerError(markdownPath, "error", "workflow-level concurrency validation failed: "+err.Error(), err)
	}
	if workflowData.CachedConcurrencyGroupExprSet {
		if workflowData.CachedConcurrencyGroupExprErr != nil {
			return formatCompilerError(markdownPath, "error", "workflow-level concurrency validation failed: "+workflowData.CachedConcurrencyGroupExprErr.Error(), workflowData.CachedConcurrencyGroupExprErr)
		}
		return nil
	}
	groupExpr := extractConcurrencyGroupFromYAML(workflowData.Concurrency)
	if groupExpr == "" {
		return nil
	}
	if err := validateConcurrencyGroupExpression(groupExpr); err != nil {
		return formatCompilerError(markdownPath, "error", "workflow-level concurrency validation failed: "+err.Error(), err)
	}
	return nil
}

func (c *Compiler) validateGitHubToolsAndPermissions(workflowData *WorkflowData, markdownPath string, workflowPermissions *Permissions) error {
	workflowLog.Printf("Validating GitHub tools against enabled toolsets")
	if workflowData.ParsedTools != nil && workflowData.ParsedTools.GitHub != nil {
		allowedTools := workflowData.ParsedTools.GitHub.Allowed.ToStringSlice()
		enabledToolsets := workflowData.CachedParsedToolsets
		if enabledToolsets == nil {
			enabledToolsets = ParseGitHubToolsets(strings.Join(workflowData.ParsedTools.GitHub.Toolset.ToStringSlice(), ","))
		}
		if err := ValidateGitHubToolsAgainstToolsets(allowedTools, enabledToolsets); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
		originalToolsets := workflowData.ParsedTools.GitHub.Toolset.ToStringSlice()
		if slices.Contains(originalToolsets, "projects") {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr("The 'projects' toolset requires additional authentication."))
			fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr("See: https://github.github.com/gh-aw/reference/auth-projects/"))
		}
	}
	workflowLog.Printf("Validating permissions for agentic-workflows tool")
	if _, hasAgenticWorkflows := workflowData.Tools["agentic-workflows"]; hasAgenticWorkflows {
		actionsLevel, hasActions := workflowPermissions.Get(PermissionActions)
		if !hasActions || actionsLevel == PermissionNone {
			message := "ERROR: Missing required permission for agentic-workflows tool:\n"
			message += "  - actions: read\n\n"
			message += "The agentic-workflows tool requires actions: read permission to access GitHub Actions data.\n\n"
			message += "Suggested fix: Add the following to your workflow frontmatter:\n"
			message += "permissions:\n"
			message += "  actions: read"
			return formatCompilerError(markdownPath, "error", message, nil)
		}
	}
	return nil
}

func (c *Compiler) validateResourcesAndDispatches(workflowData *WorkflowData, markdownPath string) error {
	workflowLog.Printf("Validating resources field")
	if workflowData.ParsedFrontmatter != nil {
		for _, r := range workflowData.ParsedFrontmatter.Resources {
			if strings.Contains(r, "${{") {
				return formatCompilerError(markdownPath, "error",
					fmt.Sprintf("resources entry %q contains GitHub Actions expression syntax (${{) which is not allowed; use static paths only", r), nil)
			}
		}
	}
	dispatchValidators := []struct {
		logMessage string
		errPrefix  string
		validateFn func(*WorkflowData, string) error
	}{
		{logMessage: "Validating dispatch-workflow configuration", errPrefix: "dispatch-workflow validation failed: ", validateFn: c.validateDispatchWorkflow},
		{logMessage: "Validating dispatch_repository configuration", errPrefix: "dispatch_repository validation failed: ", validateFn: c.validateDispatchRepository},
		{logMessage: "Validating call-workflow configuration", errPrefix: "call-workflow validation failed: ", validateFn: c.validateCallWorkflow},
	}
	for _, validator := range dispatchValidators {
		workflowLog.Print(validator.logMessage)
		if err := validator.validateFn(workflowData, markdownPath); err != nil {
			return formatCompilerError(markdownPath, "error", validator.errPrefix+err.Error(), err)
		}
	}
	return nil
}
