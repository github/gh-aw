package workflow

import (
	"encoding/json"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
)

var compilerYamlArtifactsLog = logger.New("workflow:compiler_yaml_artifacts")

// generateExtractAccessLogs is a legacy method that no longer does anything
// Network filtering is now handled at the workflow level
func (c *Compiler) generateExtractAccessLogs(yaml *strings.Builder, tools map[string]any) {
	// No proxy tools anymore - network filtering is handled at workflow level
}

// generateUploadAccessLogs is a legacy method that no longer does anything
// Network filtering is now handled at the workflow level
func (c *Compiler) generateUploadAccessLogs(yaml *strings.Builder, tools map[string]any) {
	// No proxy tools anymore - network filtering is handled at workflow level
}

// generateUnifiedArtifactUpload generates a single step that uploads all agent job artifacts
// This consolidates multiple individual upload steps into one, improving workflow readability
// and reliability. The step always runs (even on cancellation) and ignores missing files.
// Uploads require successful built-in and custom secret redaction.
// prefix is prepended to the artifact name to avoid clashes in workflow_call context.
func (c *Compiler) generateUnifiedArtifactUpload(yaml *strings.Builder, paths []string, prefix string, data *WorkflowData, protectedSessionCapture bool) {
	if len(paths) == 0 {
		compilerYamlArtifactsLog.Print("No paths to upload, skipping unified artifact upload")
		return
	}

	compilerYamlArtifactsLog.Printf("Generating unified artifact upload with %d paths", len(paths))

	artifactName := prefix + "agent"

	// Record the unified upload so the step-order validator can verify it comes after
	// secret redaction, covering all collected paths in a single check.
	c.stepOrderTracker.RecordArtifactUpload("Upload agent artifacts", paths)

	yaml.WriteString("      - name: Upload agent artifacts\n")
	condition := "always() && " + secretRedactionSuccessCondition(data)
	condition += " && steps.validate_final_recovery_envelopes.outcome == 'success'"
	if protectedSessionCapture {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	yaml.WriteString("        if: " + condition + "\n")
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/upload-artifact") + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          name: " + artifactName + "\n")

	// Write paths as multi-line YAML string
	yaml.WriteString("          path: |\n")
	for _, path := range paths {
		yaml.WriteString("            " + path + "\n")
	}

	yaml.WriteString("          if-no-files-found: ignore\n")

	compilerYamlArtifactsLog.Printf("Generated unified artifact upload step with %d paths", len(paths))
}

func (c *Compiler) generateTrackedSecretRedactionStep(yaml *strings.Builder, yamlContent string, data *WorkflowData, stagedDurableFiles bool) {
	var step strings.Builder
	c.generateSecretRedactionStep(&step, yamlContent, data, stagedDurableFiles)
	yaml.WriteString(strings.Replace(step.String(),
		"      - name: Redact secrets in logs\n",
		"      - name: Redact secrets in logs\n        id: redact_secrets\n",
		1))
	generateRecoveryEnvelopeValidationStep(yaml, "validate_recovery_envelopes", data, c.getActionPin)
}

func generateRecoveryEnvelopeValidationStep(yaml *strings.Builder, id string, data *WorkflowData, pinAction func(string) string, additionalRoots ...string) {
	yaml.WriteString("      - name: Validate recovery envelopes before upload\n")
	yaml.WriteString("        id: " + id + "\n")
	yaml.WriteString("        if: always() && " + secretMaskingSuccessCondition(data) + "\n")
	yaml.WriteString("        uses: " + pinAction("actions/github-script") + "\n")
	yaml.WriteString("        env:\n")
	for _, name := range objectPackLimitEnvNames {
		yaml.WriteString("          " + name + ": ${{ vars." + name + " }}\n")
	}
	if additionalRoots == nil {
		additionalRoots = []string{}
	}
	encoded, _ := json.Marshal(additionalRoots) //nolint:jsonmarshalignoredeerror // A slice of strings is always JSON-serializable.
	// Pin even an empty list: inherited GITHUB_ENV values must not authorize roots.
	yaml.WriteString("          GH_AW_RECOVERY_ADDITIONAL_ROOTS: '" + strings.ReplaceAll(string(encoded), "'", "''") + "'\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          script: |\n")
	yaml.WriteString("            const { main } = require('${{ runner.temp }}/gh-aw/actions/validate_recovery_envelopes.cjs');\n")
	yaml.WriteString("            main({ core, additionalRoots: JSON.parse(process.env.GH_AW_RECOVERY_ADDITIONAL_ROOTS) });\n")
}

