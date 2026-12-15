package workflow

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/goccy/go-yaml"
)

// validateExpressions checks expression safety and runtime-import file references
// embedded in the workflow's markdown content. It is the first validator called in
// validateWorkflowData and guards against unsafe GitHub Actions expressions.
func (c *Compiler) validateExpressions(workflowData *WorkflowData, markdownPath string) error {
	if envMap := parseEnvYAMLSection(workflowData.Env); len(envMap) > 0 {
		if err := validateTopLevelEnvExpressions(envMap); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}

	// Check for secrets serialization expressions FIRST — before the general allowlist —
	// to provide a specific, actionable error/warning message.
	// In strict mode this returns an error that stops further validation.
	// In non-strict mode it emits a warning and continues.
	expressionData := *workflowData
	expressionData.MarkdownContent += "\n" + workflowData.PromptMarkdown
	if err := c.validateSecretsSerializationExpressions(&expressionData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Validate expression safety - check that all GitHub Actions expressions are in the allowed list.
	// In non-strict mode, ${{ toJSON(secrets) }} occurrences were already warned about above;
	// neutralize them so the allowlist does not re-surface them as errors.
	markdownForAllowlist := removeXMLComments(expressionData.MarkdownContent)
	if !c.workflowStrict(workflowData) {
		markdownForAllowlist = neutralizeSecretsSerializationExpressions(markdownForAllowlist)
	}
	if err := validateExpressionSafety(markdownForAllowlist); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	// Validate expressions in runtime-import files at compile time
	runtimeImportValidationSeed := runtimeImportValidationMarkdown(workflowData)
	if strings.Contains(runtimeImportValidationSeed, "{{#runtime-import") || strings.Contains(runtimeImportValidationSeed, "{{#import") {
		workflowLog.Printf("Validating runtime-import files")
		workspaceDir := resolveWorkspaceRoot(markdownPath)
		subAgentWarnings, err := validateRuntimeImportFiles(&c.workflowReads, runtimeImportValidationSeed, workspaceDir)
		// Emit best-effort sub-agent frontmatter warnings through the normal warning path
		// so they are counted and consistently formatted with all other warnings.
		for _, w := range subAgentWarnings {
			expressionValidationLog.Printf("%s", w)
			fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(w))
			c.IncrementWarningCount()
		}
		if err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}

	if err := validatePromptSecretBindings(workflowData, c.collectRuntimeImportMarkdownForPromptExpressions(workflowData)); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	// Warn when the prompt explicitly references /tmp/ or /tmp/gh-aw/ directly instead
	// of the recommended /tmp/gh-aw/agent/ subtree.
	c.validatePromptTmpPaths(workflowData, markdownPath)

	// Detect agent-job step outputs referenced in the prompt. The prompt is rendered
	// in the activation job; agent-job steps run later and their outputs are not
	// available at prompt-creation time.
	if err := validateStepsOutputsNotInPrompt(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}

	return nil
}

func runtimeImportValidationMarkdown(workflowData *WorkflowData) string {
	if workflowData == nil {
		return ""
	}

	var seed strings.Builder
	seed.WriteString(workflowData.MarkdownContent)
	if workflowData.PromptMarkdown != "" {
		seed.WriteByte('\n')
		seed.WriteString(workflowData.PromptMarkdown)
	}
	if workflowData.MainWorkflowMarkdown != "" {
		seed.WriteByte('\n')
		seed.WriteString(workflowData.MainWorkflowMarkdown)
	}
	for _, importPath := range workflowData.ImportPaths {
		seed.WriteString("\n{{#runtime-import ")
		seed.WriteString(filepath.ToSlash(importPath))
		seed.WriteString("}}")
	}
	for _, entry := range workflowData.PromptImports {
		if entry.ImportPath == "" {
			continue
		}
		seed.WriteString("\n{{#runtime-import ")
		seed.WriteString(filepath.ToSlash(entry.ImportPath))
		seed.WriteString("}}")
	}
	return seed.String()
}

// tmpNeedle is the literal prefix to scan for in prompt content.
const tmpNeedle = "/tmp/"

// tmpSafePrefix is the /tmp subtree managed by the gh-aw framework.
// All paths under /tmp/gh-aw/ are considered safe (agent output, cache-memory,
// repo-memory, comment-memory, aw-mcp, mcp-scripts, etc.).
const tmpSafePrefix = "/tmp/gh-aw/"

// warnPromptTmpPaths returns a non-empty advisory message when content contains
// /tmp/ references that are not under /tmp/gh-aw/.
// Returns an empty string when no problematic patterns are found.
func warnPromptTmpPaths(content string) string {
	if !strings.Contains(content, tmpNeedle) {
		return ""
	}
	// Walk every /tmp/ occurrence; warn as soon as one is not under /tmp/gh-aw/.
	rest := content
	for {
		pos := strings.Index(rest, tmpNeedle)
		if pos < 0 {
			break
		}
		segment := rest[pos:]
		if !strings.HasPrefix(segment, tmpSafePrefix) {
			return "Prompt references /tmp/ directly. " +
				"Use /tmp/gh-aw/agent/ as the root for all temporary files " +
				"generated by the agent — its contents are uploaded as a run artifact."
		}
		rest = rest[pos+len(tmpNeedle):]
	}
	return ""
}

// validatePromptTmpPaths emits an advisory warning when the workflow markdown body
// references /tmp/ or /tmp/gh-aw/ instead of the recommended /tmp/gh-aw/agent/ root.
func (c *Compiler) validatePromptTmpPaths(workflowData *WorkflowData, markdownPath string) {
	if msg := warnPromptTmpPaths(workflowData.MarkdownContent); msg != "" {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", msg))
		c.IncrementWarningCount()
	}
}

