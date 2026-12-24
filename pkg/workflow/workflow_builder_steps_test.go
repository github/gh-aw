//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
)

func TestSourceActionFailuresStayWithSourceDuringBuild(t *testing.T) {
	c := NewAuthorizationVerificationCompiler(t.TempDir())
	build := &WorkflowData{}
	run := c.testBuild(t, build, c.inputsFor(c.split, "build.md"))
	registry := c.engineRegistry
	_, err := c.ResolveEffectiveEngineConfig("---\nengine: copilot\n---\n", "inspect.md")
	require.NoError(t, err)
	require.Same(t, registry, c.engineRegistry)

	source := &WorkflowData{}
	frontmatter := map[string]any{
		"pre-steps": []any{map[string]any{"uses": "unknown-org/source-action@v1"}},
	}
	_, err = c.mergeAgentSection(stepBuildContext(frontmatter, nil), source, "pre-steps")
	require.NoError(t, err)
	require.Empty(t, source.Document.UnresolvedActions)
	require.Len(t, c.sourceFailures, 1)
	assert.Equal(t, "unknown-org/source-action", c.sourceFailures[0].Repo)
	assert.Empty(t, run.buildCompileResult(build.Document.UnresolvedActions).ActionResolutionFailures)
}

func TestProcessAndMergeMainTerminalLiteral(t *testing.T) {
	const script = "# setup\nnode --version\n"
	input := map[string]any{"run": script}
	data := &WorkflowData{}
	ctx := stepBuildContext(map[string]any{"steps": []any{input, input}}, &parser.ImportsResult{})
	steps, err := NewCompiler().mergeAgentSection(ctx, data, "steps")
	require.NoError(t, err)
	require.Equal(t, script, steps[0]["run"])
	require.Equal(t, "# setup\nnode --version", steps[1]["run"])
	require.Equal(t, script, input["run"])
}

func TestProcessAndMergeAgentSectionSource(t *testing.T) {
	imports := &parser.ImportsResult{Frontmatters: []parser.ImportedFrontmatter{
		{Path: "empty.md", Frontmatter: map[string]any{"steps": []any{}}},
		{Path: "broken.md", Frontmatter: map[string]any{"post-steps": []any{"bad"}}},
	}}
	data := &WorkflowData{}
	ctx := stepBuildContext(nil, imports)
	c := NewCompiler()
	steps, err := c.mergeAgentSection(ctx, data, "steps")
	require.NoError(t, err)
	require.NotNil(t, steps)
	require.Empty(t, steps)
	result, err := c.resolveAgentSteps(ctx, data)
	require.Nil(t, result)
	require.Nil(t, data.Steps)
	require.ErrorContains(t, err, "broken.md")
	require.ErrorContains(t, err, "post-steps")
	require.Nil(t, data.PostSteps)

}

