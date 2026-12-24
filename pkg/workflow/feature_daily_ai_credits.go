package workflow

import (
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
)

const (
	maxDailyAICreditsEnvVar           = "GH_AW_MAX_DAILY_AI_CREDITS"
	maxDailyAICBackendEnvVar          = "GH_AW_MAX_DAILY_AI_CREDITS_BACKEND"
	maxDailyAICreditsConfiguredIfExpr = "${{ env.GH_AW_MAX_DAILY_AI_CREDITS != '' }}"
)

func validateDailyAICredits(data *WorkflowData) error {
	if data == nil {
		return nil
	}
	hasRepoMemory := data.EffectiveTools().Memory.Repo != nil && len(data.EffectiveTools().Memory.Repo.Memories) > 0
	return data.DailyAICredits.Validate(hasRepoMemory)
}

func dailyAICLimitPtr(credits dailyaicredits.Resolved) *string {
	if !credits.HasLimit() {
		return nil
	}
	limit := strings.TrimSpace(credits.Limit)
	return &limit
}