// validateFeatureConfig validates feature flags declared in the workflow frontmatter
// and applies any action-mode override specified via the "action-mode" feature flag.
func (c *Compiler) validateFeatureConfig(workflowData *WorkflowData, markdownPath string) error {
	features := workflowData.Slices.WorkflowPolicy.Features
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil {
		config := workflowData.SafeOutputs.ThreatDetection.EngineConfig
		if config != nil && (config.Features != nil || config.featuresError != nil) {
			return formatCompilerError(markdownPath, "error", "safe-outputs.threat-detection.engine.features is not supported; configure engine.features on the main engine", nil)
		}
	}
	if c.dryRun {
		if err := validateDryRunFeatures(features); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
	}
	// Validate feature flags
	workflowLog.Printf("Validating feature flags")
	if err := validateFeatures(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if message := codexDaybreakBlueAWFVersionWarning(workflowData); message != "" {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", message))
		c.IncrementWarningCount()
	}

	for feature := range features {
		if strings.EqualFold(feature, string(constants.GHAWDetectionFeatureFlag)) {
			if c.batchMode {
				c.featureUsage[DetectionFlagDeprecationWarning]++
			} else {
				fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", DetectionFlagDeprecationWarning))
			}
			c.recordLowSeverityWarning(markdownPath, DetectionFlagDeprecationWarning)
			break
		}
	}

	// Check for action-mode feature flag override
	if features != nil {
		if actionModeVal, exists := features["action-mode"]; exists {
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

func codexDaybreakBlueAWFVersionWarning(workflowData *WorkflowData) string {
	if workflowData == nil ||
		workflowData.EngineConfig == nil ||
		workflowData.EngineConfig.ID != "codex" ||
		!codexDaybreakBlueEnabled(workflowData) ||
		!isFirewallEnabled(workflowData) ||
		NewCodexEngine().ResolveLLMProvider(workflowData.engineSettings()) != LLMProviderOpenAI ||
		codexOIDCAuthMode(workflowData) != "" {
		return ""
	}

	firewallVersion := string(constants.DefaultFirewallVersion)
	if config := getFirewallConfig(workflowData); config != nil && config.Version != "" {
		firewallVersion = config.Version
	}
	if isUnsupportedDaybreakBlueVersion(firewallVersion) {
		return "engine.features.codex-daybreak-blue is enabled, but AWF " +
			string(constants.AWFCodexDaybreakBlueUnsupportedThroughVersion) +
			" and older do not support the Daybreak Blue proxy opt-in; requests will omit Daybreak Blue. " +
			"Upgrade sandbox.agent.version or network.firewall.version to a release that includes the proxy transform."
	}

	if agentConfig := getAgentConfig(workflowData); agentConfig != nil {
		if image, ok := agentConfig.Images[awfImageRoleAPIProxy]; ok {
			if tag, found := imageReferenceTag(image); found && isUnsupportedDaybreakBlueVersion(tag) {
				return "engine.features.codex-daybreak-blue is enabled, but the API proxy image tag " +
					tag + " does not support the Daybreak Blue opt-in; requests will omit Daybreak Blue. " +
					"Use an API proxy image from a release that includes the proxy transform."
			}
		}
	}
	return ""
}

func isUnsupportedDaybreakBlueVersion(version string) bool {
	return isFullSemanticVersion(version) &&
		semverutil.Compare(version, string(constants.AWFCodexDaybreakBlueUnsupportedThroughVersion)) <= 0
}

// validateToolConfiguration validates safe-outputs settings, on.needs and safe-job
// declarations, sub-agent models, network configuration, labels, concurrency expressions, sandbox
// security constraints, GitHub tool-to-toolset alignment, the agentic-workflows
// permission requirement, and dispatch/call-workflow configurations.
// workflowPermissions is the *Permissions value returned by validatePermissions.
func (c *Compiler) validateToolConfiguration(workflowData *WorkflowData, markdownPath string, workflowPermissions *Permissions) error {
	if err := c.validateBundledDetectionEngine(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	if err := validateEngineCooldown(workflowData.EngineConfig); err != nil {
		return formatCompilerError(markdownPath, "error", err.Error(), err)
	}
	c.warnLegacyBehaviorInstallationCooldown(workflowData, markdownPath)
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil {
		if err := validateEngineCooldown(workflowData.SafeOutputs.ThreatDetection.EngineConfig); err != nil {
			return formatCompilerError(markdownPath, "error", "safe-outputs.threat-detection: "+err.Error(), err)
		}
	}
	if cfg := workflowData.SafeOutputs; cfg != nil && cfg.CreateIssueArtifact != nil && (!IsDetectionJobEnabled(cfg) || cfg.ThreatDetection.EngineDisabled) {
		return formatCompilerError(markdownPath, "error", "safe-outputs.create-issue-artifact requires threat detection with an AI engine enabled", nil)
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
	if err := c.validateResolvedPlugins(workflowData); err != nil {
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

func (c *Compiler) warnLegacyBehaviorInstallationCooldown(workflowData *WorkflowData, markdownPath string) {
	if workflowData == nil {
		return
	}
	definition := workflowData.engineDefinition
	if definition == nil && workflowData.EngineConfig != nil && c.engineCatalog != nil {
		definition = c.engineCatalog.Get(workflowData.EngineConfig.ID)
	}
	if definition == nil || definition.Behaviors == nil || definition.Behaviors.Installation == nil ||
		definition.Behaviors.Installation.Cooldown == nil {
		return
	}

	message := fmt.Sprintf(
		"engine definition %q uses deprecated behaviors.installation.cooldown, which is ignored; set workflow engine.cooldown instead (0 disables cooldown, including in strict mode)",
		definition.ID,
	)
	fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", message))
	c.IncrementWarningCount()
}

//nolint:largefunc // Keep the ordered core validation table and its dispatch together.
func (c *Compiler) validateCoreToolConfiguration(workflowData *WorkflowData, markdownPath string) error {
	validations := []struct {
		logMessage string
		validateFn func() error
	}{
		{logMessage: "Validating sandbox configuration", validateFn: func() error { return validateSandboxConfigWithCache(workflowData, c.actionCache) }},
		{logMessage: "Validating GitHub CLI proxy version", validateFn: func() error { return validateGitHubCLIProxyVersion(workflowData) }},
		{logMessage: "Validating safe-outputs target fields", validateFn: func() error { return validateSafeOutputsTarget(workflowData.SafeOutputs) }},
		{logMessage: "Validating create-pull-request review credentials", validateFn: func() error { return validateCreatePullRequestReview(workflowData.SafeOutputs) }},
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
		{logMessage: "Validating network allowed domains", validateFn: func() error { return c.validateNetworkAllowedDomains(&workflowData.Slices.Network) }},
		{logMessage: "Validating hosted web policy", validateFn: func() error { return c.validateHostedWebPolicy(workflowData) }},
		{logMessage: "Validating network firewall configuration", validateFn: func() error { return validateNetworkFirewallConfig(&workflowData.Slices.Network) }},
		{logMessage: "Validating safe-outputs allow-workflows", validateFn: func() error { return validateSafeOutputsAllowWorkflows(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs approve-workflow-run authentication", validateFn: func() error { return validateSafeOutputsApproveWorkflowRun(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs create-security-advisory authentication", validateFn: func() error { return validateSafeOutputsCreateSecurityAdvisory(workflowData.SafeOutputs) }},
		{logMessage: "Validating safe-outputs add-security-advisory-comment authentication", validateFn: func() error { return validateSafeOutputsAddSecurityAdvisoryComment(workflowData.SafeOutputs) }},
		{logMessage: "Validating OTLP resource attributes", validateFn: func() error { return validateOTLPResourceAttributes(workflowData) }},
		{logMessage: "Validating labels", validateFn: func() error { return validateLabels(workflowData) }},
		{logMessage: "Validating workflow_dispatch input requirements for command triggers", validateFn: func() error { return validateCommandWorkflowDispatchInputs(workflowData) }},
		{logMessage: "Validating max-daily-ai-credits frontmatter", validateFn: func() error { return validateDailyAICredits(workflowData) }},
		{logMessage: "Validating private-to-public-flows string value", validateFn: func() error { return validatePrivateToPublicFlowsStringValue(workflowData) }},
		{logMessage: "Validating private-to-public-flows server IDs", validateFn: func() error { return validatePrivateToPublicFlowsServerIDs(workflowData) }},
		{logMessage: "Validating WIF engine auth required fields", validateFn: func() error { return c.validateWIFEngineAuth(workflowData) }},
		{logMessage: "Validating OTLP workload identity configuration", validateFn: func() error { return validateOTLPWorkloadIdentity(workflowData) }},
		{logMessage: "Validating OTLP metrics URLs", validateFn: func() error { return validateOTLPMetricsURLs(workflowData) }},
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
	c.deriveAndWarnCrossRepoCheckoutPaths(workflowData.Slices.Checkout.Entries, markdownPath)
	c.warnCheckoutRefWithSteps(workflowData, markdownPath)
	c.warnActivationContextCurrentPullRequest(workflowData, markdownPath)
	workflowLog.Printf("Validating push-to-pull-request-branch configuration")
	c.validatePushToPullRequestBranchWarnings(workflowData.SafeOutputs, workflowData.Slices.Checkout.Entries)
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
	if err := c.validateWorkflowConcurrency(workflowData, markdownPath); err != nil {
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

func (c *Compiler) validateWorkflowConcurrency(workflowData *WorkflowData, markdownPath string) error {
	if workflowData.Concurrency == "" {
		return nil
	}
	if err := validateConcurrencyQueueConfiguration(workflowData.Concurrency); err != nil {
		return formatCompilerError(markdownPath, "error", "workflow-level concurrency validation failed: "+err.Error(), err)
	}
	if err := c.validateCachedConcurrencyGroupExpr(workflowData); err != nil {
		return formatCompilerError(markdownPath, "error", "workflow-level concurrency validation failed: "+err.Error(), err)
	}
	return nil
}

func (c *Compiler) validateCachedConcurrencyGroupExpr(workflowData *WorkflowData) error {
	if c != nil && workflowData != nil && c.compileState.concurrencyData == workflowData {
		return c.compileState.concurrencyGroupExprErr
	}
	groupExpr := extractConcurrencyGroupFromYAML(workflowData.Concurrency)
	var groupErr error
	if groupExpr != "" {
		groupErr = validateConcurrencyGroupExpression(groupExpr)
	}
	if c != nil && workflowData != nil {
		c.compileState.concurrencyData = workflowData
		c.compileState.concurrencyGroupExprErr = groupErr
	}
	return groupErr
}

func (c *Compiler) cachedParsedGitHubToolsets(workflowData *WorkflowData) []string {
	if workflowData == nil || workflowData.Tools == nil || workflowData.Tools.GitHub == nil {
		return nil
	}
	if c != nil && c.compileState.parsedToolsetsData == workflowData {
		return c.compileState.parsedToolsets
	}
	parsed := ParseGitHubToolsets(workflowData.Tools.GitHub.GetToolsets())
	if c != nil {
		c.compileState.parsedToolsetsData = workflowData
		c.compileState.parsedToolsets = parsed
	}
	return parsed
}

// emitSandboxRuntimeWarnings warns about deprecated sandbox runtime choices or
// configurations the compiler cannot honour.
func (c *Compiler) emitSandboxRuntimeWarnings(workflowData *WorkflowData, markdownPath string) {
	if declaresIgnoredFilesystemAllowWrite(workflowData) {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
			"sandbox.agent.config.filesystem.allow-write is ignored for this runtime and was not written to the AWF config. "+
				"Only sandbox.agent.runtime: cloud-hypervisor enforces the policy without breaking the agent container: "+
				"the Docker runtimes narrow AWF's own writable bind mounts (including its internal /tmp/awf-init mount) "+
				"to read-only."))
		c.IncrementWarningCount()
	}
}

func (c *Compiler) emitPiThreatDetectionAuthWarning(workflowData *WorkflowData, markdownPath string) {
	if !c.shouldEmitPiThreatDetectionAuthWarning(workflowData) {
		return
	}
	message := `Threat detection for engine: pi runs on the GitHub Copilot CLI. This workflow does not grant permissions.copilot-requests: write, so detection requires a COPILOT_GITHUB_TOKEN secret. Without that secret, threat detection will fail with "No authentication information found".`
	fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", message))
	c.IncrementWarningCount()
}

func (c *Compiler) shouldEmitPiThreatDetectionAuthWarning(workflowData *WorkflowData) bool {
	if workflowData == nil || workflowData.Permissions.HasCopilotRequestsWrite() ||
		!IsDetectionJobEnabled(workflowData.SafeOutputs) {
		return false
	}

	threatDetection := workflowData.SafeOutputs.ThreatDetection
	if threatDetection.EngineDisabled {
		return false
	}

	configuredEngineID := ResolveEngineID(workflowData)
	var detectionEnv map[string]string
	if threatDetection.EngineConfig != nil {
		if threatDetection.EngineConfig.ID != "" {
			configuredEngineID = threatDetection.EngineConfig.ID
		}
		detectionEnv = threatDetection.EngineConfig.Env
	}
	fallback := builtinEnginePolicies[configuredEngineID].detection.inlineFallback
	if fallback == "" || c.getThreatDetectionEngineID(workflowData) != fallback {
		return false
	}

	effectiveEnv := mergeThreatDetectionEngineEnv(workflowData, fallback, detectionEnv)
	if strings.TrimSpace(effectiveEnv[constants.CopilotGitHubToken]) != "" {
		return false
	}
	return strings.TrimSpace(effectiveEnv[constants.CopilotProviderBaseURL]) == "" &&
		strings.TrimSpace(effectiveEnv[constants.CopilotProviderAPIKey]) == "" &&
		strings.TrimSpace(effectiveEnv[constants.CopilotProviderBearerToken]) == ""
}

// emitCustomEngineThreatDetectionWarning reports when threat detection falls back to a
// built-in engine because the workflow uses a custom engine that the detection analyzer
// cannot run. Without this notice the detection job fails at runtime with a config_error
// while the run stays green (the job is continue-on-error by default).
func (c *Compiler) emitCustomEngineThreatDetectionWarning(workflowData *WorkflowData, markdownPath string) {
	if workflowData == nil || !IsDetectionJobEnabled(workflowData.SafeOutputs) {
		return
	}
	threatDetection := workflowData.SafeOutputs.ThreatDetection
	if threatDetection.EngineDisabled {
		return
	}
	detectionEngineID := c.getThreatDetectionEngineID(workflowData)
	if threatDetection.EngineConfig != nil && threatDetection.EngineConfig.ID != "" {
		if requested := threatDetection.EngineConfig.ID; requested != detectionEngineID {
			message := fmt.Sprintf("Requested safe-outputs.threat-detection.engine %q will run on %q. Check that the detection job has the effective engine's credentials.", requested, detectionEngineID)
			fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", message))
			c.IncrementWarningCount()
		}
		return
	}

	configuredEngineID := ResolveEngineID(workflowData)
	if configuredEngineID == "" || configuredEngineID == detectionEngineID || isThreatDetectionCapableEngineID(configuredEngineID) {
		return
	}
	// An engine definition that declares its own detection engine ships a working default.
	if def := c.engineCatalog.Get(configuredEngineID); def != nil && def.DetectionEngine != "" &&
		slices.Contains(declarableDetectionEngineIDs, def.DetectionEngine) {
		return
	}

	message := fmt.Sprintf(
		"Threat detection does not support the custom engine %q, so it runs on the built-in %q engine instead, which requires that engine's credentials. "+
			"Set safe-outputs.threat-detection.engine to a built-in engine (or false to skip AI analysis), or declare detection-engine in the engine definition.",
		configuredEngineID, detectionEngineID)
	fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", message))
	c.IncrementWarningCount()
}

func (c *Compiler) emitGeneralToolWarnings(workflowData *WorkflowData, markdownPath string) {
	if workflowData.SafeOutputs != nil && workflowData.Triggers.hasDispatchInputs && workflowData.ConcurrencyJobDiscriminator == "" {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
			"workflow_dispatch workflow has no concurrency.job-discriminator; the generated conclusion concurrency group is shared by all dispatches of this workflow. "+
				"Set a discriminator (for example, `${{ github.run_id }}`) to give each dispatch its own slot."))
		c.IncrementWarningCount()
	}
	if workflowData.Concurrency != "" && strings.Contains(workflowData.Concurrency, "cancel-in-progress: true") && hasBotSelfCancelRisk(workflowData) {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
			"Custom workflow-level concurrency with cancel-in-progress: true may cause self-cancellation.\n"+
				"safe-outputs.github-app can post comments that re-trigger this workflow via issue_comment,\n"+
				"and those passive bot-authored runs can collide with the primary run's concurrency group.\n"+
				"Add `contains(github.actor, '[bot]') && github.run_id ||` at the start of your concurrency\n"+
				"group expression to route bot-triggered runs to a unique key and prevent self-cancellation.\n"+
				"See: https://gh.io/gh-aw/reference/concurrency for details."))
		c.IncrementWarningCount()
	}
	c.emitSandboxRuntimeWarnings(workflowData, markdownPath)
	c.emitPiThreatDetectionAuthWarning(workflowData, markdownPath)
	c.warnClaudeCopilotDetectionSettingsOverride(workflowData, markdownPath)
	c.emitContextWindowSupportWarning(workflowData)
	c.emitCustomEngineThreatDetectionWarning(workflowData, markdownPath)
	c.emitPlaywrightBrowserInstallWarning(workflowData, markdownPath)
	if workflowData.SafeOutputs != nil && workflowData.SafeOutputs.AssignToAgent != nil &&
		workflowData.SafeOutputs.GitHubApp != nil && workflowData.SafeOutputs.AssignToAgent.GitHubToken == "" {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessageStderr(
			"assign-to-agent does not support GitHub App tokens. "+
				"The Copilot assignment API requires a fine-grained PAT. "+
				"The token fallback chain (GH_AW_AGENT_TOKEN || GH_AW_GITHUB_TOKEN || GITHUB_TOKEN) will be used automatically. "+
				"Add github-token: to your assign-to-agent config to specify a different token."))
		c.IncrementWarningCount()
	}

	c.emitExperimentalFeatureWarnings(workflowData)
	for _, warning := range repoMemoryLedgerLimitWarnings(workflowData.Slices.Memory.Repo) {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", warning))
		c.IncrementWarningCount()
	}
	c.emitSamplesCoverageWarnings(workflowData, markdownPath)
	if workflowData.Slices.Commands.Slash.Enabled() && len(workflowData.Slices.TriggerAccess.Bots) > 0 {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
			"Both slash_command and bots triggers are configured. If a bot listed in bots: "+
				"posts a comment that starts with the slash command text (e.g., /command-name), "+
				"it will trigger the workflow and occupy the concurrency slot, potentially "+
				"blocking simultaneous manual invocations. To ensure the workflow only runs on "+
				"explicit user commands, remove the 'bots:' field."))
		c.IncrementWarningCount()
	}
	if workflowData.Redirect != "" {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "info", "workflow redirect configured: updates move to "+workflowData.Redirect))
	}
}

func (c *Compiler) emitExperimentalFeatureWarnings(workflowData *WorkflowData) {
	c.emitExperimentalFeatureWarningsTo(workflowData, os.Stderr)
}

// experimentalFeatureChecks maps experimental feature IDs from data/experimental_features.json
// to the condition that makes a workflow use them.
var experimentalFeatureChecks = []struct {
	id      string
	enabled func(*WorkflowData) bool
}{
	{"sandboxed-run-steps", hasSandboxedRunSteps},
	{"copilot-dynamic-workflows", func(w *WorkflowData) bool {
		return ResolveEngineID(w) == string(constants.CopilotEngine) && w.EngineConfig.DynamicWorkflowsEnabled()
	}},
	{"rate-limit", func(w *WorkflowData) bool { return w.Slices.TriggerAccess.RateLimit != nil }},
	{"skip-if-decision", func(w *WorkflowData) bool { return isSkipIfDecisionEnabled(w.engineSettings()) }},
	{"token-broker", func(w *WorkflowData) bool { return isTokenBrokerEnabled(w.engineSettings()) }},
	{"databricks-oidc", func(w *WorkflowData) bool {
		if isDatabricksOIDC(w) {
			return true
		}
		if w.SafeOutputs == nil || w.SafeOutputs.ThreatDetection == nil || w.SafeOutputs.ThreatDetection.EngineDisabled {
			return false
		}
		return isDatabricksOIDC(&WorkflowData{EngineConfig: w.SafeOutputs.ThreatDetection.EngineConfig})
	}},
	{"engine-durable", func(w *WorkflowData) bool { return w.EngineConfig != nil && w.EngineConfig.Durable != nil }},
	{"gateway-dispatch", func(w *WorkflowData) bool { return len(w.Connectors.WebhookSubscriptions) > 0 }},
	{"gateway-dispatch-projects-items", func(w *WorkflowData) bool { return hasWebhookSubscriptionEvent(w, "projects_v2_item") }},
	{"gateway-dispatch-code-scanning-alert", func(w *WorkflowData) bool { return hasWebhookSubscriptionEvent(w, "code_scanning_alert") }},
	{"gateway-dispatch-dependabot-alerts", func(w *WorkflowData) bool { return hasWebhookSubscriptionEvent(w, "dependabot_alert") }},
	{"graders", func(w *WorkflowData) bool {
		return w.Slices.Graders.MainConfigured && w.Slices.Graders.HasGraders()
	}},
	{"merge-pull-request", func(w *WorkflowData) bool { return w.SafeOutputs != nil && w.SafeOutputs.MergePullRequest != nil }},
	{"create-issue-artifact", func(w *WorkflowData) bool { return w.SafeOutputs != nil && w.SafeOutputs.CreateIssueArtifact != nil }},
	{draftIssueStatusFeature, func(w *WorkflowData) bool { return w.SafeOutputs != nil && w.SafeOutputs.allowDraftIssueStatus }},
	{"security-advisory-safe-outputs", func(w *WorkflowData) bool {
		return w.SafeOutputs != nil && (w.SafeOutputs.CreateSecurityAdvisory != nil || w.SafeOutputs.AddSecurityAdvisoryComment != nil)
	}},
	{"lsp", func(w *WorkflowData) bool {
		return w.effectiveTools().LSP.Enabled()
	}},
	{"enclaves", func(w *WorkflowData) bool { return hasCloudHypervisorEnclaves(w) }},
	{"plugins", func(w *WorkflowData) bool { return isPluginsEnabled(w) }},
	{"drive-memory", func(w *WorkflowData) bool {
		return w.Slices.Memory.Drive != nil && len(w.Slices.Memory.Drive.Drives) > 0
	}},
	{"continual-experiments", func(w *WorkflowData) bool { return hasContinualExperiment(w.Slices.Experiments.Experiments) }},
	{"issue-intent", hasIssueIntentEnabled},
}

// hasIssueIntentEnabled reports whether any intent-capable safe output opts in with issue-intent: true.
func hasIssueIntentEnabled(w *WorkflowData) bool {
	so := w.SafeOutputs
	if so == nil {
		return false
	}
	var toggles []*bool
	if so.CloseIssues != nil {
		toggles = append(toggles, so.CloseIssues.IssueIntent)
	}
	if so.AddLabels != nil {
		toggles = append(toggles, so.AddLabels.IssueIntent)
	}
	if so.AssignToAgent != nil {
		toggles = append(toggles, so.AssignToAgent.IssueIntent)
	}
	if so.AssignToUser != nil {
		toggles = append(toggles, so.AssignToUser.IssueIntent)
	}
	if so.SetIssueType != nil {
		toggles = append(toggles, so.SetIssueType.IssueIntent)
	}
	if so.SetIssueField != nil {
		toggles = append(toggles, so.SetIssueField.IssueIntent)
	}
	return slices.ContainsFunc(toggles, issueIntentRequired)
}

func hasWebhookSubscriptionEvent(workflowData *WorkflowData, event string) bool {
	return slices.ContainsFunc(workflowData.Connectors.WebhookSubscriptions, func(subscription WebhookSubscription) bool { return subscription.Event == event })
}

func (c *Compiler) emitExperimentalFeatureWarningsTo(workflowData *WorkflowData, writer io.Writer) {
	type experimentalWarning struct {
		enabled bool
		message string
	}
	warnings := make([]experimentalWarning, 0, len(experimentalFeatureChecks))
	for _, check := range experimentalFeatureChecks {
		warnings = append(warnings, experimentalWarning{enabled: check.enabled(workflowData), message: experimentalFeatureWarning(check.id)})
	}
	for _, alias := range sliceutil.SortedKeys(workflowData.Connectors.Resolved) {
		warnings = append(warnings, experimentalWarning{
			enabled: workflowData.Connectors.Resolved[alias].Experimental,
			message: experimentalFeatureWarning("connectors") + "." + alias,
		})
	}
	for _, warning := range warnings {
		if warning.enabled {
			if c.batchMode {
				c.featureUsage[warning.message]++
			} else {
				writeExperimentalFeatureWarning(writer, warning.message)
			}
			c.IncrementExperimentalWarningCount()
		}
	}

	if shouldWarnSparseInteractionCells(workflowData) {
		writeExperimentalFeatureWarning(writer,
			"experiments: potential sparse interaction cells detected (multiple active experiments with weighted traffic). "+
				"Reporting should include factorial K1×K2 cell diagnostics before recommending promotion.")
		c.IncrementWarningCount()
	}
}

func writeExperimentalFeatureWarning(writer io.Writer, message string) {
	if _, err := fmt.Fprintln(writer, console.FormatWarningMessageStderr(message)); err != nil {
		workflowLog.Printf("Failed to write compiler warning: %v", err)
	}
}

func hasContinualExperiment(configs map[string]*ExperimentConfig) bool {
	for _, config := range configs {
		if config != nil && config.Continual != nil {
			return true
		}
	}
	return false
}

func (c *Compiler) validateGitHubToolsAndPermissions(workflowData *WorkflowData, markdownPath string, workflowPermissions *Permissions) error {
	workflowLog.Printf("Validating GitHub tools against enabled toolsets")
	if workflowData.Tools != nil && workflowData.Tools.GitHub != nil {
		allowedTools := workflowData.Tools.GitHub.Allowed.ToStringSlice()
		enabledToolsets := c.cachedParsedGitHubToolsets(workflowData)
		if err := ValidateGitHubToolsAgainstToolsets(allowedTools, enabledToolsets); err != nil {
			return formatCompilerError(markdownPath, "error", err.Error(), err)
		}
		originalToolsets := workflowData.Tools.GitHub.Toolset.ToStringSlice()
		if slices.Contains(originalToolsets, "projects") {
			fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr("The 'projects' toolset requires additional authentication."))
			fmt.Fprintln(os.Stderr, console.FormatInfoMessageStderr("See: https://github.github.com/gh-aw/reference/auth-projects/"))
		}
	}
	workflowLog.Printf("Validating permissions for agentic-workflows tool")
	if workflowData.Tools.HasTool("agentic-workflows") {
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
	for _, r := range workflowData.Resources {
		if strings.Contains(r, "${{") {
			return formatCompilerError(markdownPath, "error",
				fmt.Sprintf("resources entry %q contains GitHub Actions expression syntax (${{) which is not allowed; use static paths only", r), nil)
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

// shouldWarnSparseInteractionCells reports whether the compiler should emit a
// sparse-cell interaction warning.
func shouldWarnSparseInteractionCells(workflowData *WorkflowData) bool {
	if workflowData == nil || len(workflowData.Slices.Experiments.Experiments) <= 1 {
		return false
	}
	return hasWeightedTrafficExperiment(workflowData.Slices.Experiments.Experiments)
}

// hasWeightedTrafficExperiment returns true when any declared experiment config
// includes a well-formed weight vector (same length as variants, at least one value).
func hasWeightedTrafficExperiment(configs map[string]*ExperimentConfig) bool {
	if len(configs) == 0 {
		return false
	}
	for _, cfg := range configs {
		if cfg == nil || len(cfg.Variants) == 0 {
			continue
		}
		if len(cfg.Weight) == len(cfg.Variants) {
			return true
		}
	}
	return false
}

// validateGCPWIFEngineAuth returns an error when engine.auth declares
// provider=gcp with type=github-oidc but is missing one or more of the three
// required fields (workload-identity-provider, service-account, project).
// Without these fields the WIF exchange cannot succeed and GEMINI_API_KEY will
// also be absent, causing a guaranteed runtime failure that is hard to diagnose.
func validateGCPWIFEngineAuth(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.Auth == nil {
		return nil
	}
	auth := workflowData.EngineConfig.Auth
	if auth.Type != "github-oidc" || auth.Provider != "gcp" {
		return nil
	}

	var missing []string
	if auth.GoogleWorkloadIdentityProvider == "" {
		missing = append(missing, "workload-identity-provider")
	}
	if auth.GoogleServiceAccount == "" {
		missing = append(missing, "service-account")
	}
	if auth.GoogleProject == "" {
		missing = append(missing, "project")
	}
	if len(missing) > 0 {
		return fmt.Errorf("engine.auth with provider=gcp requires the following fields: %s", strings.Join(missing, ", "))
	}
	return nil
}

func (c *Compiler) validateWIFEngineAuth(workflowData *WorkflowData) error {
	if err := validateDatabricksOIDC(workflowData); err != nil {
		return err
	}
	if workflowData != nil && workflowData.SafeOutputs != nil && workflowData.SafeOutputs.ThreatDetection != nil &&
		!workflowData.SafeOutputs.ThreatDetection.EngineDisabled {
		engineID := c.getThreatDetectionEngineID(workflowData)
		detectionData := bundledDetectorSetupWithPins(workflowData, engineID, c.detectorPinNotices())
		detectionData.Model = inheritedDetectionModel(workflowData, engineID)
		if workflowData.SafeOutputs.ThreatDetection.Model != "" {
			detectionData.Model = workflowData.SafeOutputs.ThreatDetection.Model
		}
		if err := validateDatabricksOIDC(detectionData); err != nil {
			return fmt.Errorf("safe-outputs.threat-detection: %w", err)
		}
	}
	if err := validateTargetAuthSchemes(workflowData); err != nil {
		return err
	}
	if err := validateAzureWIFEngineAuth(workflowData); err != nil {
		return err
	}
	if err := validateGCPWIFEngineAuth(workflowData); err != nil {
		return err
	}
	if err := validateOpenAIWIFEngineAuthAtPath(workflowData, "engine"); err != nil {
		return err
	}
	return c.validateThreatDetectionOpenAIWIFEngineAuth(workflowData)
}

func validateDatabricksOIDC(input engineInput) error {
	data := engineSettings(input)
	if data == nil || data.EngineConfig == nil {
		return nil
	}
	config := data.EngineConfig
	auth := config.Auth
	agent := getAgentConfig(data)
	if !isDatabricksOIDC(data) && effectiveDatabricksAuthProvider(data) != "databricks" {
		return nil
	}
	if !isDatabricksOIDC(data) {
		return errors.New("databricks OIDC requires engine.auth with type=github-oidc and provider=databricks")
	}
	if agent != nil {
		for _, key := range []string{"AWF_AUTH_TYPE", "AWF_AUTH_PROVIDER", "AWF_AUTH_DATABRICKS_HOST", "AWF_AUTH_OIDC_AUDIENCE", "ANTHROPIC_BASE_URL"} {
			if _, ok := agent.Env[key]; ok {
				return fmt.Errorf("sandbox.agent.env.%s cannot override Databricks OIDC configuration; use engine.env", key)
			}
		}
	}
	for key, expected := range map[string]string{"AWF_AUTH_TYPE": "github-oidc", "AWF_AUTH_PROVIDER": "databricks"} {
		if value, ok := config.Env[key]; ok && value != expected {
			return fmt.Errorf("engine.env.%s must match engine.auth for Databricks OIDC", key)
		}
	}
	hostValue, audience := auth.DatabricksHost, auth.Audience
	if value, ok := config.Env["AWF_AUTH_DATABRICKS_HOST"]; ok {
		hostValue = value
	}
	if value, ok := config.Env["AWF_AUTH_OIDC_AUDIENCE"]; ok {
		audience = value
	}
	if strings.TrimSpace(auth.DatabricksHost) == "" || strings.TrimSpace(hostValue) == "" || strings.TrimSpace(audience) == "" {
		return errors.New("engine.auth with provider=databricks requires databricks-host and audience")
	}
	if config.ID != "claude" {
		return errors.New("engine.id: auth.provider=databricks requires claude")
	}
	if NewClaudeEngine().ResolveLLMProvider(data) != LLMProviderAnthropic {
		return errors.New("engine.auth with provider=databricks requires the Anthropic inference provider")
	}
	if !isFirewallEnabled(data) {
		return errors.New("engine.auth with provider=databricks requires the firewall to be enabled")
	}
	if err := validateDatabricksURLs(auth.DatabricksHost, hostValue, config.Env["ANTHROPIC_BASE_URL"]); err != nil {
		return err
	}
	for _, arg := range customAWFArgs(data) {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--config", "--anthropic-api-target", "--anthropic-api-base-path":
			return fmt.Errorf("%s cannot be used with Databricks OIDC; configure the gateway through engine.env.ANTHROPIC_BASE_URL", name)
		}
	}
	return validateAWFFeatureVersion(data, "engine.auth", "Databricks OIDC", string(constants.AWFDatabricksOIDCMinVersion))
}

func effectiveDatabricksAuthProvider(data *EngineRun) string {
	provider, ok := parseEnvYAMLSection(data.Env)["AWF_AUTH_PROVIDER"].(string)
	if !ok {
		provider = ""
	}
	config := data.EngineConfig
	if value, ok := config.Env["AWF_AUTH_PROVIDER"]; ok {
		provider = value
	} else if config.Auth != nil && config.Auth.Provider != "" {
		provider = config.Auth.Provider
	}
	if agent := getAgentConfig(data); agent != nil {
		if value, ok := agent.Env["AWF_AUTH_PROVIDER"]; ok {
			provider = value
		}
	}
	return provider
}

func validateDatabricksURLs(declaredHost, effectiveHost, base string) error {
	var host *url.URL
	for _, value := range []string{declaredHost, effectiveHost} {
		parsed, err := parseDatabricksHTTPSURL(value)
		if err != nil || strings.Contains(value, "${{") || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" || strings.Contains(value, "#") {
			return errors.New("declared and effective engine.auth.databricks-host must be a literal HTTPS workspace origin without credentials, path, query, or fragment")
		}
		host = parsed
	}
	if strings.TrimSpace(base) == "" {
		return errors.New("engine.auth with provider=databricks requires engine.env.ANTHROPIC_BASE_URL")
	}
	if strings.Contains(base, "${{") || strings.ContainsAny(base, "`\\") {
		return errors.New("engine.env.ANTHROPIC_BASE_URL must be a literal URL without backticks or backslashes for Databricks OIDC")
	}
	target, err := parseDatabricksHTTPSURL(base)
	if err != nil || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" || strings.Contains(base, "#") ||
		!strings.EqualFold(host.Hostname(), target.Hostname()) || httpsPort(host) != httpsPort(target) {
		return errors.New("engine.env.ANTHROPIC_BASE_URL must have the same HTTPS origin as engine.auth.databricks-host and no query or fragment")
	}
	return nil
}

func parseDatabricksHTTPSURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("invalid HTTPS URL")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("invalid HTTPS port")
		}
	}
	return u, nil
}

