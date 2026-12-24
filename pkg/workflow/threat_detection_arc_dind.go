package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

const threatDetectionRWMount = constants.ThreatDetectionDir + ":" + constants.ThreatDetectionDir + ":rw"

func buildPublishDetectionCandidateStep(outputs *SafeOutputsConfig) actions.RunStep {
	step := actions.RunStep{Run: `"${GH_AW_NODE:-node}" "${RUNNER_TEMP}/gh-aw/actions/publish_threat_detection.cjs" "` + detectorCandidateDir + `/report.json" ` + constants.ThreatDetectionInputDir + ` ` + constants.ThreatDetectionResultPath + "\n"}
	step.Name = "Validate and publish detector candidate"
	step.ID = "detection_collect"
	step.If = actions.Context("always() && steps.detection_staging_reset.outcome == 'success' && steps.detection_agentic_execution.outcome == 'success'")
	step.ContinueOnError = actions.Boolean(true)
	step.SetEnv("HAS_PATCH", actions.Literal("${{ needs.agent.outputs.has_patch }}"))
	setArtifactDetectionEnv(&step, outputs)
	return step
}

// The external detector adds this mount to its synthetic workflow data. Keep
// its ARC mount out of shellJoinArgs: RUNNER_TEMP must expand on the runner,
// rather than becoming a literal directory name in a single-quoted argument.
func usesArcDindDetectionMount(data *EngineRun) bool {
	if !isArcDindTopology(data) || workflowRunPhase(data) != runPhaseDetection {
		return false
	}
	agent := getAgentConfig(data)
	return agent != nil && slices.Contains(agent.Mounts, threatDetectionRWMount)
}

func buildResetDetectionResultsStep(arcDind, hasSetup bool) actions.RunStep {
	step := actions.RunStep{Run: "rm -rf /tmp/gh-aw/threat-detection /tmp/gh-aw/threat-detection-inputs\n"}
	step.Comment = "--- Threat Detection ---"
	step.Name = "Reset threat detection staging"
	step.ID = "detection_staging_reset"
	step.If = actions.Context(detectionSetupCondition(arcDind && hasSetup))
	if arcDind {
		step.Run += "bash \"${RUNNER_TEMP}/gh-aw/actions/stage_threat_detection_arc_dind.sh\" reset\n"
	}
	return step
}

func buildCollectArcDindDetectionResultsStep() actions.RunStep {
	step := actions.RunStep{Run: "bash \"${RUNNER_TEMP}/gh-aw/actions/stage_threat_detection_arc_dind.sh\" collect\n"}
	step.Name = "Collect ARC/DinD threat detection results"
	step.ID = "detection_collect"
	step.If = actions.Context("always() && steps.detection_staging_reset.outcome == 'success' && (steps.detection_agentic_execution.outcome == 'success' || steps.detection_agentic_execution.outcome == 'failure')")
	step.ContinueOnError = actions.Boolean(true)
	return step
}
