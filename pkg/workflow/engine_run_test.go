package workflow

func testRun(phase string, data *WorkflowData) *EngineRun {
	run := NewMainEngineRun(data)
	run.phase = phase
	return run
}

func testRunPhase(detection, evals bool) string {
	if detection {
		return runPhaseDetection
	}
	if evals {
		return runPhaseEvals
	}
	return runPhaseAgent
}
