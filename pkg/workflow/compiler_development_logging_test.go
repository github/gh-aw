//go:build !integration

package workflow

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
)

func TestDryRunMutationLogging(t *testing.T) {
	if os.Getenv("GH_AW_TEST_DRY_RUN_LOGGING") == "1" {
		data := &WorkflowData{
			Triggers: TriggerSummary{
				YAML: "on: push\n",
				TriggerAccess: triggeraccess.Config{
					Roles: []string{"all"},
					Bots:  []string{"trusted-bot"},
				},
				ActivationFeedback: activationfeedback.Config{
					Reaction: activationfeedback.ReactionConfig{
						Type:             activationfeedback.ReactionEyes,
						RemoveOnComplete: true,
					},
					StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
					LockForAgent:  true,
				},
				Commands: commands.Config{
					Label: commands.LabelConfig{
						Names:       []string{"triage"},
						RemoveLabel: true,
					},
				},
			},
			Observability: observability.Resolved{
				State:     observability.StateConfigured,
				Endpoints: []observability.ResolvedEndpoint{{URL: "private-endpoint-canary"}},
			},
			DailyAICredits: dailyaicredits.Resolved{
				Limit:    "25",
				Explicit: true,
			},
			Tools: &Tools{
				GitHub:    &GitHubToolConfig{ReadOnly: false},
				WorkQueue: workQueueObserverSlice(),
				Memory: memory.Config{
					Cache: &memory.CacheConfig{Caches: []memory.CacheEntry{{ID: "test"}}},
					Drive: &memory.DriveConfig{Drives: []memory.DriveEntry{{ID: "test"}}},
				},
			},
			ModelPolicy: modelpolicy.Resolved{
				AdaptiveSetting: modelpolicy.AdaptiveSetting{Enabled: true, Explicit: true},
			},
			Env: WorkflowEnv{
				YAML:    "env:\n  OTEL_SERVICE_NAME: private-env-canary\n  KEEP: unchanged\n",
				Sources: map[string]string{"OTEL_SERVICE_NAME": "private-source-canary"},
			},
			Labels:      []string{"private-config-canary"},
			Engine:      &EngineConfig{},
			SafeOutputs: &SafeOutputsConfig{NoOp: &NoOpConfig{}},
		}
		compiler := withTestJobs(NewFileCompiler(CompilerOptions{DryRun: true}))

		prepared, err := compiler.prepareDryRunWorkflowData(data)
		require.NoError(t, err)
		assert.True(t, data.Tools.WorkQueue.Enabled())
		assert.False(t, data.Tools.Memory.Cache.Caches[0].RestoreOnly)
		assert.False(t, data.Tools.Memory.Drive.Drives[0].RestoreOnly)
		repeated, err := compiler.prepareDryRunWorkflowData(prepared)
		require.NoError(t, err)
		assert.Equal(t, prepared, repeated)
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "push_custom", If: "true"}))
		disableDryRunPushJobs(compiler.settings.dryRunEffects().DisablePushJobs, compiler.jobManager)
		disableDryRunPushJobs(compiler.settings.dryRunEffects().DisablePushJobs, compiler.jobManager)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDryRunMutationLogging$")
	command.Env = append(os.Environ(), "DEBUG=workflow:compiler_development", "DEBUG_COLORS=0", "GH_AW_TEST_DRY_RUN_LOGGING=1")
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	assert.NotContains(t, string(output), "Slices.")
	for _, path := range []string{
		"Triggers.TriggerAccess.Roles", "Triggers.TriggerAccess.Bots", "Triggers.ActivationFeedback.Reaction.Type", "Triggers.ActivationFeedback.Reaction.RemoveOnComplete",
		"Triggers.ActivationFeedback.StatusComment.Mode", "Triggers.ActivationFeedback.LockForAgent", "Triggers.Commands.Label.RemoveLabel",
		"ModelPolicy.AdaptiveSetting.Enabled", "Observability.Endpoints", "Observability.State",
		"DailyAICredits.Limit", "DailyAICredits.Disabled", "Budgets.MaxAICredits.Numeric", "Tools.GitHub.ReadOnly", "Tools.WorkQueue.Config.Enabled",
		"SafeOutputs.Staged", "SafeOutputs.NoOp.ReportAsIssue", "Env.Sources.OTEL_SERVICE_NAME",
		"Tools.Memory.Cache.Caches[0].RestoreOnly", "Tools.Memory.Drive.Drives[0].RestoreOnly",
		"OTEL_SERVICE_NAME", "Triggers.YAML", "push_custom",
	} {
		assert.Contains(t, string(output), path)
	}
	for _, secret := range []string{"private-endpoint-canary", "private-env-canary", "private-source-canary", "private-config-canary"} {
		assert.NotContains(t, string(output), secret)
	}
	for _, mutation := range []string{`Dry-run mutation: "Triggers.TriggerAccess.Roles"`, `removed env key "OTEL_SERVICE_NAME"`, `disable job "push_custom"`} {
		assert.Equal(t, 1, strings.Count(string(output), mutation), "repeated preparation must not duplicate mutation logs")
	}
}
