package workflow

const (
	runPhaseAgent     = "agent"
	runPhaseDetection = "detection"
	runPhaseEvals     = "evals"
)

func workflowRunPhase(run *EngineRun) string {
	if run == nil || run.phase == "" {
		return runPhaseAgent
	}
	return run.phase
}
