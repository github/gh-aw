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
	mainCfg, err := decodeSecretMaskingWithPlacement(mainSection)
	if err != nil {
		return err
	}
	importedCfgs, err := decodeImportedSections(importsResult, "secret-masking", decodeSecretMaskingWithPlacement)
	if err != nil {
		return err
	}
	resolved := secretmasking.Resolve(mainCfg, importedCfgs)
	workflowData.Slices.SecretMasking = resolved
	if len(resolved.Steps) > 0 {
		secretMaskingLog.Printf("Resolved secret-masking with %d total steps", len(resolved.Steps))
	}
	return nil
}

func decodeSecretMaskingWithPlacement(section any) (secretmasking.Config, error) {
	cfg, err := secretmasking.Decode(section)
	if err != nil {
		return secretmasking.Config{}, err
	}
	if err := validateNoSandboxedRunStepMaps("secret-masking.steps", cfg.Steps); err != nil {
		return secretmasking.Config{}, err
	}
	return cfg, nil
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
