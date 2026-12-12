package workflow

import (
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/secretmasking"
)

func (c *Compiler) resolveSecretMasking(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var mainSection any
	if frontmatter != nil {
		mainSection = frontmatter["secret-masking"]
	}
	mainCfg, err := secretmasking.Decode(mainSection)
	if err != nil {
		return err
	}
	importedCfgs, err := decodeImportedSections(importsResult, "secret-masking", secretmasking.Decode)
	if err != nil {
		return err
	}
	if err := validateSecretMaskingStepPlacement(mainCfg, importedCfgs); err != nil {
		return err
	}
	resolved := secretmasking.Resolve(mainCfg, importedCfgs)
	workflowData.Slices.SecretMasking = resolved
	if len(resolved.Steps) > 0 {
		secretMaskingLog.Printf("Resolved secret-masking with %d total steps", len(resolved.Steps))
	}
	return nil
}

func validateSecretMaskingStepPlacement(mainCfg secretmasking.Config, importedCfgs []secretmasking.Config) error {
	if err := validateNoSandboxedRunStepMaps("secret-masking.steps", mainCfg.Steps); err != nil {
		return err
	}
	for _, imp := range importedCfgs {
		if err := validateNoSandboxedRunStepMaps("secret-masking.steps", imp.Steps); err != nil {
			return err
		}
	}
	return nil
}

func secretMaskingSteps(data *WorkflowData) []map[string]any {
	if data == nil {
		return nil
	}
	return data.Slices.SecretMasking.Steps
}

func hasSecretMaskingSteps(data *WorkflowData) bool {
	return len(secretMaskingSteps(data)) > 0
}
