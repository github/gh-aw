package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func graderEnvironmentPayload(yaml, prefix string) []byte {
	var payload strings.Builder
	pattern := regexp.MustCompile(prefix + `_\d+: '((?:[^']|'')*)'`)
	for _, match := range pattern.FindAllStringSubmatch(yaml, -1) {
		payload.WriteString(strings.ReplaceAll(match[1], "''", "'"))
	}
	return []byte(payload.String())
}

func TestParseGradersDefaults(t *testing.T) {
	for _, frontmatter := range []map[string]any{{}, {"graders": nil}, {"graders": map[string]any{}}} {
		cfg, err := ParseGradersFromFrontmatter(frontmatter)
		require.NoError(t, err)
		require.True(t, cfg.HasGraders())
		assert.Equal(t, DefaultGraderIDs, cfg.EnabledGraderIDs())
		assert.Contains(t, cfg.EnabledGraderIDs(), "model-routing-call-count")
		assert.Contains(t, cfg.EnabledGraderIDs(), "event-entropy-rate")
		assert.Contains(t, cfg.EnabledGraderIDs(), "recurrence-determinism")
		assert.NotContains(t, cfg.EnabledGraderIDs(), "trajectory-ndtw")
		assert.Empty(t, buildGraderManifest(cfg, false).Graders)
	}
}

func TestParseGradersOverrides(t *testing.T) {
	cfg, err := ParseGradersFromFrontmatter(map[string]any{
		"graders": map[string]any{
			"model-routing-call-count": map[string]any{"enabled": false},
			"tool-success-rate":        map[string]any{"threshold": 0.95},
			"trajectory-ndtw":          nil,
		},
	})
	require.NoError(t, err)
	assert.NotContains(t, cfg.EnabledGraderIDs(), "model-routing-call-count")
	assert.Contains(t, cfg.EnabledGraderIDs(), "trajectory-ndtw")
	assert.InDelta(t, 0.95, *cfg.Graders["tool-success-rate"].Threshold, 1e-9)
	assert.Len(t, cfg.EnabledGraderIDs(), len(DefaultGraderIDs))
	manifest := buildGraderManifest(cfg, false)
	require.Len(t, manifest.Graders, 3)
	assert.Equal(t, "model-routing-call-count", manifest.Graders[0].ID)
	assert.False(t, manifest.Graders[0].Enabled)
	assert.Equal(t, "trajectory-ndtw", manifest.Graders[2].ID)
	assert.True(t, manifest.Graders[2].Enabled)
}

func TestGraderManifestPreservesExplicitDefaults(t *testing.T) {
	const id = "lempel-ziv-trajectory-complexity"
	for _, entry := range []any{nil, map[string]any{}, map[string]any{"enabled": true}} {
		cfg, err := ParseGradersFromFrontmatter(map[string]any{
			"graders": map[string]any{id: entry},
		})
		require.NoError(t, err)
		environment, err := graderEnvironment(cfg)
		require.NoError(t, err)
		var manifest graderManifest
		require.NoError(t, json.Unmarshal(graderEnvironmentPayload(environment, "GH_AW_GRADER_MANIFEST"), &manifest))
		require.Len(t, manifest.Graders, 1)
		assert.Equal(t, id, manifest.Graders[0].ID)
		assert.True(t, manifest.Graders[0].Enabled)
		assert.Empty(t, buildGraderManifest(cfg, true).Graders)
	}
}

func TestParseGradersRejectsExecutableConfiguration(t *testing.T) {
	for _, graders := range []map[string]any{
		{"custom": nil},
		{"custom": map[string]any{"enabled": false}},
		{"operational-value": map[string]any{"run": "../evaluator.sh"}},
		{"operational-value": map[string]any{"enabled": false}},
		{"operational-value": map[string]any{"script": "return []", "run": ".github/graders/score.sh"}},
		{"loops": map[string]any{"script": "return 1"}},
		{"loops": map[string]any{"run": "evaluator.sh"}},
		{"loops": map[string]any{"unsupported": true}},
	} {
		_, err := ParseGradersFromFrontmatter(map[string]any{"graders": graders})
		require.Error(t, err)
	}
}

func TestDiagnosticGraderThreshold(t *testing.T) {
	entry := map[string]any{"threshold": 3}
	frontmatter := map[string]any{"graders": map[string]any{"model-routing-call-count": entry}}
	_, err := ParseGradersFromFrontmatter(frontmatter)
	require.ErrorContains(t, err, "direction is required")
	entry["direction"] = "lower_is_better"
	cfg, err := ParseGradersFromFrontmatter(frontmatter)
	require.NoError(t, err)
	assert.Contains(t, cfg.EnabledGraderIDs(), "model-routing-call-count")
	assert.Empty(t, cfg.CustomGraderIDs())
}