func TestProcessAndMergePreStepSections(t *testing.T) {
	for _, section := range []string{"pre-steps", "pre-agent-steps"} {
		t.Run(section, func(t *testing.T) {
			process := func(frontmatter map[string]any, data *WorkflowData, imported any) (stepList, error) {
				compiler := NewCompiler()
				importedFM := map[string]any{
					"pre-steps":       []any{map[string]any{"run": "echo wrong import"}},
					"pre-agent-steps": []any{map[string]any{"run": "echo wrong import"}},
				}
				if imported == nil {
					delete(importedFM, section)
				} else {
					importedFM[section] = imported
				}
				imports := &parser.ImportsResult{
					Frontmatters: []parser.ImportedFrontmatter{
						{Path: "shared.md", Frontmatter: importedFM},
					},
				}
				ctx := stepBuildContext(frontmatter, imports)
				return compiler.mergeAgentSection(ctx, data, section)
			}
			t.Run("merge and pin both sources", func(t *testing.T) {
				data := &WorkflowData{}
				latest, ok := getLatestActionPinByRepo("actions/checkout")
				require.True(t, ok)
				action := "actions/checkout@" + latest.Version
				frontmatter := map[string]any{
					section: []any{
						map[string]any{
							"id": "main", "uses": action,
							"if":                "${{ success() }}",
							"with":              map[string]any{"fetch-depth": 0},
							"env":               map[string]any{"MODE": "main"},
							"continue-on-error": true, "timeout-minutes": 3,
						},
						map[string]any{"id": "script", "run": "echo first\necho second\n", "shell": "bash"},
					},
				}
				merged, err := process(frontmatter, data, []any{map[string]any{"id": "imported", "uses": action}})
				require.NoError(t, err)
				result := testSection(t, section, merged)
				pin, err := getActionPinWithData("actions/checkout", latest.Version, data)
				require.NoError(t, err)
				require.Regexp(t, `^actions/checkout@[0-9a-f]{40} # `, pin)
				assert.Contains(t, result, "uses: "+pin+"\n", "version comment must remain unquoted")

				var wrapper map[string][]map[string]any
				require.NoError(t, yaml.Unmarshal([]byte(result), &wrapper))
				require.Len(t, wrapper, 1)
				steps := wrapper[section]
				require.Len(t, steps, 3)
				assert.Equal(t, "imported", steps[0]["id"])
				assert.Equal(t, "main", steps[1]["id"])
				assert.Equal(t, "script", steps[2]["id"])
				assert.Equal(t, pin[:len("actions/checkout@")+40], steps[0]["uses"])
				assert.Equal(t, steps[0]["uses"], steps[1]["uses"])
				assert.NotContains(t, steps[0], "with")
				assert.Equal(t, "${{ success() }}", steps[1]["if"])
				assert.Equal(t, map[string]any{"fetch-depth": uint64(0)}, steps[1]["with"])
				assert.Equal(t, map[string]any{"MODE": "main"}, steps[1]["env"])
				assert.Equal(t, true, steps[1]["continue-on-error"])
				assert.EqualValues(t, 3, steps[1]["timeout-minutes"])
				assert.Equal(t, "echo first\necho second\n", steps[2]["run"])
				assert.Equal(t, "bash", steps[2]["shell"])
			})

			for _, tc := range []struct {
				name     string
				main     any
				imported any
				want     string
			}{
				{name: "absent"},
				{name: "empty lists", main: []any{}, imported: []any{}},
				{name: "import only", imported: []any{map[string]any{"run": "echo imported"}}, want: "echo imported"},
				{name: "main only", main: []any{map[string]any{"run": "echo main"}}, want: "echo main"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					data := &WorkflowData{}
					frontmatter := map[string]any{}
					if tc.main != nil {
						frontmatter[section] = tc.main
					}
					merged, err := process(frontmatter, data, tc.imported)
					require.NoError(t, err)
					if tc.want == "" {
						if tc.main == nil {
							assert.Nil(t, merged)
						} else {
							assert.NotNil(t, merged)
							assert.Empty(t, merged)
						}
					} else {
						assert.Equal(t, fmt.Sprintf("%s:\n- run: %s\n", section, tc.want), testSection(t, section, merged))
					}
				})
			}

			for _, tc := range []struct {
				name     string
				main     []any
				imported any
				wantErr  string
				exact    bool
			}{
				{name: "non-list string import", imported: "invalid: [yaml", wantErr: "imported " + section + " YAML is not recognized"},
				{name: "non-list map import", imported: map[string]any{"run": "echo test"}, wantErr: "imported " + section + " YAML is not recognized"},
				{name: "invalid imported step", imported: []any{"not a step"}, wantErr: "imported " + section + " could not be converted to typed steps"},
				{name: "invalid main step", main: []any{"not a step"}, wantErr: section + " could not be converted to typed steps"},
				{
					name:     "import pin error",
					imported: []any{map[string]any{"uses": "gh-aw-test/unversioned-action"}},
					wantErr:  `imported ` + section + `: unversioned action "gh-aw-test/unversioned-action" has no available pin; add a @ref (e.g. @v1) or include it in action-pins.json in "shared.md"`,
					exact:    true,
				},
				{
					name:    "main pin error",
					main:    []any{map[string]any{"uses": "gh-aw-test/unversioned-action"}},
					wantErr: section + `: unversioned action "gh-aw-test/unversioned-action" has no available pin; add a @ref (e.g. @v1) or include it in action-pins.json`,
					exact:   true,
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					data := &WorkflowData{}
					merged, err := process(map[string]any{section: tc.main}, data, tc.imported)
					require.Error(t, err)
					if tc.exact {
						require.EqualError(t, err, tc.wantErr)
					} else {
						require.ErrorContains(t, err, tc.wantErr)
					}
					assert.Nil(t, merged)
					if tc.imported != nil {
						require.ErrorContains(t, err, "shared.md")
					}
				})
			}
		})
	}
}

