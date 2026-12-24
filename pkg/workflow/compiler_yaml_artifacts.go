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

func (c *compilation) trackedRedaction(order *StepOrderTracker, refs jobsteps.References, data *WorkflowData, staged *DurableExecutionPlan) jobsteps.List {
	list := c.secretRedaction(order, refs, data, staged)
	list.Append(jobsteps.Generated(recoveryValidation("validate_recovery_envelopes", "staging uploads", secretMaskingSuccessCondition(data), c.getActionPin), nil))
	return list
}

func recoveryValidation(id, target, masked string, pin func(string) string, roots ...string) actions.ActionStep {
	step := runnerTempScriptStep(pin("actions/github-script"), `const { main } = require('${{ runner.temp }}/gh-aw/actions/validate_recovery_envelopes.cjs');
main({ core, additionalRoots: JSON.parse(process.env.GH_AW_RECOVERY_ADDITIONAL_ROOTS) });
`)
	step.Name, step.ID, step.If = "Validate recovery envelopes for "+target, actions.StepID(id), actions.Context("always() && "+masked)
	for _, name := range objectPackLimitEnvNames {
		step.SetEnv(name, actions.Literal("${{ vars."+name+" }}"))
	}
	// Pin even an empty list: inherited GITHUB_ENV values must not authorize roots.
	if roots == nil {
		roots = []string{}
	}
	encoded, err := json.Marshal(roots)
	if err != nil {
		panic("BUG: cannot encode recovery roots: " + err.Error())
	}
	step.SetEnv("GH_AW_RECOVERY_ADDITIONAL_ROOTS", actions.Literal(encoded))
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
