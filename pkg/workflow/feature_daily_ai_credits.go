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
	resolved, err := resolveImportedSectionValue(
		frontmatter,
		importsResult,
		dailyaicredits.FieldName,
		dailyaicredits.Decode,
		dailyaicredits.Resolve,
	)
	if err != nil {
		return err
	}
	workflowData.Slices.DailyAICredits = resolved
	return nil
}

func validateDailyAICredits(data *WorkflowData) error {
	if data == nil {
		return nil
	}
	hasRepoMemory := data.Slices.Memory.Repo != nil && len(data.Slices.Memory.Repo.Memories) > 0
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

// applyDryRunDailyAICredits suppresses the daily guardrail in dry-run mode.
// Per-run credit-limit fallback conversion is owned by the budgets slice.
func applyDryRunDailyAICredits(result, original *WorkflowData) {
	delete(result.RawFrontmatter, dailyaicredits.FieldName)
	result.Slices.DailyAICredits = original.Slices.DailyAICredits.DryRun()
}
