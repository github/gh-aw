package workflow

import (
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/workflow/safeoutputs"
	"github.com/stretchr/testify/require"
)

func decodedConfig(raw map[string]any) *SafeOutputsConfig {
	return NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": raw})
}

func runtimeSafeOutputBuilder(name string) func(*SafeOutputsConfig) map[string]any {
	return func(config *SafeOutputsConfig) map[string]any {
		for key, settings := range safeoutputs.RuntimeSettings(config) {
			if key == name {
				return settings
			}
		}
		return nil
	}
}

func TestSafeOutputDecoderNotices(t *testing.T) {
	for _, verbose := range []bool{false, true} {
		var output strings.Builder
		c := NewCompiler(WithVerbose(verbose), WithDiagnosticSink(&output))
		c.markdownPath = "workflow.md"
		cfg := c.extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
			"push-to-pull-request-branch": map[string]any{"if-no-changes": "invalid"},
			"create-discussion":           map[string]any{"category": "Reports"},
		}})
		require.Equal(t, "reports", cfg.CreateDiscussions.Category)
		require.Equal(t, "warn", cfg.PushToPullRequestBranch.IfNoChanges)
		want := formatCompilerMessage("workflow.md", "info", `Discussion category "Reports" normalized to lowercase: "reports"`) + "\n"
		if verbose {
			want += console.FormatWarningMessage("invalid if-no-changes value 'invalid', using default 'warn'") + "\n"
		}
		require.Equal(t, want, output.String())
		require.Zero(t, c.BatchReport().WarningCount)
	}
}

func TestTypedSafeOutputDispatchAndReportAliases(t *testing.T) {
	cfg := NewCompiler().extractSafeOutputsConfig(map[string]any{"safe-outputs": map[string]any{
		"missing-tool":        false,
		"missing-data":        map[string]any{"max": 3},
		"dispatch_repository": map[string]any{"notify": map[string]any{"event_type": "notify", "max": 2}},
	}})
	require.Nil(t, cfg.MissingTool)
	require.Equal(t, 3, runtimeSafeOutputBuilder("report_missing_data")(cfg)["max"])
	require.True(t, safeoutputs.HasSafeOutputType(cfg, "dispatch_repository"))
	require.Equal(t, map[string]any{"tools": map[string]any{"notify": map[string]any{
		"event_type": "notify", "max": 2,
	}}}, runtimeSafeOutputBuilder("dispatch_repository")(cfg))
	require.Contains(t, buildSafeOutputsSections(diagnosticSink{}, cfg, nil, nil)[0].Content, "notify(max:2), report_missing_data(max:3)")
}

func TestPullRequestInitialCommitConfig(t *testing.T) {
	for _, mode := range []string{"", "graphql", "rest"} {
		t.Run(mode, func(t *testing.T) {
			options := map[string]any{}
			if mode != "" {
				options["initial-commit"] = mode
			}

			config := &SafeOutputsConfig{
				CreatePullRequests: decodedConfig(map[string]any{"create-pull-request": options}).CreatePullRequests,
			}
			if config.CreatePullRequests.InitialCommit != mode {
				t.Fatalf("parsed initial-commit = %q, want %q", config.CreatePullRequests.InitialCommit, mode)
			}
			runtimeConfig := map[string]any{}
			addStandardHandlerConfigs(runtimeConfig, &WorkflowData{SafeOutputs: config}, config, nil)
			handlerConfig, ok := runtimeConfig["create_pull_request"].(map[string]any)
			if !ok {
				t.Fatalf("runtime handler config has type %T, want map[string]any", runtimeConfig["create_pull_request"])
			}
			value, exists := handlerConfig["initial_commit"]
			if mode == "" {
				if exists {
					t.Fatalf("default initial_commit should be omitted, got %v", value)
				}
			} else if value != mode {
				t.Fatalf("runtime initial_commit = %v, want %q", value, mode)
			}
		})
	}
}