func TestParseOperationalValueJavaScriptGrader(t *testing.T) {
	const source = `return [{id: "accepted", value: 1}, {id: "diagnostic", value: null}]`
	cfg, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
		"operational-value": map[string]any{"script": source},
	}})
	require.NoError(t, err)
	assert.Equal(t, []string{"operational-value"}, cfg.CustomGraderIDs())
	assert.Equal(t, source, cfg.Graders["operational-value"].Script)
	assert.Equal(t, "higher_is_better", cfg.Graders["operational-value"].Direction)
	custom := buildGraderManifest(cfg, true)
	require.Len(t, custom.Graders, 1)
	assert.Equal(t, "operational-value", custom.Graders[0].Source)
	assert.Equal(t, source, custom.Graders[0].Script)
}

func TestParseOperationalValueRunRejected(t *testing.T) {
	_, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
		"operational-value": map[string]any{"run": ".github/graders/score.sh"},
	}})
	require.ErrorContains(t, err, "graders.operational-value.run has been removed")
	assert.Contains(t, err.Error(), "graders.operational-value.script")
}

func TestParseGradersInvalidFields(t *testing.T) {
	for _, value := range []any{
		"loops",
		map[string]any{"bad id": nil},
		map[string]any{"loops": true},
		map[string]any{"loops": map[string]any{"enabled": "yes"}},
		map[string]any{"loops": map[string]any{"threshold": "high"}},
		map[string]any{"loops": map[string]any{"config": true}},
		map[string]any{"loops": map[string]any{"direction": "up"}},
		map[string]any{"loops": nil, " loops ": nil},
	} {
		_, err := ParseGradersFromFrontmatter(map[string]any{"graders": value})
		require.Error(t, err)
	}
}

func TestGradersCanAllBeDisabled(t *testing.T) {
	entries := map[string]any{}
	for _, id := range DefaultGraderIDs {
		entries[id] = map[string]any{"enabled": false}
	}
	cfg, err := ParseGradersFromFrontmatter(map[string]any{"graders": entries})
	require.NoError(t, err)
	assert.False(t, cfg.HasGraders())
	assert.Empty(t, cfg.EnabledGraderIDs())
}

func TestResearchActionWindowValidation(t *testing.T) {
	for _, id := range []string{"post-compaction-repetition-rate", "post-compaction-recall-rate"} {
		for _, test := range []struct {
			value any
			valid bool
		}{{1, true}, {1000, true}, {0, false}, {1001, false}, {1.5, false}, {"5", false}} {
			_, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
				id: map[string]any{"config": map[string]any{"action-window": test.value}},
			}})
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "graders."+id+".config.action-window must be an integer from 1 to 1000")
			}
		}
	}
}

func TestResearchEvidenceModeValidation(t *testing.T) {
	for _, tc := range []struct {
		id        string
		mode      any
		threshold bool
		wantError string
	}{
		{id: "peak-context-tokens", mode: "observed"},
		{id: "compaction-count", mode: "whole-run"},
		{id: "compaction-count", mode: true, wantError: "must be observed or whole-run"},
		{id: "context-growth-rate", mode: "observed", wantError: "not supported"},
		{id: "peak-context-tokens", mode: "observed", threshold: true, wantError: "does not support a threshold"},
	} {
		entry := map[string]any{"config": map[string]any{"evidence-mode": tc.mode}}
		if tc.threshold {
			entry["threshold"] = 100
		}
		cfg, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{tc.id: entry}})
		if tc.wantError != "" {
			require.ErrorContains(t, err, tc.wantError)
		} else {
			require.NoError(t, err)
			assert.Equal(t, tc.mode, cfg.Graders[tc.id].Config["evidence-mode"])
		}
	}
}

