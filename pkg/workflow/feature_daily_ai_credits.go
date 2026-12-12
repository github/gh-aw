package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
)

const (
	maxDailyAICreditsEnvVar           = "GH_AW_MAX_DAILY_AI_CREDITS"
	maxDailyAICBackendEnvVar          = "GH_AW_MAX_DAILY_AI_CREDITS_BACKEND"
	maxDailyAICreditsConfiguredIfExpr = "${{ env.GH_AW_MAX_DAILY_AI_CREDITS != '' }}"
)

func (c *Compiler) resolveDailyAICredits(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	var mainSection any
	if frontmatter != nil {
		mainSection = frontmatter[dailyaicredits.FieldName]
	}
	mainCfg, err := dailyaicredits.Decode(mainSection)
	if err != nil {
		return err
	}
	importedCfgs, err := decodeImportedSections(importsResult, dailyaicredits.FieldName, dailyaicredits.Decode)
	if err != nil {
		return err
	}
	workflowData.Slices.DailyAICredits = dailyaicredits.Resolve(mainCfg, importedCfgs)
	return nil
}

func validateDailyAICredits(data *WorkflowData) error {
	if data == nil {
		return nil
	}
	hasRepoMemory := data.RepoMemoryConfig != nil && len(data.RepoMemoryConfig.Memories) > 0
	return data.Slices.DailyAICredits.Validate(hasRepoMemory)
}

// hasMaxDailyAICGuardrail reports whether compiler should emit the daily AI
// Credits guardrail wiring. The guardrail is enabled by default unless
// explicitly disabled in the main workflow or compiling in dry-run mode.
func hasMaxDailyAICGuardrail(data *WorkflowData) bool {
	if data == nil || data.DryRun {
		return false
	}
	return data.Slices.DailyAICredits.GuardrailEnabled()
}

// hasMaxDailyAICFrontmatterConfig reports whether a non-empty daily AI Credits
// threshold is resolved for activation job env propagation.
func hasMaxDailyAICFrontmatterConfig(data *WorkflowData) bool {
	return data != nil && data.Slices.DailyAICredits.HasLimit()
}

func dailyAICLimitPtr(data *WorkflowData) *string {
	if !hasMaxDailyAICFrontmatterConfig(data) {
		return nil
	}
	limit := strings.TrimSpace(data.Slices.DailyAICredits.Limit)
	return &limit
}

// applyDryRunDailyAICredits suppresses the daily guardrail in dry-run mode and
// applies any slice-derived per-run credit limit override to engine settings.
func applyDryRunDailyAICredits(result, original *WorkflowData) {
	delete(result.RawFrontmatter, dailyaicredits.FieldName)

	hasPerRun := original.EngineConfig != nil && original.EngineConfig.MaxAICredits > 0
	if !hasPerRun {
		if value, ok := original.RawFrontmatter["max-ai-credits"].(string); ok && isExpression(value) {
			hasPerRun = true
		}
	}
	perRunDisabled := original.EngineConfig != nil && original.EngineConfig.MaxAICredits < 0

	suppressed, override := original.Slices.DailyAICredits.DryRun(hasPerRun, perRunDisabled)
	result.Slices.DailyAICredits = suppressed
	if !override.Set {
		return
	}

	engine := EngineConfig{}
	if original.EngineConfig != nil {
		engine = *original.EngineConfig
	}
	engine.MaxAICredits = override.Numeric
	result.EngineConfig = &engine
	if result.RawFrontmatter == nil {
		result.RawFrontmatter = make(map[string]any)
	}
	result.RawFrontmatter["max-ai-credits"] = override.Raw
	value := TemplatableInt32(override.Raw)
	result.ParsedFrontmatter.MaxAICredits = &value
}
