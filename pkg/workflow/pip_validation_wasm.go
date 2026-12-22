//go:build js || wasm

package workflow

func (c *compilation) validatePythonPackagesWithPip(packages []string, packageType string, pipCmd string) {
}

func (c *compilation) validatePipPackages(workflowData *WorkflowData) error {
	return nil
}

func (c *compilation) validateUvPackages(workflowData *WorkflowData) error {
	return nil
}

func (c *compilation) validateUvPackagesWithPip(packages []string, pipCmd string) error {
	return nil
}
