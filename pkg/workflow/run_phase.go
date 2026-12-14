package workflow

import "github.com/github/gh-aw/pkg/logger"

var runPhaseLog = logger.New("workflow:run_phase")

const (
	runPhaseAgent     = "agent"
	runPhaseDetection = "detection"
	runPhaseEvals     = "evals"
)

func workflowRunPhase(workflowData *WorkflowData) string {
	if workflowData == nil {
		return runPhaseAgent
	}
	if workflowData.IsEvalsRun {
		runPhaseLog.Print("Run phase resolved to evals")
		return runPhaseEvals
	}
	if workflowData.IsDetectionRun {
		runPhaseLog.Print("Run phase resolved to detection")
		return runPhaseDetection
	}
	return runPhaseAgent
}
