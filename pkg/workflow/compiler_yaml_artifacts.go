package workflow

import (
	"encoding/json"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

type agentUpload struct {
	order       *StepOrderTracker
	pin, prefix string
	condition   actions.Context
}

func agentUploadCondition(redaction string, protected bool) actions.Context {
	condition := "always() && " + redaction + " && steps.validate_final_recovery_envelopes.outcome == 'success'"
	if protected {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	return actions.Context(condition)
}

func (upload agentUpload) step(name, artifact string, paths []string) actions.ActionStep {
	upload.order.RecordArtifactUpload(name, paths)
	step := actions.ActionStep{Uses: upload.pin}
	step.Name, step.If, step.ContinueOnError = name, upload.condition, actions.Boolean(true)
	step.SetWith("name", actions.Literal(upload.prefix+artifact))
	step.SetWith("path", actions.Literal(strings.Join(paths, "\n")+"\n"))
	step.SetWith("if-no-files-found", actions.Literal("ignore"))
	return step
}

func (c *compilation) generateTrackedSecretRedactionStep(order *StepOrderTracker, yaml *strings.Builder, yamlContent string, data *WorkflowData, stagedPlan *DurableExecutionPlan) tokenFields {
	return c.writeTrackedSecretRedactionStep(order, yaml, jobsteps.ScanSecrets(yamlContent), data, stagedPlan)
}
func (c *compilation) writeTrackedSecretRedactionStep(order *StepOrderTracker, yaml *strings.Builder, refs jobsteps.References, data *WorkflowData, stagedPlan *DurableExecutionPlan) tokenFields {
	fields := c.writeSecretRedactionStep(order, yaml, refs, data, stagedPlan)
	generateRecoveryEnvelopeValidationStep(yaml, "validate_recovery_envelopes", "staging uploads", data, c.getActionPin)
	return fields
}

func generateRecoveryEnvelopeValidationStep(yaml *strings.Builder, id, target string, data *WorkflowData, pinAction func(string) string, additionalRoots ...string) {
	yaml.WriteString("      - name: Validate recovery envelopes for " + target + "\n")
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

func (upload agentUpload) fallback(firewall, arcDind bool) actions.ActionStep {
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
	if firewall {
		paths = append(paths, constants.AWFResolvedConfigFilePath.String())
	}

	if arcDind {
		paths = rewriteTmpGhAwPathsForArcDind(paths)
	}

	step := upload.step("Upload agent output fallback artifact", constants.AgentOutputFallbackArtifactName.String(), paths)
	step.Comment = "Small dedicated copy of the agent output so safe-output processing\nsurvives a failed or timed-out upload of the larger agent artifact"
	return step
}
