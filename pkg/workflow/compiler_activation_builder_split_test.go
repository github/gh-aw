//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
)

func TestResolveActivationEngineID(t *testing.T) {
	t.Run("defaults when empty", func(t *testing.T) {
		assert.Equal(t, string(constants.DefaultEngine), resolveActivationEngineID(&WorkflowData{}))
	})

	t.Run("trims configured value", func(t *testing.T) {
		data := &WorkflowData{Engine: &EngineConfig{ID: "  copilot  "}}
		assert.Equal(t, "copilot", resolveActivationEngineID(data))
	})
}

func TestBuildDailyAICActivationJobEnv(t *testing.T) {
	data := &WorkflowData{
		DailyAICredits: dailyaicredits.Resolved{Limit: "25"},
	}
	env := buildDailyAICActivationJobEnv(data.DailyAICredits)
	require.NotNil(t, env)
	assert.Equal(t, `"25"`, env[maxDailyAICreditsEnvVar])

	data.DailyAICredits.Limit = "${{ vars.MAX_DAILY_AICREDITS }}"
	env = buildDailyAICActivationJobEnv(data.DailyAICredits)
	require.NotNil(t, env)
	assert.Equal(t, "${{ vars.MAX_DAILY_AICREDITS }}", env[maxDailyAICreditsEnvVar])
}

func TestBuildActivationTextOutputEnvLines(t *testing.T) {
	data := &WorkflowData{
		Triggers: TriggerSummary{TriggerAccess: triggeraccess.Config{Bots: []string{"dependabot[bot]", "copilot[bot]"}}},
	}
	step := activationTextStep("actions/github-script@v9", nil, data.Triggers.TriggerAccess.Bots, "api.github.com")
	text := renderedSharedStep(step)
	assert.Contains(t, text, "dependabot[bot],copilot[bot]")
	assert.Contains(t, text, "api.github.com")
}

func TestEnsureActivationCommentOutputs(t *testing.T) {
	ctx := &activationJobBuildContext{
		outputs: map[string]string{
			"comment_id": "existing",
		},
	}
	ensureActivationCommentOutputs(ctx)

	assert.Equal(t, "existing", ctx.outputs["comment_id"])
	assert.Equal(t, `""`, ctx.outputs["comment_repo"])
}