func TestSandboxedCopilotSetupStepsAreExpanded(t *testing.T) {
	data := &WorkflowData{}
	imports := &parser.ImportsResult{
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path:                "copilot-setup-steps.yml",
				IsCopilotSetupSteps: true,
				SetupSteps: []any{
					map[string]any{
						"run":        "echo setup",
						"background": false,
						"network":    map[string]any{"allowed": []any{}},
					},
				},
			},
		},
	}
	c := NewCompiler()
	ctx := stepBuildContext(nil, imports)
	result, err := c.resolveAgentSteps(ctx, data)
	require.NoError(t, err)
	data = assembleWorkflow(*data, authoredChoice(data), &resolvedSections{steps: result, triggers: &triggerResult{summary: data.Triggers}, defaults: &resolvedDefaults{tools: data.Tools, outputs: data.SafeOutputs}})
	other := stepBuildContext(nil, imports)
	again, err := c.resolveAgentSteps(other, &WorkflowData{})
	require.NoError(t, err)
	require.Equal(t, data.Steps, again.steps)
	require.Len(t, data.Steps, 1)
	assert.NotContains(t, data.Steps[0], "shell")
	bound, err := bindSandboxedSteps(data.Steps, workflowEngineSettings(data), nil)
	require.NoError(t, err)
	assert.Equal(t, sandboxedRunStepShell(), bound[0]["shell"])
	assert.Equal(t, false, bound[0]["background"])
	assert.NotContains(t, data.Steps[0], "shell")
	assert.NotContains(t, data.Steps[0], "network")
	assert.Equal(t, "steps", data.SandboxedInstallSection)
	assert.Equal(t, 1, data.SandboxedAgentStepCount)
}

func TestSandboxedEnginePrerequisitesFailClosed(t *testing.T) {
	data := &WorkflowData{
		EnginePrerequisites: map[string]enginePrerequisites{
			"detector": {PreAgentSteps: "- run: echo isolated\n  network:\n    allowed: []\n"},
		},
	}
	imports := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared.md",
				Frontmatter: map[string]any{
					"pre-agent-steps": []any{map[string]any{"run": "echo ordinary"}},
				},
			},
		},
	}
	_, err := NewCompiler().resolveAgentSteps(stepBuildContext(nil, imports), data)
	require.ErrorContains(t, err, "engine detector prerequisites pre-agent-steps")
	require.ErrorContains(t, err, "would run without AWF")
}

