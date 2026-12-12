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

// decodeTopLevelBudgetsCompat decodes top-level budget settings for direct
// callers of ExtractEngineConfig (which has no error return), delegating all
// parsing and max-turns/max-runs precedence to the budgets slice.
func decodeTopLevelBudgetsCompat(frontmatter map[string]any) budgets.Config {
	return budgets.Resolve(budgets.DecodeImport(budgetsSection(frontmatter)), nil, budgets.Options{})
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

// applyBudgetsToEngineConfig populates EngineConfig compatibility fields from
// the resolved budgets slice until the follow-up reader migration switches
// engine, AWF, and metadata readers directly to WorkflowData.Slices.Budgets.
func applyBudgetsToEngineConfig(engineConfig *EngineConfig, cfg budgets.Config) {
	if engineConfig == nil {
		return
	}
	engineConfig.MaxTurns = cfg.MaxTurns
	engineConfig.MaxRuns = cfg.MaxRuns
	engineConfig.MaxAICredits = cfg.MaxAICredits.Numeric
	engineConfig.MaxTurnCacheMisses = cfg.MaxTurnCacheMisses
	engineConfig.MaxToolDenials = cfg.MaxToolDenials
	engineConfig.MaxToolCalls = cfg.MaxToolCalls
}

// applyDryRunBudgets applies the slice-owned dry-run daily-limit conversion and
// keeps EngineConfig and RawFrontmatter compatibility copies populated until
// AWF and aw_info readers switch to WorkflowData.Slices.Budgets.
func applyDryRunBudgets(result, original *WorkflowData) {
	daily := budgets.DailyCreditFallback{
		Limit:    original.Slices.DailyAICredits.Limit,
		Explicit: original.Slices.DailyAICredits.Explicit,
	}
	updated, overridden := original.Slices.Budgets.DryRun(daily)
	result.Slices.Budgets = updated
	if !overridden {
		// Ensure an imported expression-form max-ai-credits is visible to the
		// legacy dry-run env reader until 02j reads Slices.Budgets directly.
		if updated.MaxAICredits.IsExpression() {
			if existing, ok := result.RawFrontmatter[budgets.FieldMaxAICredits].(string); !ok || existing != updated.MaxAICredits.Expression {
				if result.RawFrontmatter == nil {
					result.RawFrontmatter = make(map[string]any)
				}
				result.RawFrontmatter[budgets.FieldMaxAICredits] = updated.MaxAICredits.Expression
			}
		}
		return
	}

	engine := EngineConfig{}
	if original.EngineConfig != nil {
		engine = *original.EngineConfig
	}
	engine.MaxAICredits = updated.MaxAICredits.Numeric
	result.EngineConfig = &engine
	if result.RawFrontmatter == nil {
		result.RawFrontmatter = make(map[string]any)
	}
	result.RawFrontmatter[budgets.FieldMaxAICredits] = updated.MaxAICredits.Raw()
}