func httpsPort(u *url.URL) string {
	if u.Port() == "" {
		return "443"
	}
	return u.Port()
}

func validateTargetAuthSchemes(data *WorkflowData) error {
	for _, provider := range []string{"openai", "anthropic"} {
		if target := extractAPITargetConfig(data, provider); target != nil && target.AuthScheme != "" {
			if err := validateAWFFeatureVersion(data, "sandbox.agent.targets."+provider+".auth-scheme", "static authentication schemes", string(constants.AWFDatabricksOIDCMinVersion)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Compiler) validateThreatDetectionOpenAIWIFEngineAuth(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.SafeOutputs == nil || workflowData.SafeOutputs.ThreatDetection == nil ||
		workflowData.SafeOutputs.ThreatDetection.EngineDisabled {
		return nil
	}
	engineID := c.getThreatDetectionEngineID(workflowData)
	detectionData := bundledDetectorSetupWithPins(workflowData, engineID, c.detectorPinNotices())
	detectionData.Model = inheritedDetectionModel(workflowData, engineID)
	if workflowData.SafeOutputs.ThreatDetection.Model != "" {
		detectionData.Model = workflowData.SafeOutputs.ThreatDetection.Model
	}
	if err := validateOpenAIWIFEngineAuthAtPath(detectionData, "safe-outputs.threat-detection.engine"); err != nil {
		return err
	}
	return nil
}

func validateOpenAIWIFEngineAuthAtPath(input engineInput, engineConfigPath string) error {
	workflowData := engineSettings(input)
	if workflowData == nil || workflowData.EngineConfig == nil {
		return nil
	}
	auth := resolveOpenAIWIFAuth(workflowData.EngineConfig)
	if auth == nil {
		return nil
	}

	var missing []string
	if auth.OpenAIIdentityProviderID == "" {
		missing = append(missing, "identity-provider-id")
	}
	if auth.ServiceAccountID == "" {
		missing = append(missing, "service-account-id")
	}
	if auth.Audience == "" {
		missing = append(missing, "audience")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s.auth with provider=openai requires the following fields: %s", engineConfigPath, strings.Join(missing, ", "))
	}
	if workflowData.EngineConfig.ID != "codex" {
		return fmt.Errorf("%s.id: auth.provider=openai requires codex", engineConfigPath)
	}
	if !isFirewallEnabled(workflowData) {
		return fmt.Errorf("%s.auth with provider=openai requires the firewall to be enabled", engineConfigPath)
	}
	if NewCodexEngine().ResolveLLMProvider(workflowData) != LLMProviderOpenAI {
		return fmt.Errorf("%s.auth with provider=openai requires the OpenAI inference provider", engineConfigPath)
	}
	if err := validateOpenAIWIFVersionSupport(workflowData, engineConfigPath); err != nil {
		return err
	}
	return nil
}

func validateOpenAIWIFVersionSupport(workflowData engineInput, engineConfigPath string) error {
	return validateAWFFeatureVersion(workflowData, engineConfigPath+".auth", "OpenAI WIF", string(constants.AWFOpenAIWIFMinVersion))
}

func validateAWFFeatureVersion(workflowData engineInput, configPath, feature, minVersion string) error {
	firewallConfig := getFirewallConfig(workflowData)
	configuredVersion := ""
	if firewallConfig != nil {
		configuredVersion = firewallConfig.Version
	}
	effectiveVersion := configuredVersion
	if effectiveVersion == "" {
		effectiveVersion = string(constants.DefaultFirewallVersion)
	}
	if !isFullSemanticVersion(effectiveVersion) || semverutil.Compare(effectiveVersion, minVersion) < 0 {
		return NewValidationError(
			configPath,
			effectiveVersion,
			fmt.Sprintf("%s requires AWF %s or newer", feature, minVersion),
			fmt.Sprintf("The effective AWF version is %s. Set sandbox.agent.version or network.firewall.version to %s or newer.", effectiveVersion, minVersion),
		)
	}

	if agentConfig := getAgentConfig(workflowData); agentConfig != nil {
		if image, ok := agentConfig.Images[awfImageRoleAPIProxy]; ok {
			imageTag, found := imageReferenceTag(image)
			if !found || !isFullSemanticVersion(imageTag) || semverutil.Compare(imageTag, minVersion) < 0 {
				return NewValidationError(
					"sandbox.agent.images.api-proxy",
					image,
					fmt.Sprintf("%s requires an API proxy image tagged %s or newer", feature, minVersion),
					fmt.Sprintf("The API proxy image tag %q does not establish support for %s. Use a digest-pinned image with a semantic version tag of %s or newer.", imageTag, feature, minVersion),
				)
			}
		}
	}
	for _, arg := range customAWFArgs(workflowData) {
		name, _, _ := strings.Cut(arg, "=")
		switch name {
		case "--image-tag", "--image-registry", "--build-local", "--config":
			return fmt.Errorf("%s cannot be used with %s because it can override the validated API proxy image", name, feature)
		}
	}
	return nil
}

func isFullSemanticVersion(version string) bool {
	version = strings.TrimPrefix(version, "v")
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return false
			}
		}
	}
	return semverutil.IsValid(version)
}

