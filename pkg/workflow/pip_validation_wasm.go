//go:build js || wasm

package workflow

func (c *compilerInputs) validatePythonPackagesWithPip(packages []string, packageType string, pipCmd string) {
}

func (c *compilerInputs) validatePipPackages(workflowData *WorkflowData) error {
	return nil
}

func (c *compilerInputs) validateUvPackages(workflowData *WorkflowData) error {
	return nil
}

func (c *compilerInputs) validateUvPackagesWithPip(packages []string, pipCmd string) error {
	return nil
}