func TestProcessAndMergeStepOrderings_BFSPreStepsVsDependencyOrderedSteps(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"copilot-setup-steps.yml": `name: Copilot Setup Steps
on: workflow_dispatch
jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    steps:
      - name: STEP-COPILOT
        run: echo copilot
`,
		"base.md": `---
pre-steps:
  - name: PRESTEP-BASE
    run: echo prestep-base
steps:
  - name: STEP-BASE
    run: echo step-base
pre-agent-steps:
  - name: PREAGENT-BASE
    run: echo preagent-base
post-steps:
  - name: POST-BASE
    run: echo post-base
---
`,
		"child.md": `---
imports:
  - base.md
pre-steps:
  - name: PRESTEP-CHILD
    run: echo prestep-child
steps:
  - name: STEP-CHILD
    run: echo step-child
pre-agent-steps:
  - name: PREAGENT-CHILD
    run: echo preagent-child
post-steps:
  - name: POST-CHILD
    run: echo post-child
---
`,
	}
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}

	frontmatter := map[string]any{
		"imports": []any{"child.md", "copilot-setup-steps.yml"},
		"pre-steps": []any{
			map[string]any{"name": "PRESTEP-MAIN", "run": "echo prestep-main"},
		},
		"steps": []any{
			map[string]any{"name": "STEP-MAIN", "run": "echo step-main"},
		},
		"pre-agent-steps": []any{
			map[string]any{"name": "PREAGENT-MAIN", "run": "echo preagent-main"},
		},
		"post-steps": []any{
			map[string]any{"name": "POST-MAIN", "run": "echo post-main"},
		},
	}

	importsResult, err := parser.ProcessImportsFromFrontmatterWithSource(frontmatter, dir, nil, "", "")
	require.NoError(t, err)

	compiler := NewCompiler()
	data := &WorkflowData{}
	ctx := stepBuildContext(frontmatter, importsResult)
	result, err := compiler.resolveAgentSteps(ctx, data)
	require.NoError(t, err)
	data = assembleWorkflow(*data, authoredChoice(data), &resolvedSections{steps: result, triggers: &triggerResult{summary: data.Triggers}, defaults: &resolvedDefaults{tools: data.Tools, outputs: data.SafeOutputs}})

	stepNames := func(steps stepList) []string {
		names := make([]string, 0, len(steps))
		for _, step := range steps {
			names = append(names, fmt.Sprint(step["name"]))
		}
		return names
	}

	// pre-steps preserve breadth-first import order (child before base), then main.
	assert.Equal(t, []string{"PRESTEP-CHILD", "PRESTEP-BASE", "PRESTEP-MAIN"}, stepNames(data.PreSteps))
	// steps prepend copilot-setup-steps, then dependency-ordered Markdown imports (base before child), then main.
	assert.Equal(t, []string{"STEP-COPILOT", "STEP-BASE", "STEP-CHILD", "STEP-MAIN"}, stepNames(data.Steps))
	// pre-agent-steps preserve dependency order (base before child), then main.
	assert.Equal(t, []string{"PREAGENT-BASE", "PREAGENT-CHILD", "PREAGENT-MAIN"}, stepNames(data.PreAgentSteps))
	// post-steps put main first, then dependency-ordered Markdown imports (base before child).
	assert.Equal(t, []string{"POST-MAIN", "POST-BASE", "POST-CHILD"}, stepNames(data.PostSteps))
}

func TestProcessAndMergeSteps_AliasResolvedImportPreservesQuotedCondition(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "constants.md"), []byte(`---
constants:
  cmd: &step_cmd "echo aliased"
---
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte(`---
imports:
  - constants.md
steps:
  - name: Gated step
    if: "${{ github.aw.import-inputs.enabled }}"
    run: *step_cmd
---
`), 0o600))

	frontmatter := map[string]any{
		"imports": []any{
			map[string]any{
				"uses": "shared.md",
				"with": map[string]any{"enabled": "false"},
			},
		},
	}

	importsResult, err := parser.ProcessImportsFromFrontmatterWithSource(frontmatter, dir, nil, "", "")
	require.NoError(t, err)

	data := &WorkflowData{}
	result, err := NewCompiler().resolveAgentSteps(stepBuildContext(frontmatter, importsResult), data)
	require.NoError(t, err)
	data = assembleWorkflow(*data, authoredChoice(data), &resolvedSections{steps: result, triggers: &triggerResult{summary: data.Triggers}, defaults: &resolvedDefaults{tools: data.Tools, outputs: data.SafeOutputs}})

	require.Len(t, data.Steps, 1)
	assert.Equal(t, "Gated step", data.Steps[0]["name"])
	assert.Equal(t, "echo aliased", data.Steps[0]["run"])
	assert.Equal(t, "false", data.Steps[0]["if"], "quoted step condition must remain a string after alias resolution")
}
