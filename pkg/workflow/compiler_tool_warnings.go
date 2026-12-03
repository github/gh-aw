package workflow

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/sliceutil"
	"github.com/goccy/go-yaml"
)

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
	if workflowData == nil || hasCopilotRequestsWritePermission(workflowData) ||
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
	if configuredEngineID != "pi" || c.getThreatDetectionEngineID(workflowData) != "copilot" {
		return false
	}

	effectiveEnv := mergeThreatDetectionEngineEnv(workflowData, c.getThreatDetectionEngineID(workflowData), detectionEnv)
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
	if configuredEngineID == "" || configuredEngineID == detectionEngineID || configuredEngineID == "pi" || isThreatDetectionCapableEngineID(configuredEngineID) {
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
	if workflowData.SafeOutputs != nil && hasWorkflowDispatchInputs(workflowData.On) && workflowData.ConcurrencyJobDiscriminator == "" {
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
	for _, warning := range repoMemoryLedgerLimitWarnings(workflowData.RepoMemoryConfig) {
		fmt.Fprintln(os.Stderr, formatCompilerMessage(markdownPath, "warning", warning))
		c.IncrementWarningCount()
	}
	c.emitSamplesCoverageWarnings(workflowData, markdownPath)
	if len(workflowData.Command) > 0 && len(workflowData.Bots) > 0 {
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

func hasWorkflowDispatchInputs(onYAML string) bool {
	var parsedData map[string]any
	if err := yaml.Unmarshal([]byte(onYAML), &parsedData); err != nil {
		return false
	}
	onMap, ok := parsedData["on"].(map[string]any)
	if !ok {
		return false
	}
	workflowDispatch, ok := onMap["workflow_dispatch"].(map[string]any)
	if !ok {
		return false
	}
	inputs, ok := workflowDispatch["inputs"].(map[string]any)
	return ok && len(inputs) > 0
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
	{"copilot-dynamic-workflows", func(w *WorkflowData) bool {
		return ResolveEngineID(w) == string(constants.CopilotEngine) && w.EngineConfig.DynamicWorkflowsEnabled()
	}},
	{"rate-limit", func(w *WorkflowData) bool { return w.RateLimit != nil }},
	{"skip-if-decision", isSkipIfDecisionEnabled},
	{"token-broker", func(w *WorkflowData) bool { return w.TokenBrokerEnabled }},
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
	{"gateway-dispatch", func(w *WorkflowData) bool { return len(w.WebhookSubscriptions) > 0 }},
	{"gateway-dispatch-projects-items", func(w *WorkflowData) bool { return hasWebhookSubscriptionEvent(w, "projects_v2_item") }},
	{"gateway-dispatch-code-scanning-alert", func(w *WorkflowData) bool { return hasWebhookSubscriptionEvent(w, "code_scanning_alert") }},
	{"gateway-dispatch-dependabot-alerts", func(w *WorkflowData) bool { return hasWebhookSubscriptionEvent(w, "dependabot_alert") }},
	{"graders", func(w *WorkflowData) bool {
		return w.RawFrontmatter["graders"] != nil && w.Graders != nil && w.Graders.HasGraders()
	}},
	{"merge-pull-request", func(w *WorkflowData) bool { return w.SafeOutputs != nil && w.SafeOutputs.MergePullRequest != nil }},
	{"security-advisory-safe-outputs", func(w *WorkflowData) bool {
		return w.SafeOutputs != nil && (w.SafeOutputs.CreateSecurityAdvisory != nil || w.SafeOutputs.AddSecurityAdvisoryComment != nil)
	}},
	{"lsp", func(w *WorkflowData) bool { return len(w.LSP) > 0 }},
	{"enclaves", hasCloudHypervisorEnclaves},
	{"plugins", func(w *WorkflowData) bool { return len(w.Plugins) > 0 }},
	{"drive-memory", func(w *WorkflowData) bool { return w.DriveMemoryConfig != nil && len(w.DriveMemoryConfig.Drives) > 0 }},
	{"continual-experiments", func(w *WorkflowData) bool { return hasContinualExperiment(w.ExperimentConfigs) }},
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
	return slices.ContainsFunc(workflowData.WebhookSubscriptions, func(subscription WebhookSubscription) bool { return subscription.Event == event })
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
	for _, alias := range sliceutil.SortedKeys(workflowData.Connectors) {
		warnings = append(warnings, experimentalWarning{
			enabled: workflowData.Connectors[alias].Experimental,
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

// shouldWarnSparseInteractionCells reports whether the compiler should emit a
// sparse-cell interaction warning.
func shouldWarnSparseInteractionCells(workflowData *WorkflowData) bool {
	if workflowData == nil || len(workflowData.Experiments) <= 1 {
		return false
	}
	return hasWeightedTrafficExperiment(workflowData.ExperimentConfigs)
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

// emitSamplesCoverageWarnings warns when samples replay is active but one or
// more enabled safe outputs declare no `samples:` entries. Without samples the
// deterministic replay driver never calls those handlers, so the run silently
// succeeds without performing the configured operation — a failure mode that is
// otherwise only visible by inspecting `GH_AW_SAMPLES` in the lock file.
func (c *Compiler) emitSamplesCoverageWarnings(workflowData *WorkflowData, markdownPath string) {
	if workflowData == nil || !workflowData.UseSamples {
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
