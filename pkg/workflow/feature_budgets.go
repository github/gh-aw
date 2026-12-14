package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/budgets"
)

func budgetsSection(frontmatter map[string]any) budgets.Section {
	if frontmatter == nil {
		return budgets.Section{}
	}
	return budgets.Section{
		MaxTurns:           frontmatter[budgets.FieldMaxTurns],
		MaxRuns:            frontmatter[budgets.FieldMaxRuns],
		MaxAICredits:       frontmatter[budgets.FieldMaxAICredits],
		MaxTurnCacheMisses: frontmatter[budgets.FieldMaxTurnCacheMisses],
		MaxToolDenials:     frontmatter[budgets.FieldMaxToolDenials],
		MaxToolCalls:       frontmatter[budgets.FieldMaxToolCalls],
	}
}

func decodeMainBudgets(frontmatter map[string]any) (budgets.Config, error) {
	cfg, err := budgets.Decode(budgetsSection(frontmatter))
	if err != nil {
		var decodeErr *budgets.DecodeError
		if errors.As(err, &decodeErr) {
			return budgets.Config{}, &frontmatterConfigError{
				field: decodeErr.Field,
				cause: err,
			}
		}
		return budgets.Config{}, err
	}
	return cfg, nil
}

func (c *Compiler) resolveBudgets(
	mainBudgets budgets.Config,
	importsResult *parser.ImportsResult,
	engineMaxTurns string,
) budgets.Config {
	var importedCfgs []budgets.Config
	if importsResult != nil {
		for _, imp := range importsResult.Frontmatters {
			importedCfgs = append(importedCfgs, budgets.DecodeImport(budgetsSection(imp.Frontmatter)))
		}
	}
	return budgets.Resolve(mainBudgets, importedCfgs, budgets.Options{
		EngineMaxTurns: engineMaxTurns,
	})
}

// applyDryRunBudgets applies the slice-owned dry-run daily-limit conversion.
func applyDryRunBudgets(result, original *WorkflowData) {
	daily := budgets.DailyCreditFallback{
		Limit:    original.Slices.DailyAICredits.Limit,
		Explicit: original.Slices.DailyAICredits.Explicit,
	}
	result.Slices.Budgets, _ = original.Slices.Budgets.DryRun(daily)
}
