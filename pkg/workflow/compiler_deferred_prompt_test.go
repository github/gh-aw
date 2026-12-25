package workflow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/actions"
	workflowlint "github.com/github/gh-aw/pkg/workflow/lint"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpressionMappingEnvironmentValue(t *testing.T) {
	for _, content := range []string{
		"needs.release.outputs.id",
		"'authored literal'",
		"'first' || 'second'",
		"needs.release.outputs.id || 'fallback'",
	} {
		mapping := &ExpressionMapping{Content: content}
		assert.Equal(t, "${{ "+content+" }}", mapping.environmentValue(), "authored expressions remain expressions")
	}
	for _, content := range []string{"__GH_AW_DEFERRED_1234__", "", "true", "quote: \"value\"\nnext\\line"} {
		mapping := &ExpressionMapping{EnvVar: "VALUE", Content: content, IsLiteral: true}
		assert.Equal(t, content, mapping.environmentValue())
		var emitted strings.Builder
		writeYAMLEnv(&emitted, "", mapping.EnvVar, mapping.environmentValue())
		var environment map[string]any
		require.NoError(t, yaml.Unmarshal([]byte(emitted.String()), &environment))
		assert.Equal(t, content, environment["VALUE"])
		assert.Equal(t, content, placeholderEnvironment([]*ExpressionMapping{mapping}, "prompt.txt")["VALUE"])
	}
}

func TestPlaceholderEnvironmentQuotedApostrophe(t *testing.T) {
	mappings := []*ExpressionMapping{
		{EnvVar: "STATIC", Content: "'It''s ready'"},
		{EnvVar: "LITERAL", Content: "'It''s ready'", IsLiteral: true},
	}
	env := placeholderEnvironment(mappings, "prompt.txt")
	assert.Equal(t, "It's ready", env["STATIC"])
	assert.Equal(t, "'It''s ready'", env["LITERAL"])
}

func TestRewriteDeferredPromptExpressions(t *testing.T) {
	jobs := map[string]any{
		"release": map[string]any{"needs": "activation", "outputs": map[string]any{"release_id": "public"}},
		"report":  map[string]any{"needs": "agent", "outputs": map[string]any{"value": "public"}},
		"middle":  map[string]any{"needs": []any{"report"}, "outputs": map[string]any{"value": "public"}},
		"final":   map[string]any{"needs": []string{"release", "middle"}, "outputs": map[string]any{"value": "public"}},
	}
	for _, tt := range []struct {
		expression string
		before     []string
		deferred   bool
	}{
		{"needs.release.outputs.release_id", nil, true},
		{"needs.release.result", nil, true},
		{"needs.release.outputs.release_id", []string{"release"}, false},
		{"needs.release.outputs.unknown", nil, false},
		{"needs.unknown.outputs.value", nil, false},
		{"needs.report.outputs.value", nil, false},
		{"needs.middle.outputs.value", nil, false},
		{"needs.middle.result", nil, false},
		{"needs.final.outputs.value", nil, false},
		{"needs.final.result", nil, false},
		{"needs.agent.outputs.value", nil, false},
		{"needs.release.outputs.release_id || 'fallback'", nil, false},
		{"github.repository", nil, false},
	} {
		t.Run(tt.expression+strings.Join(tt.before, ","), func(t *testing.T) {
			original := &ExpressionMapping{Original: "${{ " + tt.expression + " }}", Content: tt.expression, EnvVar: "GH_AW_VALUE"}
			got, deferred := rewriteDeferredPromptExpressions([]*ExpressionMapping{original, original}, jobs, tt.before, original.Original)
			require.Len(t, got, 2)
			assert.Equal(t, tt.expression, original.Content, "do not mutate the original mappings")
			if tt.deferred {
				require.Len(t, deferred, 1)
				assert.Equal(t, tt.expression, deferred[0].Content)
				assert.Equal(t, "__"+deferred[0].EnvVar+"__", got[0].Content)
				assert.True(t, got[0].IsLiteral)
				assert.False(t, deferred[0].IsLiteral)
				assert.False(t, original.IsLiteral)
				assert.Equal(t, original.EnvVar, got[0].EnvVar)
			} else {
				assert.Empty(t, deferred)
				assert.Equal(t, original, got[0])
			}
		})
	}
}