func validateAzureWIFEngineAuth(workflowData *WorkflowData) error {
	if workflowData == nil || workflowData.EngineConfig == nil || workflowData.EngineConfig.Auth == nil {
		return nil
	}
	auth := workflowData.EngineConfig.Auth
	if auth.Type != "github-oidc" || auth.Provider != "azure" {
		return nil
	}

	var missing []string
	if auth.AzureTenantID == "" {
		missing = append(missing, "azure-tenant-id")
	}
	if auth.AzureClientID == "" {
		missing = append(missing, "azure-client-id")
	}
	if len(missing) > 0 {
		return fmt.Errorf("engine.auth with provider=azure requires the following fields: %s", strings.Join(missing, ", "))
	}
	return nil
}

// emitSamplesCoverageWarnings warns when samples replay is active but one or
// more enabled safe outputs declare no `samples:` entries. Without samples the
// deterministic replay driver never calls those handlers, so the run silently
// succeeds without performing the configured operation — a failure mode that is
// otherwise only visible by inspecting `GH_AW_SAMPLES` in the lock file.
func (c *Compiler) emitSamplesCoverageWarnings(workflowData *WorkflowData, markdownPath string) {
	if workflowData == nil || !workflowData.Slices.WorkflowPolicy.UseSamples {
		return
	}
	missing := safeOutputsMissingSamples(workflowData.SafeOutputs)
	if len(missing) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning",
		fmt.Sprintf("samples replay is enabled but no samples are configured for: %s. "+
			"These safe outputs will not be exercised — the replay driver replaces the agent, "+
			"so the run succeeds without producing any output for them. "+
			"Add a `samples:` list under each safe output to replay it deterministically.",
			strings.Join(missing, ", "))))
	c.IncrementWarningCount()
}

func parseEnvYAMLSection(envYAML string) map[string]any {
	if strings.TrimSpace(envYAML) == "" {
		return nil
	}
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(envYAML), &raw); err != nil {
		return nil
	}
	if envMap, ok := raw["env"].(map[string]any); ok {
		return envMap
	}
	return raw
}
