package actions

// SourceForInspection retains source comments and graph edits while permitting
// typed script interpolation for analysis. Use Emit for executable workflows;
// its rejection of interpolated typed scripts remains unchanged.
func SourceForInspection(input *Workflow) (string, error) {
	value, err := lowerWorkflow(input, lowerStepForInspection)
	if err != nil {
		return "", err
	}
	return emitLowered(input, value)
}
