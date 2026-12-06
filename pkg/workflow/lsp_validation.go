package workflow

import "fmt"

func (c *Compiler) validateLSPSupport(workflowData *WorkflowData) error {
	if workflowData == nil {
		return nil
	}
	if err := validateLSPMCPWorkflow(workflowData); err != nil {
		return err
	}
	if _, usesTypeScript := workflowData.LSPAnalysisServers["typescript"]; usesTypeScript && typescriptLSPPinsErr != nil {
		return fmt.Errorf("load bundled TypeScript LSP pins: %w", typescriptLSPPinsErr)
	}
	return nil
}
