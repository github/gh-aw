package workflow

import (
	"errors"
	"fmt"
	"os"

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

func (c *Compiler) resolveModelPolicy(
	mainCfg modelpolicy.Config,
	importsResult *parser.ImportsResult,
) (modelpolicy.Resolved, error) {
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

	repoAdaptive := false
	if repoConfig, err := c.loadRepoConfig(); err == nil && repoConfig != nil {
		repoAdaptive = repoConfig.AdaptiveRouting
	}

	resolved, err := modelpolicy.Resolve(mainCfg, imported, modelpolicy.ResolveOptions{
		BuiltinAliases:      getBuiltinOnlyAliasMap(),
		RepoAdaptiveRouting: repoAdaptive,
	})
	if err != nil {
		return modelpolicy.Resolved{}, wrapModelPolicyError(err)
	}
	return resolved, nil
}

func wrapModelPolicyError(err error) error {
	var validationErr *modelpolicy.ValidationError
	if errors.As(err, &validationErr) {
		return NewValidationError(validationErr.Field, validationErr.Value, validationErr.Reason, validationErr.Suggestion)
	}
	return err
}

// Keep the legacy WorkflowData model policy, pricing, and routing fields
// populated until 02h switches downstream readers onto workflowData.Slices.ModelPolicy.
func syncModelPolicyCompatFields(workflowData *WorkflowData, resolved modelpolicy.Resolved) {
	workflowData.ModelMappings = resolved.Aliases
	if len(resolved.Costs) > 0 {
		workflowData.ModelCostOverrides = resolved.Costs
		workflowData.ModelCosts = resolved.Costs
	}
	if len(resolved.Allowed) > 0 {
		workflowData.ModelPolicyAllowed = resolved.Allowed
	}
	if len(resolved.Blocked) > 0 {
		workflowData.ModelPolicyBlocked = resolved.Blocked
	}
	if resolved.DefaultPricing != nil {
		workflowData.DefaultAiCreditsPricing = resolved.DefaultPricing
	}
}

func (c *Compiler) emitModelPolicyWarnings(warnings []string) {
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(w))
		c.IncrementWarningCount()
	}
}

func applyDryRunModelPolicy(result *WorkflowData) {
	result.Slices.ModelPolicy = result.Slices.ModelPolicy.DryRun()
	result.AdaptiveRouting = result.Slices.ModelPolicy.AdaptiveRouting
}