func TestDeferredPromptDoesNotChangeRendering(t *testing.T) {
	jobs := map[string]any{"release": map[string]any{
		"needs": "activation", "outputs": map[string]any{"release_id": "public"},
	}}
	for _, markdown := range []string{
		"${{ needs.release.outputs.release_id || 'fallback' }}",
		"{{#if ${{ needs.release.outputs.release_id }} }}yes{{/if}}",
		"{{#if needs.release.outputs.release_id}}yes{{/if}}",
	} {
		extractor := NewExpressionExtractor()
		mappings, err := extractor.ExtractExpressions(wrapExpressionsInTemplateConditionals(markdown))
		require.NoError(t, err)
		_, deferred := rewriteDeferredPromptExpressions(mappings, jobs, nil, markdown)
		assert.Empty(t, deferred, markdown)
	}
}

func TestDeferredPromptReferenceBoundaries(t *testing.T) {
	jobs := map[string]any{"release": map[string]any{
		"needs": "activation",
		"outputs": map[string]any{
			"release_id": "public", "release_id_extra": "public", "id": "public", "id_set": "public",
		},
	}}
	for _, tt := range []struct {
		name     string
		markdown string
		want     []string
	}{
		{"sibling outputs", "${{ needs.release.outputs.release_id }} ${{ needs.release.outputs.release_id_extra }}", []string{"needs.release.outputs.release_id", "needs.release.outputs.release_id_extra"}},
		{"sibling fallback", "${{ needs.release.outputs.release_id }} ${{ needs.release.outputs.release_id_extra || 'none' }}", []string{"needs.release.outputs.release_id"}},
		{"sibling condition", "${{ needs.release.outputs.id }} {{#if needs.release.outputs.id_set}}yes{{/if}}", []string{"needs.release.outputs.id"}},
		{"sibling expression condition", "${{ needs.release.outputs.id }} {{#if ${{ needs.release.outputs.id_set }} }}yes{{/if}}", []string{"needs.release.outputs.id"}},
		{"sibling elseif", "${{ needs.release.outputs.id }} {{#if false}}no{{#elseif needs.release.outputs.id_set}}yes{{/if}}", []string{"needs.release.outputs.id"}},
		{"actual fallback operand", "${{ needs.release.outputs.id }} ${{ needs.release.outputs.id || 'none' }}", nil},
		{"actual condition", "${{ needs.release.outputs.id }} {{#if needs.release.outputs.id}}yes{{/if}}", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mappings, err := NewExpressionExtractor().ExtractExpressions(wrapExpressionsInTemplateConditionals(tt.markdown))
			require.NoError(t, err)
			_, deferred := rewriteDeferredPromptExpressions(mappings, jobs, nil, tt.markdown)
			var contents []string
			for _, mapping := range deferred {
				contents = append(contents, mapping.Content)
			}
			assert.ElementsMatch(t, tt.want, contents)
		})
	}
}

func TestDeferredPromptCompilationPreservesCompoundMappings(t *testing.T) {
	for _, mode := range []string{"runtime", "inline", "inlined-imports"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			frontmatter := ""
			if mode == "inlined-imports" {
				frontmatter = "inlined-imports: true\n"
			}
			source := "---\non: workflow_dispatch\nengine: copilot\n" + frontmatter + `jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    outputs:
      id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
---
Release ID: ${{ needs.release.outputs.id || 'none' }}
{{#if needs.release.outputs.id}}
Release exists
{{/if}}
`
			path := filepath.Join(dir, "release.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewFileCompiler(CompilerOptions{Quiet: true})
			compiler.inlinePrompt = mode == "inline"
			require.NoError(t, compiler.CompileWorkflow(path))
			content, err := os.ReadFile(filepath.Join(dir, "release.lock.yml"))
			require.NoError(t, err)
			activation := strings.SplitN(string(content), "\n  agent:", 2)[0]
			mappings, err := NewExpressionExtractor().ExtractExpressions(source[strings.LastIndex(source, "\n---\n")+5:])
			require.NoError(t, err)
			for _, mapping := range mappings {
				assert.Contains(t, activation, mapping.EnvVar+": ${{ "+mapping.Content+" }}")
			}
			assert.NotContains(t, activation, "GH_AW_DEFERRED_")
		})
	}
}

