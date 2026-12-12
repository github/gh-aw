//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/dailyaicredits"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFrontmatterConfig_RegressionPublicSweep(t *testing.T) {
	// The sweep at github/gh-aw@aa89ad15310c2bfd983aaee1ef6e1268e4508e81
	// found this daily-limit shape in daily-cli-performance, daily-code-metrics,
	// and daily-community-attribution. Keep the reproducer to the observed fields.
	source := `---
on: workflow_dispatch
max-daily-ai-credits:
  value: 10000
  backend: repo-memory
---
`
	result, err := parser.ExtractFrontmatterFromContent(source)
	require.NoError(t, err)
	frontmatter := result.Frontmatter
	require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "daily-cli-performance.md"))
	before, err := json.Marshal(frontmatter)
	require.NoError(t, err)

	config, err := ParseFrontmatterConfig(frontmatter)
	require.NoError(t, err)
	require.NotNil(t, config)
	decoded, err := dailyaicredits.Decode(frontmatter[dailyaicredits.FieldName])
	require.NoError(t, err)
	daily := dailyaicredits.Resolve(decoded, nil)
	assert.Equal(t, "10000", daily.Limit)
	assert.Equal(t, dailyaicredits.BackendRepoMemory, daily.Backend)
	after, err := json.Marshal(frontmatter)
	require.NoError(t, err)
	assert.JSONEq(t, string(before), string(after))
}

func TestParseFrontmatterConfigSupportedShapes(t *testing.T) {
	cache := map[string]any{"key": "analysis-cache", "path": []any{".cache", "dist"}}
	for _, value := range []any{cache, []any{cache}, []any{}} {
		t.Run(fmt.Sprintf("cache %T", value), func(t *testing.T) {
			frontmatter := map[string]any{"on": "workflow_dispatch", "cache": value}
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "shapes.md"))
			config, err := ParseFrontmatterConfig(frontmatter)
			require.NoError(t, err)
			expected, err := json.Marshal(value)
			require.NoError(t, err)
			actual, err := json.Marshal(config.Cache)
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(actual))
			roundTrip, err := ParseFrontmatterConfig(config.ToMap())
			require.NoError(t, err)
			assert.Equal(t, config.Cache, roundTrip.Cache)
		})
	}
}

func TestParseFrontmatterConfigAICreditShapes(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  string
	}{
		{10000, "10000"},
		{"20K", "20000"},
		{"2m", "2000000"},
		{"10000", "10000"},
		{int64(3000000000), "3000000000"},
		{"3000M", "3000000000"},
		{-1, "-1"},
		{"-1", "-1"},
		{"${{ inputs.budget }}", "${{ inputs.budget }}"},
	} {
		t.Run(fmt.Sprintf("max-ai-credits/%v", tc.value), func(t *testing.T) {
			frontmatter := map[string]any{"on": "workflow_dispatch", "max-ai-credits": tc.value}
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "shapes.md"))
			config, err := ParseFrontmatterConfig(frontmatter)
			require.NoError(t, err)
			require.NotNil(t, config.MaxAICredits)
			assert.Equal(t, tc.want, config.MaxAICredits.String())
		})
	}

	for _, tc := range []struct {
		value any
		want  string
	}{
		{10000, "10000"},
		{"20K", "20000"},
		{"${{ inputs.budget }}", "${{ inputs.budget }}"},
	} {
		t.Run(fmt.Sprintf("daily object/%v", tc.value), func(t *testing.T) {
			daily := map[string]any{
				"value": tc.value, "backend": "repo-memory", "continue-on-error": true,
				"github-app": map[string]any{"client-id": "${{ vars.APP_ID }}", "private-key": "${{ secrets.APP_KEY }}"},
			}
			frontmatter := map[string]any{"on": "workflow_dispatch", dailyaicredits.FieldName: daily}
			before, err := json.Marshal(frontmatter)
			require.NoError(t, err)
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(frontmatter, "shapes.md"))
			config, err := ParseFrontmatterConfig(frontmatter)
			require.NoError(t, err)
			require.NotNil(t, config)
			decoded, err := dailyaicredits.Decode(frontmatter[dailyaicredits.FieldName])
			require.NoError(t, err)
			resolved := dailyaicredits.Resolve(decoded, nil)
			assert.Equal(t, tc.want, resolved.Limit)
			assert.Equal(t, dailyaicredits.BackendRepoMemory, resolved.Backend)
			assert.True(t, resolved.ContinueOnError)
			require.NotNil(t, resolved.GitHubApp)
			after, err := json.Marshal(frontmatter)
			require.NoError(t, err)
			assert.JSONEq(t, string(before), string(after))
		})
	}
}

