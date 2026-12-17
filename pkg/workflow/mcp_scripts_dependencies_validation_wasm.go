//go:build js || wasm

package workflow

func (c *compilerInputs) validateMCPScriptDependencies(workflowData *WorkflowData) error {
	return nil
}
