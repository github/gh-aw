//go:build !integration

package workqueue

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeFromTools(t *testing.T) {
	t.Run("nil or absent returns zero config", func(t *testing.T) {
		cfg, err := DecodeFromTools(nil)
		require.NoError(t, err)
		assert.False(t, cfg.Enabled)

		cfg, err = DecodeFromTools(map[string]any{"github": true})
		require.NoError(t, err)
		assert.False(t, cfg.Enabled)
	})

	t.Run("explicit null or true enables observer", func(t *testing.T) {
		for _, raw := range []any{nil, true} {
			cfg, err := DecodeFromTools(map[string]any{ToolName: raw})
			require.NoError(t, err)
			assert.True(t, cfg.Enabled)
			assert.False(t, cfg.Worker)
			assert.False(t, cfg.RequiresAssignment())
			assert.Equal(t, DefaultSchedulePool, cfg.EffectiveSchedulePool())
		}
	})

	t.Run("false is rejected", func(t *testing.T) {
		_, err := DecodeFromTools(map[string]any{ToolName: false})
		require.EqualError(t, err, "tools.work-queue: scheduling cannot be disabled; remove the tool to use an ordinary workflow")
	})

	t.Run("unsupported type is rejected", func(t *testing.T) {
		_, err := Decode("invalid")
		require.ErrorContains(t, err, "tools.work-queue must be true, null, or an object")
	})

	t.Run("object fields decode cleanly", func(t *testing.T) {
		cfg, err := Decode(map[string]any{
			"worker":             true,
			"require-assignment": true,
			"schedule-pool":      "reports",
			"backoff-size":       2,
			"backoff-step":       float64(1),
			"issues":             map[string]any{"label": "cookie", "title_prefix": "[Q]", "orphaned_after_days": 7},
			"memory":             map[string]any{"path": "state.json"},
		})
		require.NoError(t, err)
		assert.True(t, cfg.Enabled)
		assert.True(t, cfg.Worker)
		assert.True(t, cfg.RequiresAssignment())
		assert.Equal(t, "reports", cfg.EffectiveSchedulePool())
		assert.True(t, cfg.SchedulePoolDeclared)
		assert.Equal(t, 2, cfg.BackoffSize)
		assert.True(t, cfg.HasBackoffSize)
		assert.Equal(t, 1, cfg.BackoffStep)
		assert.True(t, cfg.HasBackoffStep)
		assert.True(t, cfg.WorkflowIssuesDeclared)
		require.Equal(t, &IssuesConfig{Label: "cookie", TitlePrefix: "[Q]", OrphanedAfterDays: 7}, cfg.Issues)
		assert.True(t, cfg.HasMemory)
		assert.NotNil(t, cfg.RawMemory)
	})

	t.Run("allow-submit requires a boolean", func(t *testing.T) {
		_, err := Decode(map[string]any{"allow-submit": "false"})
		require.EqualError(t, err, "tools.work-queue.allow-submit: requires a boolean and worker: true")
	})

	t.Run("backoff decode errors", func(t *testing.T) {
		tests := []struct {
			name string
			raw  map[string]any
			want string
		}{
			{"size zero", map[string]any{"backoff-size": 0}, "tools.work-queue.backoff-size: must be an integer in 1..4096"},
			{"size too large", map[string]any{"backoff-size": 4097}, "tools.work-queue.backoff-size: must be an integer in 1..4096"},
			{"size fractional", map[string]any{"backoff-size": 1.5}, "tools.work-queue.backoff-size: must be an integer in 1..4096"},
			{"step zero", map[string]any{"backoff-size": 1, "backoff-step": 0}, "tools.work-queue.backoff-step: must be an integer in 1..4096"},
			{"step too large", map[string]any{"backoff-size": 1, "backoff-step": 4097}, "tools.work-queue.backoff-step: must be an integer in 1..4096"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Decode(tc.raw)
				require.EqualError(t, err, tc.want)
			})
		}

		// Cross-field requirement (backoff-step without backoff-size) is deferred to Resolve.
		cfg, err := Decode(map[string]any{"worker": true, "backoff-step": 1})
		require.NoError(t, err)
		assert.True(t, cfg.HasBackoffStep)
		assert.False(t, cfg.HasBackoffSize)
		assert.Equal(t, 1, cfg.BackoffStep)
	})

	t.Run("InspectToolsDeclaration checks local declaration without cross-field errors", func(t *testing.T) {
		enabled, worker := InspectToolsDeclaration(nil)
		assert.False(t, enabled)
		assert.False(t, worker)

		enabled, worker = InspectToolsDeclaration(map[string]any{ToolName: false})
		assert.False(t, enabled)
		assert.False(t, worker)

		enabled, worker = InspectToolsDeclaration(map[string]any{ToolName: true})
		assert.True(t, enabled)
		assert.False(t, worker)

		enabled, worker = InspectToolsDeclaration(map[string]any{ToolName: map[string]any{"worker": true, "backoff-step": 1}})
		assert.True(t, enabled)
		assert.True(t, worker)
	})
}