// Scan the directory before any glob, including compiler-approved environment paths.
func recoveryArtifactScanRoots(paths []string) []string {
	var roots []string
	for _, artifactPath := range paths {
		if strings.HasPrefix(artifactPath, "!") {
			continue
		}
		if artifactPath == conditionalOTLPMetricsArtifactPath || artifactPath == conditionalArcDindOTLPMetricsArtifactPath {
			continue
		}
		if artifactPath == buildConditionalAWFReflectArtifactPath(false) || artifactPath == buildConditionalAWFReflectArtifactPath(true) {
			continue
		}
		if wildcard := strings.IndexAny(artifactPath, "*?["); wildcard >= 0 {
			artifactPath = path.Dir(artifactPath[:wildcard])
		}
		roots = append(roots, artifactPath)
	}
	return roots
}

// generateAgentOutputFallbackUpload generates a small, dedicated artifact upload containing
// processed agent output, accounting evidence, and routing verdict recovery signals. These
// files are also part of the unified "agent" artifact (or derived from it), but that artifact
// is large and its upload is best-effort (continue-on-error). When the upload times out,
// downstream jobs cannot download the agent artifact and safe outputs or routing observations
// are dropped or misclassified. Uploading the small payload separately gives those jobs a
// reliable fallback source.
// prefix is prepended to the artifact name to avoid clashes in workflow_call context.
func (c *Compiler) generateAgentOutputFallbackUpload(yaml *strings.Builder, data *WorkflowData, prefix string, protectedSessionCapture bool) {
	if (data.SafeOutputs == nil || data.SafeOutputs.AutoInjectedCreateIssue) && data.RoutingLearningMode == "" {
		return
	}

	paths := []string{
		constants.TmpGhAwDirSlash + constants.AgentOutputFilename.String(),
		constants.TmpGhAwDirSlash + constants.SafeOutputsFilename.String(),
		agentExecutionEvidencePath,
		agentExecutionExitCodePath,
		constants.TmpGhAwDirSlash + "agent-errors.jsonl",
		constants.TmpGhAwDirSlash + "agent_usage.jsonl",
		constants.TmpGhAwDirSlash + "agent_usage.json",
		constants.TmpGhAwDirSlash + "agent/harness_retry.json",
		constants.TmpGhAwDirSlash + "agent/model-endpoint-mismatch.json",
		constants.TmpGhAwDirSlash + "agent/routing-refusal.json",
		constants.TmpGhAwDirSlash + "agent/upstream-errors-fallback.jsonl",
		constants.TmpGhAwDirSlash + "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl",
		constants.TmpGhAwDirSlash + "sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl",
		constants.TmpGhAwDirSlash + "sandbox/firewall-audit-logs/api-proxy-logs/adaptive-selection.jsonl",
		path.Join(constants.AWFProxyLogsDir.String(), "api-proxy-logs/token-usage.jsonl"),
		path.Join(constants.AWFProxyLogsDir.String(), "api-proxy-logs/model-routing.jsonl"),
		path.Join(constants.AWFProxyLogsDir.String(), "api-proxy-logs/adaptive-selection.jsonl"),
		path.Join(constants.AWFProxyLogsDir.String(), "api-proxy-logs/agent-runtime/host-outcome.json"),
		path.Join(constants.AWFAuditDir.String(), "api-proxy-logs/token-usage.jsonl"),
		path.Join(constants.AWFAuditDir.String(), "api-proxy-logs/model-routing.jsonl"),
		path.Join(constants.AWFAuditDir.String(), "api-proxy-logs/adaptive-selection.jsonl"),
		path.Join(constants.AWFAuditDir.String(), "api-proxy-logs/agent-runtime/host-outcome.json"),
	}
	if isFirewallEnabled(data) {
		paths = append(paths, constants.AWFResolvedConfigFilePath.String())
	}

	if isArcDindTopology(data) {
		paths = rewriteTmpGhAwPathsForArcDind(paths)
	}

	c.stepOrderTracker.RecordArtifactUpload("Upload agent output fallback artifact", paths)

	yaml.WriteString("      # Small dedicated copy of the agent output so safe-output processing\n")
	yaml.WriteString("      # survives a failed or timed-out upload of the larger agent artifact\n")
	yaml.WriteString("      - name: Upload agent output fallback artifact\n")
	condition := "always() && " + secretRedactionSuccessCondition(data)
	condition += " && steps.validate_final_recovery_envelopes.outcome == 'success'"
	if protectedSessionCapture {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	yaml.WriteString("        if: " + condition + "\n")
	yaml.WriteString("        continue-on-error: true\n")
	yaml.WriteString("        uses: " + c.getActionPin("actions/upload-artifact") + "\n")
	yaml.WriteString("        with:\n")
	yaml.WriteString("          name: " + prefix + constants.AgentOutputFallbackArtifactName.String() + "\n")
	yaml.WriteString("          path: |\n")
	for _, path := range paths {
		yaml.WriteString("            " + path + "\n")
	}
	yaml.WriteString("          if-no-files-found: ignore\n")

	compilerYamlArtifactsLog.Print("Generated agent output fallback artifact upload step")
}
