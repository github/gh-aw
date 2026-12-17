//go:build js || wasm

package workflow

func (c *Compiler) validatePythonPackagesWithPip(packages []string, packageType string, pipCmd string) {
}

func (c *compilerInputs) validatePipPackages(workflowData *WorkflowData) error {
	return nil
}

func (c *compilerInputs) validateUvPackages(workflowData *WorkflowData) error {
	return nil
}

func (c *Compiler) validateUvPackagesWithPip(packages []string, pipCmd string) error {
	return nil
}
