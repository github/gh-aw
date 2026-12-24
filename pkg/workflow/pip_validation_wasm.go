//go:build js || wasm

package workflow

func validatePythonPackagesWithPip(sink diagnosticSink, verbose bool, packages []string, packageType string, pipCmd string) {
}

func validatePipPackages(sink diagnosticSink, verbose bool, workflowData *WorkflowData) error {
	return nil
}

func validateUvPackages(sink diagnosticSink, verbose bool, workflowData *WorkflowData) error {
	return nil
}

func validateUvPackagesWithPip(sink diagnosticSink, verbose bool, packages []string, pipCmd string) error {
	return nil
}
