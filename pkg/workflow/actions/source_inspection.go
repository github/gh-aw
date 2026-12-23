package actions

import "github.com/goccy/go-yaml"

// WorkflowForInspection is the analysis-only counterpart of Lower.
func WorkflowForInspection(input *Workflow) (yaml.MapSlice, error) {
	return lowerWorkflow(input, StepForInspection)
}

// SourceForInspection retains source comments and graph edits while permitting
// typed script interpolation for analysis. Use Emit for executable workflows;
// its rejection of interpolated typed scripts remains unchanged.
func SourceForInspection(input *Workflow) (string, error) {
	value, err := WorkflowForInspection(input)
	if err != nil {
		return "", err
	}
	return emitLowered(input, value)
}