func TestLoadBuiltinGraderRegistry(t *testing.T) {
	registry, err := loadBuiltinGraderRegistry([]byte(`{
		"zeta": {"name": "Zeta", "description": "listed first", "unit": "count", "min": 0, "research": {"source": "ignored"}},
		"alpha": {"name": "Alpha", "unit": "ratio", "direction": "higher_is_better", "threshold": 0.8, "min": 0, "max": 1}
	}`))
	require.NoError(t, err)
	assert.Equal(t, []BuiltinGraderMeta{
		{ID: "zeta", Name: "Zeta", Description: "listed first", Unit: "count", Min: new(0.0)},
		{ID: "alpha", Name: "Alpha", Unit: "ratio", Direction: "higher_is_better", Threshold: new(0.8), Min: new(0.0), Max: new(1.0)},
	}, registry)

	for name, catalog := range map[string]string{
		"array":        `[]`,
		"duplicate":    `{"a": {"name": "A"}, "a": {"name": "B"}}`,
		"scalar entry": `{"a": 1}`,
	} {
		_, err := loadBuiltinGraderRegistry([]byte(catalog))
		require.Error(t, err, name)
	}

	require.NoError(t, builtinGraderLoadErr)
	require.NotEmpty(t, BuiltinGraderRegistry)
}

func TestGraderEnvironmentRoundTrip(t *testing.T) {
	cfg, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
		"loops": map[string]any{"name": "'${{ secrets.DO_NOT_EVALUATE }}", "config": map[string]any{"data": strings.Repeat("x", 6000)}},
	}})
	require.NoError(t, err)
	env, err := graderEnvironment(cfg)
	require.NoError(t, err)
	assert.NotContains(t, env, "${{")
	var actual graderManifest
	require.NoError(t, json.Unmarshal(graderEnvironmentPayload(env, "GH_AW_GRADER_MANIFEST"), &actual))
	assert.Equal(t, buildGraderManifest(cfg, false), &actual)
	assert.NotContains(t, env, "GH_AW_GRADER_EXEC")
}

func TestGraderDefaultEnvironmentIsCompact(t *testing.T) {
	cfg, err := ParseGradersFromFrontmatter(map[string]any{})
	require.NoError(t, err)
	env, err := graderEnvironment(cfg)
	require.NoError(t, err)
	assert.JSONEq(t, `{"version":2,"graders":[]}`, string(graderEnvironmentPayload(env, "GH_AW_GRADER_MANIFEST")))
}

func TestGradersRunOnlyInConclusion(t *testing.T) {
	for _, config := range []string{"", "graders: {}\n", "graders:\n  loops:\n    threshold: 8\n"} {
		t.Run(config, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "test.md")
			require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\n"+config+"---\nTest.\n"), 0o600))
			compiler := NewCompiler(WithVersion("dev"))
			require.NoError(t, compiler.CompileWorkflow(file))
			content, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
			require.NoError(t, err)
			agent := extractJobSection(string(content), "agent")
			conclusion := extractJobSection(string(content), "conclusion")
			assert.NotContains(t, agent, "GRADER")
			assert.NotContains(t, agent, "/graders/")
			assert.Contains(t, conclusion, "GH_AW_GRADER_MANIFEST")
			assert.Contains(t, conclusion, "generate_usage_artifacts.cjs")
			assert.Less(t, strings.Index(conclusion, "Generate usage activity summary and unified session"), strings.Index(conclusion, "Upload usage artifact"))
			assert.Contains(t, conclusion, "/usage/graders/grader_results.json")
			assert.NotContains(t, string(content), "GH_AW_GRADER_EXEC")
		})
	}
}

func TestMergeImportedGradersFrontmatter(t *testing.T) {
	merged, err := mergeImportedGradersFrontmatter(map[string]any{"graders": map[string]any{
		"loops": map[string]any{"threshold": 8},
	}}, `{"loops":{"threshold":2,"enabled":true},"trajectory-ndtw":{}}`)
	require.NoError(t, err)
	cfg, err := ParseGradersFromFrontmatter(merged)
	require.NoError(t, err)
	assert.InDelta(t, 8.0, *cfg.Graders["loops"].Threshold, 1e-9)
	assert.Contains(t, cfg.EnabledGraderIDs(), "trajectory-ndtw")
}

func TestCustomGraderManifestPartition(t *testing.T) {
	cfg, err := ParseGradersFromFrontmatter(map[string]any{"graders": map[string]any{
		"custom-z": map[string]any{"script": "return '${{ secrets.DO_NOT_EVALUATE }}'.length"},
		"custom-a": map[string]any{"script": "return 1"},
		"disabled": map[string]any{"script": "throw Error('disabled')", "enabled": false},
	}})
	require.NoError(t, err)
	assert.Equal(t, []string{"custom-a", "custom-z"}, cfg.CustomGraderIDs())
	builtin, err := graderEnvironment(cfg)
	require.NoError(t, err)
	assert.NotContains(t, builtin, "return")
	assert.NotContains(t, builtin, "script")
	assert.Contains(t, builtin, `"customGraders":["custom-a","custom-z"]`)
	custom, err := graderEnvironmentForJob(cfg, true)
	require.NoError(t, err)
	assert.NotContains(t, custom, "${{")
	assert.Contains(t, custom, "GH_AW_CUSTOM_GRADER_MANIFEST")
	assert.Len(t, buildGraderManifest(cfg, true).Graders, 2)
}