func TestParseFrontmatterConfigIgnoresRemovedSmallerSections(t *testing.T) {
	// Shapes that would previously have failed central decoding/normalization
	// must not drop the rest of the central typed view; each feature's own
	// decoder owns parsing and validating its section.
	frontmatter := map[string]any{
		"name":                   "smaller-sections-test",
		"max-ai-credits":         "20K",
		"secret-masking":         "non-object-shape",
		"user-rate-limit":        map[string]any{"max-runs-per-window": "${{ inputs.max }}"},
		"lsp":                    "non-map-shape",
		"evals":                  []any{"shorthand-question"},
		"ambient-folders":        []any{"../outside-repo"},
		"observability":          map[string]any{"otlp": map[string]any{"if-missing": 123}},
		"checkout":               true,
		dailyaicredits.FieldName: map[string]any{"backend": "repo-memory"},
	}
	before, err := json.Marshal(frontmatter)
	require.NoError(t, err)

	config, err := ParseFrontmatterConfig(frontmatter)
	require.NoError(t, err)
	require.NotNil(t, config)
	assert.Equal(t, "smaller-sections-test", config.Name)
	require.NotNil(t, config.MaxAICredits)
	assert.Equal(t, "20000", config.MaxAICredits.String())
	assert.NotContains(t, config.ToMap(), "ambient-folders")
	assert.NotContains(t, config.ToMap(), "secret-masking")

	after, err := json.Marshal(frontmatter)
	require.NoError(t, err)
	assert.JSONEq(t, string(before), string(after))
}