func TestDeferredPromptImportedCompilation(t *testing.T) {
	for _, inline := range []bool{false, true} {
		t.Run(map[bool]string{false: "runtime", true: "inline"}[inline], func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), ".github", "workflows")
			require.NoError(t, os.MkdirAll(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "prompt.md"), []byte("Release: ${{ needs.release.outputs.id }}"), 0o600))
			source := `---
on: workflow_dispatch
engine: copilot
jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    outputs:
      id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
---
{{#runtime-import prompt.md}}
`
			path := filepath.Join(dir, "release.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewFileCompiler(CompilerOptions{Quiet: true})
			compiler.inlinePrompt = inline
			require.NoError(t, compiler.CompileWorkflow(path))
			content, err := os.ReadFile(filepath.Join(dir, "release.lock.yml"))
			require.NoError(t, err)
			parts := strings.SplitN(string(content), "\n  agent:", 2)
			require.Len(t, parts, 2)
			assert.NotContains(t, parts[0], "${{ needs.release.outputs.id }}")
			assert.Contains(t, parts[0], "GH_AW_DEFERRED_PLACEHOLDERS:")
			assert.Contains(t, parts[1], "${{ needs.release.outputs.id }}")
		})
	}
}

func TestDeferredPromptCompilation(t *testing.T) {
	for _, mode := range []string{"runtime", "inline", "inlined-imports"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			source := `---
on: workflow_dispatch
engine: copilot
jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    outputs:
      release_id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
---
Release ID: ${{ needs.release.outputs.release_id }}
Release ID again: ${{ needs.release.outputs.release_id }}
Release result: ${{ needs.release.result }}
`
			if mode == "inlined-imports" {
				source = strings.Replace(source, "engine: copilot\n", "engine: copilot\ninlined-imports: true\n", 1)
			}
			path := filepath.Join(dir, "release.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewFileCompiler(CompilerOptions{Quiet: true})
			compiler.inlinePrompt = mode == "inline"
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)
			require.NoError(t, compiler.CompileWorkflowData(data, path))
			content, err := os.ReadFile(filepath.Join(dir, "release.lock.yml"))
			require.NoError(t, err)
			lock := string(content)
			agent := strings.Index(lock, "\n  agent:")
			require.Positive(t, agent)
			activation := lock[:agent]
			assert.NotContains(t, activation, "${{ needs.release.outputs.release_id }}")
			assert.Contains(t, activation, "GH_AW_DEFERRED_PLACEHOLDERS:")
			assert.Contains(t, lock[agent:], "Resolve deferred prompt expressions")
			assert.Contains(t, lock[agent:], `GH_AW_PROMPT: "/tmp/gh-aw/aw-prompts/prompt.txt"`)
			assert.Contains(t, lock[agent:], "${{ needs.release.outputs.release_id }}")
			assert.Less(t, strings.Index(lock[agent:], "Download activation artifact"), strings.Index(lock[agent:], "Resolve deferred prompt expressions"))

			var document struct {
				Jobs map[string]struct {
					Steps []struct {
						Name string         `yaml:"name"`
						Env  map[string]any `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &document))
			deferredEnvByExpr := make(map[string]string)
			foundResolver := false
			for _, step := range document.Jobs["agent"].Steps {
				if step.Name == "Resolve deferred prompt expressions" {
					foundResolver = true
					for envVar, rawVal := range step.Env {
						if !strings.HasPrefix(envVar, "GH_AW_DEFERRED_") {
							continue
						}
						val, ok := rawVal.(string)
						require.True(t, ok)
						expr := strings.TrimSuffix(strings.TrimPrefix(val, "${{ "), " }}")
						deferredEnvByExpr[expr] = envVar
					}
				}
			}
			assert.True(t, foundResolver)
			require.Len(t, deferredEnvByExpr, 2)
			assert.Contains(t, deferredEnvByExpr, "needs.release.outputs.release_id")
			assert.Contains(t, deferredEnvByExpr, "needs.release.result")
			for _, name := range []string{
				"Create prompt with built-in context",
				"Interpolate variables and render templates",
				"Substitute placeholders",
			} {
				found := false
				for _, step := range document.Jobs["activation"].Steps {
					if step.Name != name {
						continue
					}
					found = true
					for expr, deferredEnvVar := range deferredEnvByExpr {
						original := NewExpressionExtractor().generateEnvVarName(expr)
						assert.Equal(t, "__"+deferredEnvVar+"__", step.Env[original], name)
					}
				}
				assert.True(t, found, name)
			}
			compiled, err := actions.Parse(content)
			require.NoError(t, err)
			diagnostics, err := workflowlint.ObfuscationRule().Check(context.Background(), workflowlint.Input{Workflow: compiled})
			require.NoError(t, err)
			assert.Empty(t, diagnostics, "generated constants must not require linter exemptions")
		})
	}
}

func TestDeferredPromptCompilationExcludesPostAgentJobs(t *testing.T) {
	for _, inline := range []bool{false, true} {
		t.Run(map[bool]string{false: "runtime", true: "inline"}[inline], func(t *testing.T) {
			dir := t.TempDir()
			source := `---
on: workflow_dispatch
engine: copilot
jobs:
  middle:
    needs: agent
    runs-on: ubuntu-latest
    steps:
      - run: echo middle
  release:
    needs: [middle]
    runs-on: ubuntu-latest
    outputs:
      release_id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
---
Release ID: ${{ needs.release.outputs.release_id }}
Release result: ${{ needs.release.result }}
`
			path := filepath.Join(dir, "release.md")
			require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
			compiler := NewFileCompiler(CompilerOptions{Quiet: true})
			compiler.inlinePrompt = inline
			require.NoError(t, compiler.CompileWorkflow(path))
			content, err := os.ReadFile(filepath.Join(dir, "release.lock.yml"))
			require.NoError(t, err)
			var lock struct {
				Jobs map[string]map[string]any `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(content, &lock))
			for _, jobName := range []string{"activation", "agent"} {
				job, ok := lock.Jobs[jobName]
				require.True(t, ok, jobName)
				needs := parseNeedsField(job["needs"])
				assert.NotContains(t, needs, "middle")
				assert.NotContains(t, needs, "release")
				rendered, err := yaml.Marshal(job)
				require.NoError(t, err)
				assert.NotContains(t, string(rendered), "${{ needs.release.")
				assert.NotContains(t, string(rendered), "GH_AW_DEFERRED_")
				assert.NotContains(t, string(rendered), "Resolve deferred prompt expressions")
			}
			assert.Equal(t, []string{"agent"}, parseNeedsField(lock.Jobs["middle"]["needs"]))
			assert.Equal(t, []string{"middle"}, parseNeedsField(lock.Jobs["release"]["needs"]))
		})
	}
}

