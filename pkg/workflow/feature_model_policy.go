package workflow

import (
	"errors"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
)

func modelPolicySection(frontmatter map[string]any) modelpolicy.Section {
	if frontmatter == nil {
		return modelpolicy.Section{}
	}
	modelsVal, hasModels := frontmatter[modelpolicy.ModelsFieldName]
	routingVal, hasRouting := frontmatter[modelpolicy.ModelRoutingFieldName]
	modelVal, hasModel := frontmatter[modelpolicy.ModelFieldName]
	return modelpolicy.Section{
		Models:          modelsVal,
		HasModels:       hasModels,
		ModelRouting:    routingVal,
		HasModelRouting: hasRouting,
		Model:           modelVal,
		HasModel:        hasModel,
	}
}

func resolveModelPolicy(
	mainCfg modelpolicy.Config,
	importsResult *parser.ImportsResult,
) (modelpolicy.Resolved, modelpolicy.Diagnostics, error) {
	var imported []modelpolicy.ImportEntry
	if importsResult != nil && len(importsResult.Frontmatters) > 0 {
		imported = make([]modelpolicy.ImportEntry, 0, len(importsResult.Frontmatters))
		for _, imp := range importsResult.Frontmatters {
			imported = append(imported, modelpolicy.ImportEntry{
				Path:   imp.Path,
				Config: modelpolicy.DecodeImport(modelPolicySection(imp.Frontmatter), imp.Path),
			})
		}
	}

	resolved, diagnostics, err := modelpolicy.Resolve(mainCfg, imported, modelpolicy.ResolveOptions{
		BuiltinAliases: getBuiltinOnlyAliasMap(),
	})
	if err != nil {
		return modelpolicy.Resolved{}, modelpolicy.Diagnostics{}, wrapModelPolicyError(err)
	}
	return resolved, diagnostics, nil
}

func wrapModelPolicyError(err error) error {
	var validationErr *modelpolicy.ValidationError
	if errors.As(err, &validationErr) {
		return NewValidationError(validationErr.Field, validationErr.Value, validationErr.Reason, validationErr.Suggestion)
	}
	return err
}

func emitModelPolicyWarnings(report *diagnostics.Reporter, warnings []string) {
	for _, w := range warnings {
		report.Warning(console.FormatWarningMessage(w))
	}
}