func TestParseFrontmatterConfigIgnoresEnvAndCustomSteps(t *testing.T) {
	// The workflow JSON schema allows string-form env and object-form custom step
	// sections. None of these fields are read from FrontmatterConfig, so central
	// decoding must accept all schema-valid forms without warnings.
	tests := []struct {
		name        string
		frontmatter map[string]any
	}{
		{
			name: "string env and object custom steps",
			frontmatter: map[string]any{
				"name":            "schema-shapes",
				"on":              "workflow_dispatch",
				"env":             "${{ inputs.env }}",
				"pre-steps":       map[string]any{"run": "echo pre"},
				"steps":           map[string]any{"run": "echo step"},
				"pre-agent-steps": map[string]any{"run": "echo pre-agent"},
				"post-steps":      map[string]any{"run": "echo post"},
			},
		},
		{
			name: "map env and array custom steps",
			frontmatter: map[string]any{
				"name":            "standard-shapes",
				"on":              "workflow_dispatch",
				"env":             map[string]any{"NODE_ENV": "production"},
				"pre-steps":       []any{map[string]any{"run": "echo pre"}},
				"steps":           []any{map[string]any{"run": "echo step"}},
				"pre-agent-steps": []any{map[string]any{"run": "echo pre-agent"}},
				"post-steps":      []any{map[string]any{"run": "echo post"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(tt.frontmatter, "shapes.md"))
			before, err := json.Marshal(tt.frontmatter)
			require.NoError(t, err)

			config, err := ParseFrontmatterConfig(tt.frontmatter)
			require.NoError(t, err)
			require.NotNil(t, config)
			assert.Equal(t, tt.frontmatter["name"], config.Name)

			reconstructed := config.ToMap()
			for _, field := range []string{"env", "pre-steps", "steps", "pre-agent-steps", "post-steps"} {
				assert.NotContains(t, reconstructed, field)
			}

			after, err := json.Marshal(tt.frontmatter)
			require.NoError(t, err)
			assert.JSONEq(t, string(before), string(after))
		})
	}
}

func TestParseFrontmatterConfigInvalidShapes(t *testing.T) {
	for _, tc := range []struct {
		field       string
		value       any
		wantContain []string
		wantAbsent  []string
	}{
		{"cache", false, []string{"cache", "expected"}, nil},
		{"cache", "cache", []string{"cache", "expected"}, nil},
		{"cache", []any{42}, []string{"cache", "expected"}, nil},
		{"max-ai-credits", "20G", []string{"max-ai-credits", "expected"}, nil},
		{"max-ai-credits", 0, []string{"max-ai-credits", "expected"}, nil},
		{"max-ai-credits", -2, []string{"max-ai-credits", "expected"}, nil},
		{"max-ai-credits", 1.5, []string{"max-ai-credits", "expected"}, nil},
		{"max-ai-credits", true, []string{"max-ai-credits", "expected"}, nil},
		{"max-ai-credits", map[string]any{"value": 100}, []string{"max-ai-credits", "expected"}, nil},
		{"timeout-minutes", "20K", []string{"timeout-minutes", "integer"}, []string{"<field>"}},
		{"labels", "not-an-array", []string{"'labels'", "expected array of strings", "got string"}, []string{"alias."}},
		{"strict", "yes", []string{"'strict'", "expected boolean", "got string"}, []string{"alias."}},
		{"network", map[string]any{"hosted-web": true}, []string{"network.hosted-web"}, nil},
		{"network", map[string]any{"hosted-web": map[string]any{"max-uses": "bad"}}, []string{"network.hosted-web.max-uses", "expected integer", "got string"}, []string{"network.network"}},
		{"github-app", "invalid", []string{"github-app", "expected an object"}, nil},
	} {
		t.Run(fmt.Sprintf("%s/%v", tc.field, tc.value), func(t *testing.T) {
			config, err := ParseFrontmatterConfig(map[string]any{tc.field: tc.value})
			require.Error(t, err)
			assert.Nil(t, config)
			for _, want := range tc.wantContain {
				assert.Contains(t, err.Error(), want)
			}
			for _, absent := range tc.wantAbsent {
				assert.NotContains(t, err.Error(), absent)
			}
		})
	}

	t.Run("normalizes case-mismatched decoder field names without duplicating key", func(t *testing.T) {
		assert.Equal(t, "labels", normalizeDecodeErrorFieldPath(map[string]any{"labels": "bad"}, "Labels"))
		assert.Equal(t, "network.Allowed", normalizeDecodeErrorFieldPath(map[string]any{"network": "bad"}, "Network.Allowed"))
		assert.Equal(t, "network.max-uses", normalizeDecodeErrorFieldPath(map[string]any{"network": map[string]any{"hosted-web": map[string]any{"max-uses": "bad"}}}, "max-uses"))
	})
}

func TestCompileFrontmatterDecodeFailureStopsCompile(t *testing.T) {
	tests := []struct {
		name         string
		source       string
		wantSetting  string
		wantLine     string
		wantContains string
	}{
		{
			name: "safe-outputs threat-detection runs-on empty object with valid sibling",
			source: `---
on: workflow_dispatch
engine: copilot
safe-outputs:
  runs-on: ubuntu-latest
  threat-detection:
    runs-on: {}
---
Run check.
`,
			wantSetting:  "safe-outputs.threat-detection.runs-on",
			wantLine:     ":7:",
			wantContains: "runs-on object is empty",
		},
		{
			name: "checkout duplicate current target",
			source: `---
on: workflow_dispatch
engine: copilot
checkout:
  - repository: owner/one
    current: true
  - repository: owner/two
    current: true
---
Run check.
`,
			wantSetting:  "checkout",
			wantLine:     ":4:1: error:",
			wantContains: "only one checkout target may have current: true",
		},
		{
			name: "runs-on-slim empty object",
			source: `---
on: workflow_dispatch
engine: copilot
runs-on-slim: {}
---
Run check.
`,
			wantSetting:  "runs-on-slim",
			wantLine:     ":4:1: error:",
			wantContains: "runs-on object is empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extracted, err := parser.ExtractFrontmatterFromContent(tt.source)
			require.NoError(t, err)
			require.NoError(t, parser.ValidateMainWorkflowFrontmatterWithSchemaAndLocation(extracted.Frontmatter, "decode-fail.md"),
				"fixture must pass JSON schema so the compile failure exercises ParseFrontmatterConfig")

			t.Run("file-based compile", func(t *testing.T) {
				dir := t.TempDir()
				mdPath := filepath.Join(dir, "decode-fail.md")
				lockPath := filepath.Join(dir, "decode-fail.lock.yml")
				require.NoError(t, os.WriteFile(mdPath, []byte(tt.source), 0600))

				compiler := NewCompiler()
				var compileErr error
				stderr := testutil.CaptureStderr(t, func() {
					compileErr = compiler.CompileWorkflow(mdPath)
				})
				require.Error(t, compileErr)
				assert.Contains(t, compileErr.Error(), tt.wantSetting)
				assert.Contains(t, compileErr.Error(), tt.wantLine)
				assert.Contains(t, compileErr.Error(), tt.wantContains)
				assert.Zero(t, compiler.GetWarningCount())
				assert.NotContains(t, stderr, "Failed to parse frontmatter config")
				assert.NoFileExists(t, lockPath)
			})

			t.Run("string-based compile", func(t *testing.T) {
				compiler := NewCompiler()
				var parseErr error
				stderr := testutil.CaptureStderr(t, func() {
					_, parseErr = compiler.ParseWorkflowString(tt.source, "decode-fail.md")
				})
				require.Error(t, parseErr)
				assert.Contains(t, parseErr.Error(), tt.wantSetting)
				assert.Contains(t, parseErr.Error(), tt.wantLine)
				assert.Contains(t, parseErr.Error(), tt.wantContains)
				assert.Zero(t, compiler.GetWarningCount())
				assert.NotContains(t, stderr, "Failed to parse frontmatter config")
			})
		})
	}
}