func TestDeferredPromptStepInputs(t *testing.T) {
	bindings := []*ExpressionMapping{
		{EnvVar: "GH_AW_DEFERRED_BB", Content: "needs.release.result"},
		{EnvVar: "GH_AW_DEFERRED_AA", Content: "needs.release.outputs.release_id"},
	}
	const env = "          GH_AW_DEFERRED_BB: ${{ needs.release.result }}\n" +
		"          GH_AW_DEFERRED_AA: ${{ needs.release.outputs.release_id }}\n"
	data := &WorkflowData{
		Engine:      &EngineConfig{ID: "copilot"},
		SafeOutputs: &SafeOutputsConfig{ThreatDetection: &ThreatDetectionConfig{}},
	}
	var agent strings.Builder
	builder := NewCompiler()
	builder.standaloneSteps().generateDeferredPromptSubstitutionStep(builder.engineBinding, &agent, data, bindings)
	assert.Contains(t, agent.String(), env)
	assert.Contains(t, agent.String(), "GH_AW_DEFERRED_BB: process.env.GH_AW_DEFERRED_BB,")
	assert.Contains(t, agent.String(), "GH_AW_DEFERRED_AA: process.env.GH_AW_DEFERRED_AA\n")

	steps := newJobBuilderCompiler().buildDetectionJobSteps(data, activationResult{bindings: bindings})
	detection := strings.Join(steps, "")
	assert.Contains(t, detection, "        env:\n"+env)
	assert.NotContains(t, detection, "ACTIVATION_DOWNLOAD_OUTCOME")
	assert.Contains(t, detection, `prepare_detection_inputs.sh" --no-activation "/tmp/gh-aw" GH_AW_DEFERRED_BB GH_AW_DEFERRED_AA`)
	empty := strings.Join(detectionTestSteps(buildPrepareDetectionFilesStep(activationResult{}, false, true)), "")
	assert.NotContains(t, empty, "env:")
	assert.Contains(t, empty, `prepare_detection_inputs.sh" --no-activation "/tmp/gh-aw"`)
}