func TestAuthoredOperationalValueMergesImportedMetadata(t *testing.T) {
	merged, err := mergeImportedGradersFrontmatter(map[string]any{
		"graders": map[string]any{"operational-value": map[string]any{"threshold": 1}},
	}, `{"operational-value":{"script":"return [{id: 'score', value: 1}]","direction":"higher_is_better"}}`)
	require.NoError(t, err)
	cfg, err := ParseGradersFromFrontmatter(merged)
	require.NoError(t, err)
	assert.Equal(t, "return [{id: 'score', value: 1}]", cfg.Graders["operational-value"].Script)
	assert.NotNil(t, cfg.Graders["operational-value"].Threshold)
}

func TestAuthoredOperationalValueDoesNotSilentlyOverrideImportedRun(t *testing.T) {
	merged, err := mergeImportedGradersFrontmatter(map[string]any{
		"graders": map[string]any{"operational-value": map[string]any{"script": "return [{id: 'score', value: 1}]"}},
	}, `{"operational-value":{"run":"./score.sh","threshold":1}}`)
	require.NoError(t, err)
	_, err = ParseGradersFromFrontmatter(merged)
	require.ErrorContains(t, err, "graders.operational-value.run has been removed")
}

func TestCustomGradersRunAfterConclusionWithoutCredentials(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.md")
	const source = "return helpers.createSessionLookups(session).stats.toolCallCount"
	require.NoError(t, os.WriteFile(file, []byte("---\non: workflow_dispatch\nengine: copilot\nstrict: false\nenvironment: production\ngraders:\n  custom-count:\n    script: "+source+"\n---\nTest.\n"), 0o600))
	compiler := NewCompiler(WithVersion("dev"))
	compiler.SetEnvironmentOverride("debug")
	require.NoError(t, compiler.CompileWorkflow(file))
	content, err := os.ReadFile(stringutil.MarkdownToLockFile(file))
	require.NoError(t, err)
	conclusion := extractJobSection(string(content), "conclusion")
	custom := extractJobSection(string(content), "graders")
	assert.NotContains(t, conclusion, source)
	assert.NotContains(t, conclusion, "custom_graders.cjs")
	assert.NotContains(t, conclusion, "GH_AW_CUSTOM_GRADER")
	assert.Contains(t, conclusion, `"customGraders":["custom-count"]`)
	assert.Contains(t, custom, source)
	assert.Contains(t, custom, "custom_graders.cjs")
	assert.Contains(t, custom, "needs:\n      - activation\n      - conclusion")
	assert.NotContains(t, custom, "        permissions:")
	assert.Contains(t, custom, "contents: read")
	assert.Contains(t, custom, "runs-on: ubuntu-latest")
	assert.Contains(t, custom, "Download unified session")
	assert.Contains(t, custom, "Upload custom grader results")
	for _, forbidden := range []string{"id-token:", "write", "environment:", "COPILOT_GITHUB_TOKEN", "GH_AW_OTLP", "actions/create-github-app-token", "persist-credentials: true"} {
		assert.NotContains(t, custom, forbidden)
	}

	assert.NotContains(t, conclusion, "needs: [graders")
	job, ok := compiler.jobManager.GetJob("conclusion")
	require.True(t, ok)
	assert.NotContains(t, job.Needs, "graders")
	assert.Contains(t, conclusion, "environment: \"debug\"")
}

func TestCustomGradersJobCannotBeCustomized(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "test.md")
	const content = "---\non: workflow_dispatch\nstrict: false\ngraders:\n  custom-count:\n    script: return 1\njobs:\n  graders:\n    permissions:\n      issues: write\n---\nTest.\n"
	require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
	require.ErrorContains(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file), "jobs.graders is compiler-owned")
}

func TestConclusionRejectsUserProvidedSteps(t *testing.T) {
	for _, field := range []string{"steps", "pre-steps", "setup-steps"} {
		t.Run(field, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "test.md")
			content := "---\non: workflow_dispatch\nstrict: false\njobs:\n  conclusion:\n    " + field + ":\n      - run: node -e 'throw Error(\"must not run\")'\n---\nTest.\n"
			require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
			require.ErrorContains(t, NewCompiler(WithVersion("dev")).CompileWorkflow(file), "jobs.conclusion cannot run user-provided steps")
		})
	}
}
