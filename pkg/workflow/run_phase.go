package workflow

const (
	runPhaseAgent     = "agent"
	runPhaseDetection = "detection"
	runPhaseEvals     = "evals"
)

func workflowRunPhase(run *EngineRun) string {
	if run == nil || run.Phase() == "" {
		return runPhaseAgent
	}
	return run.Phase()
}
