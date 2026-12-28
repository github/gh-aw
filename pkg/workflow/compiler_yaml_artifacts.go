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
	pin, prefix string
	condition   actions.Context
	comment     string
}

func postAgentUpload(step actions.Step) jobsteps.List {
	return jobsteps.Generated(step, &jobsteps.GeneratedOptions{AgentUpload: true})
}

func validateAgentUploads(steps jobsteps.List) error {
	order := NewStepOrderTracker()
	order.MarkAgentExecutionComplete()
	if err := steps.CheckAgentUploads(order.RecordSecretRedaction, order.RecordArtifactUpload); err != nil {
		return err
	}
	return order.ValidateStepOrdering()
}

func agentUploadCondition(redaction string, protected bool) actions.Context {
	condition := "always() && " + redaction + " && steps.validate_final_recovery_envelopes.outcome == 'success'"
	if protected {
		condition += " && steps.parse_agent_logs.outcome == 'success'"
	}
	return actions.Context(condition)
}

func (upload agentUpload) step(name, artifact string, paths []string) jobsteps.List {
	step := actions.ActionStep{Uses: upload.pin}
	step.Name, step.If, step.ContinueOnError = name, upload.condition, actions.Boolean(true)
	step.Comment = upload.comment
	step.SetWith("name", actions.Literal(upload.prefix+artifact))
	step.SetWith("path", actions.Literal(strings.Join(paths, "\n")+"\n"))
	step.SetWith("if-no-files-found", actions.Literal("ignore"))
	return postAgentUpload(step)
}

func (c *compilation) writeTrackedSecretRedactionStep(refs jobsteps.References, data *WorkflowData, stagedPlan *DurableExecutionPlan) jobsteps.List {
	steps := c.writeSecretRedactionStep(refs, data, stagedPlan)
	steps.Append(jobsteps.Generated(generateRecoveryEnvelopeValidationStep("validate_recovery_envelopes", "staging uploads", data, c.getActionPin), nil))
	return steps.AsFragment()
}

func generateRecoveryEnvelopeValidationStep(id, target string, data *WorkflowData, pinAction func(string) string, additionalRoots ...string) actions.ActionStep {
	step := runnerTempScriptStep(pinAction("actions/github-script"), "const { main } = require('"+SetupActionDestination+"/validate_recovery_envelopes.cjs');\nmain({ core, additionalRoots: JSON.parse(process.env.GH_AW_RECOVERY_ADDITIONAL_ROOTS) });\n")
	step.Name, step.ID = "Validate recovery envelopes for "+target, actions.StepID(id)
	step.If = actions.Context("always() && " + secretMaskingSuccessCondition(data))
	for _, name := range objectPackLimitEnvNames {
		step.SetEnv(name, actions.Literal("${{ vars."+name+" }}"))
	}
	if additionalRoots == nil {
		additionalRoots = []string{}
	}
	encoded, _ := json.Marshal(additionalRoots) //nolint:jsonmarshalignoredeerror // A slice of strings is always JSON-serializable.
	// Pin even an empty list: inherited GITHUB_ENV values must not authorize roots.
	step.SetEnv("GH_AW_RECOVERY_ADDITIONAL_ROOTS", actions.Literal(string(encoded)))
	return step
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

func (upload agentUpload) fallback(firewall, arcDind bool) jobsteps.List {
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

	upload.comment = "Small dedicated copy of the agent output so safe-output processing\nsurvives a failed or timed-out upload of the larger agent artifact"
	return upload.step("Upload agent output fallback artifact", constants.AgentOutputFallbackArtifactName.String(), paths)
}
