//go:build !integration

package workflow

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/github/gh-aw/pkg/workflow/feature/activationfeedback"
	"github.com/github/gh-aw/pkg/workflow/feature/commands"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/github/gh-aw/pkg/workflow/feature/modelpolicy"
	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/github/gh-aw/pkg/workflow/feature/triggeraccess"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDryRunMutationLogging(t *testing.T) {
	if os.Getenv("GH_AW_TEST_DRY_RUN_LOGGING") == "1" {
		data := &WorkflowData{
			On:                      "on: push\n",
			LabelCommandRemoveLabel: true,
			AdaptiveRouting:         true,
			Slices: FeatureSlices{
				TriggerAccess: triggeraccess.Config{
					Roles: []string{"all"},
					Bots:  []string{"trusted-bot"},
				},
				Observability: observability.Resolved{
					State:     observability.StateConfigured,
					Endpoints: []observability.ResolvedEndpoint{{URL: "private-endpoint-canary"}},
				},
				ActivationFeedback: activationfeedback.Config{
					Reaction: activationfeedback.ReactionConfig{
						Type:             activationfeedback.ReactionEyes,
						RemoveOnComplete: true,
					},
					StatusComment: activationfeedback.StatusCommentConfig{Mode: activationfeedback.StatusCommentEnabled},
					LockForAgent:  true,
				},
				DailyAICredits: dailyaicredits.Resolved{
					Limit:    "25",
					Explicit: true,
				},
				Commands: commands.Config{
					Label: commands.LabelConfig{
						Names:       []string{"triage"},
						RemoveLabel: true,
					},
				},
				WorkQueue: workQueueObserverSlice(),
				Memory: memory.Config{
					Cache: &memory.CacheConfig{Caches: []memory.CacheEntry{{ID: "test"}}},
					Drive: &memory.DriveConfig{Drives: []memory.DriveEntry{{ID: "test"}}},
				},
				ModelPolicy: modelpolicy.Resolved{
					AdaptiveRouting: true,
				},
			},
			Env:               "env:\n  OTEL_SERVICE_NAME: private-env-canary\n  KEEP: unchanged\n",
			EnvSources:        map[string]string{"OTEL_SERVICE_NAME": "private-source-canary"},
			ParsedFrontmatter: &FrontmatterConfig{},
			RawFrontmatter: map[string]any{
				"observability":        map[string]any{"endpoint": "private-config-canary"},
				"max-daily-ai-credits": 25,
			},
			EngineConfig:      &EngineConfig{},
			Tools:             map[string]any{"github": true},
			SafeOutputs:       &SafeOutputsConfig{NoOp: &NoOpConfig{}},
			CacheMemoryConfig: &CacheMemoryConfig{Caches: []CacheMemoryEntry{{ID: "test"}}},
			DriveMemoryConfig: &DriveMemoryConfig{Drives: []DriveMemoryEntry{{ID: "test"}}},
		}
		compiler := NewCompiler()
		compiler.SetDryRun(true)
		prepared, err := compiler.prepareDryRunWorkflowData(data)
		require.NoError(t, err)
		repeated, err := compiler.prepareDryRunWorkflowData(prepared)
		require.NoError(t, err)
		assert.Equal(t, prepared, repeated)
		require.NoError(t, compiler.jobManager.AddJob(&Job{Name: "push_custom", If: "true"}))
		compiler.disableDryRunPushJobs()
		compiler.disableDryRunPushJobs()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDryRunMutationLogging$")
	command.Env = append(os.Environ(), "DEBUG=workflow:compiler_development", "DEBUG_COLORS=0", "GH_AW_TEST_DRY_RUN_LOGGING=1")
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	for _, path := range []string{
		"DryRun", "Slices.TriggerAccess.Roles", "Slices.TriggerAccess.Bots", "Slices.ActivationFeedback.Reaction.Type", "Slices.ActivationFeedback.Reaction.RemoveOnComplete",
		"Slices.ActivationFeedback.StatusComment.Mode", "Slices.ActivationFeedback.LockForAgent", "Slices.Commands.Label.RemoveLabel", "LabelCommandRemoveLabel",
		"Slices.ModelPolicy.AdaptiveRouting", "AdaptiveRouting", "Slices.Observability.Endpoints", "Slices.Observability.Suppressed", "RawFrontmatter.max-daily-ai-credits",
		"Slices.DailyAICredits.Limit", "Slices.DailyAICredits.Disabled", "EngineConfig.MaxAICredits", "Tools.github", "Slices.WorkQueue.DryRunSuppressed",
		"SafeOutputs.Staged", "SafeOutputs.NoOp.ReportAsIssue", "EnvSources.OTEL_SERVICE_NAME",
		"Slices.Memory.Cache.Caches[0].RestoreOnly", "Slices.Memory.Drive.Drives[0].RestoreOnly",
		"CacheMemoryConfig.Caches[0].RestoreOnly", "DriveMemoryConfig.Drives[0].RestoreOnly",
		"OTEL_SERVICE_NAME", "RawFrontmatter.on", "push_custom",
	} {
		assert.Contains(t, string(output), path)
	}
	for _, secret := range []string{"private-endpoint-canary", "private-env-canary", "private-source-canary", "private-config-canary"} {
		assert.NotContains(t, string(output), secret)
	}
	for _, mutation := range []string{`Dry-run mutation: "Slices.TriggerAccess.Roles"`, `removed env key "OTEL_SERVICE_NAME"`, `disable job "push_custom"`} {
		assert.Equal(t, 1, strings.Count(string(output), mutation), "repeated preparation must not duplicate mutation logs")
	}
}