func TestDeferredPromptValuesStagedForDetection(t *testing.T) {
	const prompt = `Release ID: ${{ needs.release.outputs.release_id }}
Again: ${{ needs.release.outputs.release_id }}
Result: ${{ needs.release.result }}
`
	t.Run("inline", func(t *testing.T) {
		checkDeferredPromptJobs(t, t.TempDir(), "---\n"+prompt)
	})
	t.Run("workflow import", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), ".github", "workflows")
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "prompt.md"), []byte(prompt), 0o600))
		checkDeferredPromptJobs(t, dir, "imports: [prompt.md]\n---\nReport the release.\n")
	})
}

func checkDeferredPromptJobs(t *testing.T, dir, suffix string) {
	t.Helper()
	source := `---
on: workflow_dispatch
engine: copilot
safe-outputs:
  create-issue:
jobs:
  release:
    needs: activation
    runs-on: ubuntu-latest
    outputs:
      release_id: ${{ steps.release.outputs.id }}
    steps:
      - id: release
        run: echo "id=123" >> "$GITHUB_OUTPUT"
` + suffix
	path := filepath.Join(dir, "release.md")
	require.NoError(t, os.WriteFile(path, []byte(source), 0o600))
	compiler := NewFileCompiler(CompilerOptions{Quiet: true})
	data, err := compiler.ParseWorkflowFile(path)
	require.NoError(t, err)
	require.NoError(t, compiler.CompileWorkflowData(data, path))
	content, err := os.ReadFile(filepath.Join(dir, "release.lock.yml"))
	require.NoError(t, err)
	var document struct {
		Jobs map[string]struct {
			Needs any `yaml:"needs"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(content, &document))
	assert.NotContains(t, document.Jobs["activation"].Needs, "release")
	const result = "GH_AW_DEFERRED_1BB5A73FB422BC4B"
	const id = "GH_AW_DEFERRED_FDC3B57685CC7919"
	const env = "          " + result + ": ${{ needs.release.result }}\n" +
		"          " + id + ": ${{ needs.release.outputs.release_id }}\n"
	lock := string(content)
	activation := extractJobSection(lock, "activation")
	assert.Contains(t, activation, "__"+result+"__")
	assert.Contains(t, activation, "__"+id+"__")
	assert.NotContains(t, activation, "${{ needs.release.outputs.release_id }}")
	for _, job := range []string{"agent", "detection"} {
		assert.Contains(t, document.Jobs[job].Needs, "release")
		assert.Contains(t, extractJobSection(lock, job), env)
	}
	assert.Equal(t, 2, strings.Count(lock, env), "agent and detection use the same ordered bindings")
	assert.Contains(t, lock, `prepare_detection_inputs.sh" "${RUNNER_TEMP}/gh-aw-detection-activation" "/tmp/gh-aw" `+result+" "+id+"\n")
}