func TestCompileFrontmatterShorthands(t *testing.T) {
	source := `---
on: workflow_dispatch
engine: copilot
permissions: read-all
network: defaults
environment: production
concurrency: one-at-a-time
container: ubuntu:latest
observability:
  otlp: false
---
Run shorthand check.
`
	t.Run("file-based compile", func(t *testing.T) {
		dir := t.TempDir()
		mdPath := filepath.Join(dir, "shorthands.md")
		require.NoError(t, os.WriteFile(mdPath, []byte(source), 0600))

		compiler := NewCompiler()
		stderr := testutil.CaptureStderr(t, func() {
			require.NoError(t, compiler.CompileWorkflow(mdPath))
		})
		assert.NotContains(t, stderr, "Failed to parse frontmatter config")
		assert.FileExists(t, filepath.Join(dir, "shorthands.lock.yml"))
	})

	t.Run("string-based compile", func(t *testing.T) {
		compiler := NewCompiler()
		var data *WorkflowData
		var err error
		stderr := testutil.CaptureStderr(t, func() {
			data, err = compiler.ParseWorkflowString(source, "shorthands.md")
		})
		require.NoError(t, err)
		require.NotNil(t, data)
		require.NotNil(t, data.ParsedFrontmatter)
		assert.NotContains(t, stderr, "Failed to parse frontmatter config")
	})
}

func TestCompileFrontmatterSupportedShapes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shapes.md")
	source := `---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
max-ai-credits: 20K
max-daily-ai-credits:
  value: 10000
  backend: repo-memory
  continue-on-error: true
tools:
  repo-memory: true
cache:
  - key: analysis-cache
    path: .cache
safe-outputs:
  jobs:
    publish-analysis:
      needs: agent
      steps:
        - run: echo analysis
    publish-summary:
      needs: [agent, detection]
      steps:
        - run: echo summary
excluded-env:
  - WORKFLOW_PRIVATE_HEADER
---
Analyze the repository.
`
	require.NoError(t, os.WriteFile(path, []byte(source), 0600))
	compiler := NewCompiler()
	stderr := testutil.CaptureStderr(t, func() {
		require.NoError(t, compiler.CompileWorkflow(path))
	})
	assert.NotContains(t, stderr, "Failed to parse frontmatter config")
	lock, err := os.ReadFile(filepath.Join(dir, "shapes.lock.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(lock), "--exclude-env WORKFLOW_PRIVATE_HEADER")
	assert.Contains(t, string(lock), "analysis-cache")
	assert.Contains(t, string(lock), "publish_analysis:")
	assert.Contains(t, string(lock), "publish_summary:")
	assert.Contains(t, string(lock), `GH_AW_MAX_AI_CREDITS: "20000"`)
	assert.Contains(t, string(lock), `GH_AW_MAX_DAILY_AI_CREDITS: "10000"`)
}

func TestCoreWorkflowFieldsFromTypedSettings(t *testing.T) {
	source := `---
name: "  Custom Name  "
emoji: "🚀"
description: "  Summarizes repository activity.  "
intent: "  Keep maintainers informed.  "
source: "  owner/repo/workflows/summary.md@main  "
redirect: "  owner/repo/workflows/summary-v2.md@main  "
tracker-id: "core-fields-123"
on: workflow_dispatch
engine: copilot
---

# Ignored Heading

Run summary.
`
	compiler := NewCompiler()
	data, err := compiler.ParseWorkflowString(source, "summary.md")
	require.NoError(t, err)
	require.NotNil(t, data)
	require.NotNil(t, data.ParsedFrontmatter)

	assert.Equal(t, "  Custom Name  ", data.Name)
	assert.Equal(t, "  Custom Name  ", data.FrontmatterName)
	assert.Equal(t, "  Custom Name  ", data.ParsedFrontmatter.Name)
	assert.Equal(t, "🚀", data.FrontmatterEmoji)
	assert.Equal(t, "🚀", data.ParsedFrontmatter.Emoji)
	assert.Equal(t, "Summarizes repository activity.", data.Description)
	assert.Equal(t, "Summarizes repository activity.", data.ParsedFrontmatter.Description)
	assert.Equal(t, "Keep maintainers informed.", data.Intent)
	assert.Equal(t, "Keep maintainers informed.", data.ParsedFrontmatter.Intent)
	assert.Equal(t, "owner/repo/workflows/summary.md@main", data.Source)
	assert.Equal(t, "owner/repo/workflows/summary.md@main", data.ParsedFrontmatter.Source)
	assert.Equal(t, "owner/repo/workflows/summary-v2.md@main", data.Redirect)
	assert.Equal(t, "owner/repo/workflows/summary-v2.md@main", data.ParsedFrontmatter.Redirect)
	assert.Equal(t, "core-fields-123", data.TrackerID)
	assert.Equal(t, "core-fields-123", data.ParsedFrontmatter.TrackerID)
}