func TestDecodeIssues(t *testing.T) {
	tests := []struct {
		name  string
		raw   any
		want  *IssuesConfig
		error string
	}{
		{"true", true, &IssuesConfig{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30}, ""},
		{"false", false, nil, ""},
		{"empty object", map[string]any{}, &IssuesConfig{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30}, ""},
		{"custom fields", map[string]any{"label": "cookie", "title_prefix": "[cookie]", "orphaned_after_days": float64(7)}, &IssuesConfig{Label: "cookie", TitlePrefix: "[cookie]", OrphanedAfterDays: 7}, ""},
		{"max label length", map[string]any{"label": strings.Repeat("x", 33)}, &IssuesConfig{Label: strings.Repeat("x", 33), TitlePrefix: "[WQ]", OrphanedAfterDays: 30}, ""},
		{"nil", nil, nil, "tools.work-queue.issues must be true, false, or an object"},
		{"blank label", map[string]any{"label": " "}, nil, "tools.work-queue.issues.label must be a nonblank literal of at most 33 bytes"},
		{"long label", map[string]any{"label": strings.Repeat("x", 34)}, nil, "tools.work-queue.issues.label must be a nonblank literal of at most 33 bytes"},
		{"label expression", map[string]any{"label": "${{ inputs.label }}"}, nil, "tools.work-queue.issues.label must be a nonblank literal of at most 33 bytes"},
		{"title too long", map[string]any{"title_prefix": strings.Repeat("x", 81)}, nil, "tools.work-queue.issues.title_prefix must be a nonblank literal of at most 80 bytes"},
		{"title control char", map[string]any{"title_prefix": "queue\n"}, nil, "tools.work-queue.issues.title_prefix must be a nonblank literal of at most 80 bytes"},
		{"title c1 control", map[string]any{"title_prefix": "queue\u0085"}, nil, "tools.work-queue.issues.title_prefix must be a nonblank literal of at most 80 bytes"},
		{"orphaned too low", map[string]any{"orphaned_after_days": 0}, nil, "tools.work-queue.issues.orphaned_after_days must be an integer between 1 and 3650"},
		{"orphaned too high", map[string]any{"orphaned_after_days": 3651}, nil, "tools.work-queue.issues.orphaned_after_days must be an integer between 1 and 3650"},
		{"unsupported field", map[string]any{"storage": "issues"}, nil, `tools.work-queue.issues: unsupported field "storage"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeIssues(tc.raw)
			if tc.error != "" {
				require.ErrorContains(t, err, tc.error)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestResolveRolesAndPolicy(t *testing.T) {
	t.Run("ordinary workflow stays disabled", func(t *testing.T) {
		res, err := Resolve(Config{}, ResolveOptions{})
		require.NoError(t, err)
		assert.False(t, res.Enabled())
		assert.False(t, res.HasPolicy())
		assert.False(t, res.IsWorker())
	})

	t.Run("observer allows custom run-name and status-comment", func(t *testing.T) {
		res, err := Resolve(Config{Enabled: true}, ResolveOptions{
			ParseFacts:           ParseFacts{HasRunName: true},
			StatusCommentEnabled: true,
		})
		require.NoError(t, err)
		assert.True(t, res.Enabled())
		assert.True(t, res.HasPolicy())
		assert.Equal(t, RoleObserver, res.RuntimeRole(false))
		assert.False(t, res.IsParticipant(false))
		assert.False(t, res.IsWorker())
	})

	t.Run("dispatcher role and status-comment conflict", func(t *testing.T) {
		res, err := Resolve(Config{Enabled: true}, ResolveOptions{HasDispatchTargets: true})
		require.NoError(t, err)
		assert.Equal(t, RoleDispatcher, res.RuntimeRole(true))
		assert.True(t, res.IsParticipant(true))
		assert.False(t, res.IsWorker())

		_, err = Resolve(Config{Enabled: true}, ResolveOptions{
			HasDispatchTargets:   true,
			StatusCommentEnabled: true,
		})
		require.ErrorContains(t, err, "work-queue: status-comment writes are unscoped")
	})

	t.Run("worker validates reserved run-name and requires workflow_dispatch when on is present", func(t *testing.T) {
		res, err := Resolve(Config{Enabled: true, Worker: true}, ResolveOptions{})
		require.NoError(t, err)
		assert.Equal(t, RoleWorker, res.RuntimeRole(false))
		assert.True(t, res.IsWorker())
		assert.True(t, res.RequiresAssignment())
		assert.True(t, res.IsParticipant(false))

		_, err = Resolve(Config{Enabled: true, Worker: true}, ResolveOptions{
			ParseFacts: ParseFacts{HasRunName: true},
		})
		require.ErrorContains(t, err, "worker run-name is reserved")

		_, err = Resolve(Config{Enabled: true, Worker: true}, ResolveOptions{
			ParseFacts: ParseFacts{HasOnWithoutDispatch: true},
		})
		require.ErrorContains(t, err, "workers require workflow_dispatch")
	})

	t.Run("worker cannot disable require-assignment", func(t *testing.T) {
		_, err := Resolve(Config{
			Enabled:                        true,
			Worker:                         true,
			RequireAssignmentExplicitFalse: true,
		}, ResolveOptions{})
		require.EqualError(t, err, "tools.work-queue.require-assignment: queue workers cannot disable assignment validation")
	})

	t.Run("claim adapters require declared worker and propagate parse error", func(t *testing.T) {
		parseErr := errors.New("bad claim-adapters")
		_, err := Resolve(Config{}, ResolveOptions{ClaimAdaptersParseError: parseErr})
		require.ErrorIs(t, err, parseErr)

		_, err = Resolve(Config{}, ResolveOptions{HasClaimAdapters: true})
		require.ErrorContains(t, err, "safe-outputs.claim-adapters require a declared work-queue worker")

		_, err = Resolve(Config{Enabled: true}, ResolveOptions{HasClaimAdapters: true, HasDispatchTargets: true})
		require.ErrorContains(t, err, "safe-outputs.claim-adapters require a declared work-queue worker")

		_, err = Resolve(Config{Enabled: true, Worker: true}, ResolveOptions{HasClaimAdapters: true})
		require.NoError(t, err)
	})

	t.Run("schedule-pool and scheduled worker if validation", func(t *testing.T) {
		_, err := Resolve(Config{
			Enabled:              true,
			Worker:               true,
			SchedulePool:         "reports",
			SchedulePoolDeclared: true,
			SchedulePoolSet:      true,
		}, ResolveOptions{HasScheduleTrigger: false})
		require.EqualError(t, err, "tools.work-queue.schedule-pool: requires worker: true and on.schedule")

		res, err := Resolve(Config{
			Enabled:              true,
			Worker:               true,
			SchedulePool:         "reports",
			SchedulePoolDeclared: true,
			SchedulePoolSet:      true,
		}, ResolveOptions{HasScheduleTrigger: true})
		require.NoError(t, err)
		assert.Equal(t, "reports", res.EffectiveSchedulePool())

		for _, cond := range []string{"github.event_name == 'schedule'", "github.event.schedule == '0 * * * *'"} {
			_, err = Resolve(Config{Enabled: true, Worker: true}, ResolveOptions{
				HasScheduleTrigger: true,
				ParseFacts:         ParseFacts{IfCondition: cond},
			})
			require.ErrorContains(t, err, "scheduled work-queue workers run their queued Work as workflow_dispatch")
		}

		// Same condition on a non-scheduled worker is allowed.
		_, err = Resolve(Config{Enabled: true, Worker: true}, ResolveOptions{
			HasScheduleTrigger: false,
			ParseFacts:         ParseFacts{IfCondition: "github.event_name == 'workflow_dispatch'"},
		})
		require.NoError(t, err)
	})
}

func TestResolveBackoff(t *testing.T) {
	ladder := func() ([]string, error) {
		return []string{"1 2 */2 * *", "1 2 */4 * *"}, nil
	}

	t.Run("scheduled worker with size and step", func(t *testing.T) {
		res, err := Resolve(Config{
			Enabled:        true,
			Worker:         true,
			BackoffSize:    2,
			HasBackoffSize: true,
			BackoffStep:    1,
			HasBackoffStep: true,
		}, ResolveOptions{
			HasScheduleTrigger:    true,
			ScheduleSourceCount:   1,
			HasFuzzySchedule:      true,
			BuildBackoffSchedules: ladder,
		})
		require.NoError(t, err)
		require.True(t, res.HasBackoff())
		assert.Equal(t, 2, res.Backoff.Size)
		assert.Equal(t, 1, res.Backoff.Step)
		assert.Equal(t, []string{"1 2 */2 * *", "1 2 */4 * *"}, res.Backoff.Schedules)
		assert.JSONEq(t, `{"size":2,"step":1,"schedules":["1 2 */2 * *","1 2 */4 * *"]}`, res.Backoff.Env)
	})

	t.Run("scheduled dispatcher omits unset step from JSON", func(t *testing.T) {
		res, err := Resolve(Config{
			Enabled:        true,
			BackoffSize:    3,
			HasBackoffSize: true,
		}, ResolveOptions{
			HasScheduleTrigger:    true,
			HasDispatchTargets:    true,
			ScheduleSourceCount:   1,
			HasFuzzySchedule:      true,
			BuildBackoffSchedules: ladder,
		})
		require.NoError(t, err)
		require.True(t, res.HasBackoff())
		assert.Zero(t, res.Backoff.Step)
		assert.NotContains(t, res.Backoff.Env, "step")
	})

	t.Run("backoff validation errors", func(t *testing.T) {
		baseCfg := Config{Enabled: true, Worker: true, BackoffSize: 1, HasBackoffSize: true}
		tests := []struct {
			name string
			cfg  Config
			opts ResolveOptions
			want string
		}{
			{
				name: "step without size",
				cfg:  Config{Enabled: true, Worker: true, BackoffStep: 1, HasBackoffStep: true},
				opts: ResolveOptions{HasScheduleTrigger: true, ScheduleSourceCount: 1, HasFuzzySchedule: true, BuildBackoffSchedules: ladder},
				want: "tools.work-queue.backoff-step: requires backoff-size",
			},
			{
				name: "not a scheduled producer",
				cfg:  baseCfg,
				opts: ResolveOptions{HasScheduleTrigger: false, ScheduleSourceCount: 1, HasFuzzySchedule: true, BuildBackoffSchedules: ladder},
				want: "tools.work-queue.backoff-size: requires on.schedule and a workflow that submits Work: worker: true, or a dispatcher with safe-outputs.dispatch-workflow.workflows",
			},
			{
				name: "two schedules",
				cfg:  baseCfg,
				opts: ResolveOptions{HasScheduleTrigger: true, ScheduleSourceCount: 2, HasFuzzySchedule: true, BuildBackoffSchedules: ladder},
				want: "tools.work-queue.backoff-size: requires exactly one on.schedule entry, got 2",
			},
			{
				name: "cron schedule",
				cfg:  baseCfg,
				opts: ResolveOptions{HasScheduleTrigger: true, ScheduleSourceCount: 1, HasFuzzySchedule: false, BuildBackoffSchedules: ladder},
				want: `tools.work-queue.backoff-size: on.schedule must be a fuzzy schedule such as "daily" or "every 30m"; a cron expression cannot be doubled`,
			},
			{
				name: "undoublable",
				cfg:  baseCfg,
				opts: ResolveOptions{HasScheduleTrigger: true, ScheduleSourceCount: 1, HasFuzzySchedule: true, BuildBackoffSchedules: func() ([]string, error) { return nil, nil }},
				want: "tools.work-queue.backoff-size: on.schedule interval cannot be doubled",
			},
			{
				name: "callback error",
				cfg:  baseCfg,
				opts: ResolveOptions{HasScheduleTrigger: true, ScheduleSourceCount: 1, HasFuzzySchedule: true, BuildBackoffSchedules: func() ([]string, error) { return nil, errors.New("unsupported fuzzy schedule") }},
				want: "tools.work-queue.backoff-size: unsupported fuzzy schedule",
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, err := Resolve(tc.cfg, tc.opts)
				require.EqualError(t, err, tc.want)
			})
		}
	})
}

func TestApplyRepoIssuesAndDryRun(t *testing.T) {
	t.Run("ApplyRepoIssues sets issues immutably and rejects workflow conflict", func(t *testing.T) {
		orig := FromConfig(Config{Enabled: true}, ParseFacts{})
		updated, err := orig.ApplyRepoIssues(map[string]any{"label": "cookie"}, ".github/workflows/aw.json")
		require.NoError(t, err)
		assert.Nil(t, orig.EffectiveIssues())
		assert.False(t, orig.RepoIssuesConfigured)
		require.Equal(t, &IssuesConfig{Label: "cookie", TitlePrefix: "[WQ]", OrphanedAfterDays: 30}, updated.EffectiveIssues())
		assert.True(t, updated.RepoIssuesConfigured)

		// Second call is idempotent.
		again, err := updated.ApplyRepoIssues(map[string]any{"label": "other"}, ".github/workflows/aw.json")
		require.NoError(t, err)
		assert.Equal(t, updated, again)

		// Workflow-level issues declaration conflicts even if false.
		withLocal := FromConfig(Config{Enabled: true, WorkflowIssuesDeclared: true}, ParseFacts{})
		_, err = withLocal.ApplyRepoIssues(true, ".github/workflows/aw.json")
		require.ErrorContains(t, err, "tools.work-queue.issues conflicts with .github/workflows/aw.json work_queue.issues")
	})

	t.Run("DryRun suppresses execution, policy, backoff, and worker run-name", func(t *testing.T) {
		orig := Resolved{
			Config: Config{
				Enabled: true,
				Worker:  true,
				Issues:  &IssuesConfig{Label: "work", TitlePrefix: "[WQ]", OrphanedAfterDays: 30},
			},
			PolicyResolved: true,
			PolicyJSON:     `{"version":5}`,
			Backoff:        &Backoff{Size: 2, Schedules: []string{"1 2 */2 * *"}, Env: `{"size":2}`},
		}
		suppressed := orig.DryRun()

		// Original is untouched.
		assert.True(t, orig.Enabled())
		assert.True(t, orig.IsWorker())
		assert.True(t, orig.HasPolicy())
		assert.True(t, orig.HasBackoff())
		assert.NotNil(t, orig.EffectiveIssues())

		// Suppressed copy disables all queue behavior.
		assert.True(t, suppressed.DryRunSuppressed)
		assert.False(t, suppressed.Enabled())
		assert.False(t, suppressed.IsWorker())
		assert.False(t, suppressed.RequiresAssignment())
		assert.False(t, suppressed.IsParticipant(true))
		assert.False(t, suppressed.HasPolicy())
		assert.Empty(t, suppressed.PolicyJSON)
		assert.False(t, suppressed.HasBackoff())
		assert.Nil(t, suppressed.Backoff)
		assert.Nil(t, suppressed.EffectiveIssues())

		// DryRun is idempotent.
		assert.Equal(t, suppressed, suppressed.DryRun())

		// SuppressWorkerRunName clears reserved name and preserves custom names.
		assert.Empty(t, SuppressWorkerRunName(WorkerRunName))
		assert.Equal(t, `run-name: "Custom"`, SuppressWorkerRunName(`run-name: "Custom"`))
	})
}
