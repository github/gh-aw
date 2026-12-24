//go:build !integration

package workflow

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/goccy/go-yaml"
	"github.com/stretchr/testify/require"
)

func importsResultFromJobJSONLines(t *testing.T, lines string) *parser.ImportsResult {
	t.Helper()
	var yamls []parser.ImportedYAMLWorkflow
	for i, raw := range strings.Split(lines, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "{}" {
			continue
		}
		var jobs map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &jobs))
		yamls = append(yamls, parser.ImportedYAMLWorkflow{
			Path:     fmt.Sprintf("import-%d.yml", i+1),
			Sequence: i + 1,
			Jobs:     jobs,
		})
	}
	return &parser.ImportsResult{YAMLWorkflowImports: yamls}
}

func TestMergeJobsFromYAMLImports_Outputs(t *testing.T) {
	tests := []struct {
		name     string
		mainJobs map[string]any
		imports  string
		want     map[string]any
	}{
		{
			name:    "imported job only",
			imports: `{"build":{"outputs":{"imported":"imported"}}}`,
			want:    map[string]any{"imported": "imported"},
		},
		{
			name:     "main job without outputs",
			mainJobs: map[string]any{"build": map[string]any{"runs-on": "ubuntu-latest"}},
			imports:  `{"build":{"outputs":{"imported":"imported"}}}`,
			want:     map[string]any{"imported": "imported"},
		},
		{
			name: "main outputs take precedence",
			mainJobs: map[string]any{"build": map[string]any{
				"outputs": map[string]any{"main": "main", "shared": ""},
			}},
			imports: `{"build":{"outputs":{"imported":"imported","shared":"imported"}}}`,
			want:    map[string]any{"main": "main", "imported": "imported", "shared": ""},
		},
		{
			name:     "empty main outputs",
			mainJobs: map[string]any{"build": map[string]any{"outputs": map[string]any{}}},
			imports:  `{"build":{"outputs":{"imported":"imported"}}}`,
			want:     map[string]any{"imported": "imported"},
		},
		{
			name:     "null main outputs",
			mainJobs: map[string]any{"build": map[string]any{"outputs": nil}},
			imports:  `{"build":{"outputs":{"imported":"imported"}}}`,
			want:     map[string]any{"imported": "imported"},
		},
		{
			name:     "null imported outputs",
			mainJobs: map[string]any{"build": map[string]any{"outputs": map[string]any{"main": "main"}}},
			imports:  `{"build":{"outputs":null}}`,
			want:     map[string]any{"main": "main"},
		},
		{
			name:     "main outputs only",
			mainJobs: map[string]any{"build": map[string]any{"outputs": map[string]any{"main": "main"}}},
			imports:  `{"build":{"runs-on":"macos-latest"}}`,
			want:     map[string]any{"main": "main"},
		},
		{
			name: "multiple imports without main",
			imports: `{"build":{"outputs":{"first":"first","shared":"first"}}}
{"build":{"outputs":{"second":"second","shared":"second"}}}`,
			want: map[string]any{"first": "first", "second": "second", "shared": "second"},
		},
		{
			name: "null first import outputs",
			imports: `{"build":{"outputs":null}}
{"build":{"outputs":{"second":"second"}}}`,
			want: map[string]any{"second": "second"},
		},
		{
			name: "null later import outputs",
			imports: `{"build":{"outputs":{"first":"first"}}}
{"build":{"outputs":null}}`,
			want: map[string]any{"first": "first"},
		},
		{
			name:     "multiple imports with main",
			mainJobs: map[string]any{"build": map[string]any{"outputs": map[string]any{"main": "main", "shared": "main"}}},
			imports: `{"build":{"outputs":{"first":"first","shared":"first"}}}
{"build":{"outputs":{"second":"second","shared":"second"}}}`,
			want: map[string]any{"first": "first", "second": "second", "main": "main", "shared": "main"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			original, err := json.Marshal(tt.mainJobs)
			require.NoError(t, err)

			result, err := (&Compiler{}).mergeJobsFromImports(tt.mainJobs, importsResultFromJobJSONLines(t, tt.imports))
			require.NoError(t, err)
			require.Equal(t, tt.want, result["build"].(map[string]any)["outputs"])

			after, err := json.Marshal(tt.mainJobs)
			require.NoError(t, err)
			require.JSONEq(t, string(original), string(after), "main job must not be mutated")
		})
	}
}

func TestMergeJobOutputField_YAMLValues(t *testing.T) {
	for _, tt := range []struct {
		name string
		yaml string
		ok   bool
	}{
		{name: "absent", yaml: "{}\n", ok: true},
		{name: "null", yaml: "outputs: null\n", ok: true},
		{name: "empty declaration", yaml: "outputs:\n", ok: true},
		{name: "empty mapping", yaml: "outputs: {}\n", ok: true},
		{name: "invalid string", yaml: "outputs: invalid\n"},
		{name: "invalid boolean", yaml: "outputs: false\n"},
		{name: "invalid sequence", yaml: "outputs: []\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var job map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(tt.yaml), &job))
			outputsJob := map[string]any{"outputs": map[string]any{"value": "value"}}
			for _, jobs := range [][2]any{{job, outputsJob}, {outputsJob, job}} {
				outputs, ok := mergeJobOutputField(jobs[0], jobs[1])
				require.Equal(t, tt.ok, ok)
				if tt.ok {
					require.Equal(t, map[string]any{"value": "value"}, outputs)
				} else {
					require.Nil(t, outputs)
				}
			}
		})
	}
}

func TestMergeJobImportFields_OutputsDoNotMutateInputs(t *testing.T) {
	mainOutputs := map[string]any{"main": "main", "shared": "main"}
	importedOutputs := map[string]any{"imported": "imported", "shared": "imported"}
	mainJob := map[string]any{"outputs": mainOutputs, "runs-on": "ubuntu-latest"}
	importedJob := map[string]any{"outputs": importedOutputs, "runs-on": "macos-latest"}

	merged, ok := mergeJobImportFields("build", mainJob, importedJob)
	require.True(t, ok)
	require.Equal(t, "ubuntu-latest", merged["runs-on"])
	merged["outputs"].(map[string]any)["shared"] = "changed"
	require.Equal(t, map[string]any{"main": "main", "shared": "main"}, mainOutputs)
	require.Equal(t, map[string]any{"imported": "imported", "shared": "imported"}, importedOutputs)
}

func TestMergeJobsFromYAMLImports_OutputsPreserveImportedJob(t *testing.T) {
	for _, laterConfig := range []string{
		`{"build":{"outputs":{"second":"second"}}}`,
		`{"build":{"runs-on":"macos-latest","steps":[{"run":"echo second"}],"outputs":{"second":"second"}}}`,
	} {
		t.Run(laterConfig, func(t *testing.T) {
			imports := `{"build":{"runs-on":"ubuntu-latest","steps":[{"run":"echo first"}],"outputs":{"first":"first"}}}` + "\n" + laterConfig
			result, err := (&Compiler{}).mergeJobsFromImports(nil, importsResultFromJobJSONLines(t, imports))
			require.NoError(t, err)
			job := result["build"].(map[string]any)
			require.Equal(t, "ubuntu-latest", job["runs-on"])
			require.Equal(t, []any{map[string]any{"run": "echo first"}}, job["steps"])
			require.Equal(t, map[string]any{"first": "first", "second": "second"}, job["outputs"])
		})
	}
}

func TestMergeJobsFromYAMLImports_OutputBodyPrecedence(t *testing.T) {
	first := map[string]any{
		"runs-on": "ubuntu-latest",
		"env":     map[string]any{"SOURCE": "first"},
		"needs":   []any{"prepare"},
		"steps":   []any{map[string]any{"id": "first", "run": "echo first"}},
		"outputs": map[string]any{"first": "first"},
	}
	for _, tt := range []struct {
		name        string
		injected    bool
		later       map[string]any
		laterBody   bool
		wantOutputs map[string]any
	}{
		{
			name:        "later nonstep fields do not change existing precedence",
			later:       map[string]any{"runs-on": "macos-latest", "env": map[string]any{"SOURCE": "second"}, "needs": []any{"other"}, "outputs": map[string]any{"second": "second"}},
			wantOutputs: map[string]any{"first": "first", "second": "second"},
		},
		{
			name:        "earlier pre-steps and later output-only preserve full job",
			injected:    true,
			later:       map[string]any{"outputs": map[string]any{"second": "second"}},
			wantOutputs: map[string]any{"first": "first", "second": "second"},
		},
		{
			name:        "earlier pre-steps and null output-only preserve full job",
			injected:    true,
			later:       map[string]any{"outputs": nil},
			wantOutputs: map[string]any{"first": "first"},
		},
		{
			name:        "injected merge retains existing later body precedence",
			injected:    true,
			later:       map[string]any{"runs-on": "macos-latest", "outputs": map[string]any{"second": "second"}},
			laterBody:   true,
			wantOutputs: map[string]any{"first": "first", "second": "second"},
		},
		{
			name:        "non-output later contribution retains existing later body precedence",
			injected:    true,
			later:       map[string]any{"runs-on": "macos-latest"},
			laterBody:   true,
			wantOutputs: map[string]any{"first": "first"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			earlier := maps.Clone(first)
			if tt.injected {
				earlier["pre-steps"] = []any{map[string]any{"id": "setup", "run": "echo setup"}}
			}
			before, err := json.Marshal(earlier)
			require.NoError(t, err)
			firstJSON, err := json.Marshal(map[string]any{"build": earlier})
			require.NoError(t, err)
			laterJSON, err := json.Marshal(map[string]any{"build": tt.later})
			require.NoError(t, err)
			result, err := (&Compiler{}).mergeJobsFromImports(nil, importsResultFromJobJSONLines(t, string(firstJSON)+"\n"+string(laterJSON)))
			require.NoError(t, err)
			job := result["build"].(map[string]any)
			require.Equal(t, tt.wantOutputs, job["outputs"])
			if tt.laterBody {
				require.Equal(t, "macos-latest", job["runs-on"])
				require.NotContains(t, job, "env")
				require.NotContains(t, job, "needs")
				require.NotContains(t, job, "steps")
			} else {
				for _, field := range []string{"runs-on", "env", "needs", "steps"} {
					require.Equal(t, earlier[field], job[field], field)
				}
			}
			require.Equal(t, earlier["pre-steps"], job["pre-steps"])
			after, err := json.Marshal(earlier)
			require.NoError(t, err)
			require.JSONEq(t, string(before), string(after))
		})
	}
}

func TestMergeJobsFromYAMLImports_MainFieldsWin(t *testing.T) {
	main := map[string]any{
		"runs-on": "ubuntu-latest",
		"env":     map[string]any{"SOURCE": "main"},
		"needs":   []any{"prepare"},
		"steps":   []any{map[string]any{"id": "main", "run": "echo main"}},
		"outputs": map[string]any{"result": "${{ steps.main.outputs.value }}"},
	}
	imports := `{"build":{"runs-on":"macos-latest","env":{"SOURCE":"imported"},"needs":["other"],"steps":[{"id":"imported","run":"echo imported"}],"outputs":{"result":"${{ steps.imported.outputs.value }}","extra":"extra"}}}`
	result, err := (&Compiler{}).mergeJobsFromImports(map[string]any{"build": main}, importsResultFromJobJSONLines(t, imports))
	require.NoError(t, err)
	job := result["build"].(map[string]any)
	for _, field := range []string{"runs-on", "env", "needs", "steps"} {
		require.Equal(t, main[field], job[field], field)
	}
	require.Equal(t, map[string]any{
		"result": "${{ steps.main.outputs.value }}",
		"extra":  "extra",
	}, job["outputs"])
}

func TestMergeJobsFromYAMLImports_DiscardedOutputSteps(t *testing.T) {
	for _, tt := range []struct {
		name     string
		mainJobs map[string]any
		imports  string
		wantErr  string
	}{
		{
			name: "later conflict references discarded regular step",
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}],"outputs":{"result":"${{ steps.a.outputs.value }}"}}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"result":"${{ steps.b.outputs.value }}"}}}`,
			wantErr: `jobs.build.outputs.result references discarded regular step "b"`,
		},
		{
			name: "distinct later output references discarded step with bracket syntax",
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}],"outputs":{"first":"${{ steps.a.outputs.value }}"}}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"second":"${{ steps['b'].outputs.value }}"}}}`,
			wantErr: `jobs.build.outputs.second references discarded regular step "b"`,
		},
		{
			name: "injected merge discards earlier regular body",
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}],"pre-steps":[{"run":"echo setup"}],"outputs":{"first":"${{ steps.a.outputs.value }}"}}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"second":"${{ steps.b.outputs.value }}"}}}`,
			wantErr: `jobs.build.outputs.first references discarded regular step "a"`,
		},
		{
			name: "main job discards imported regular body",
			mainJobs: map[string]any{"build": map[string]any{
				"steps": []any{map[string]any{"id": "main", "run": "echo main"}},
			}},
			imports: `{"build":{"steps":[{"id":"imported","run":"echo imported"}],"outputs":{"result":"${{ steps.imported.outputs.value }}"}}}`,
			wantErr: `jobs.build.outputs.result references discarded regular step "imported"`,
		},
		{
			name: "main output override removes unsafe intermediate conflict",
			mainJobs: map[string]any{"build": map[string]any{
				"outputs": map[string]any{"result": "main"},
			}},
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}],"outputs":{"result":"${{ steps.a.outputs.value }}"}}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"result":"${{ steps.b.outputs.value }}"}}}`,
		},
		{
			name: "retained regular producer with same ID remains valid",
			imports: `{"build":{"steps":[{"id":"a","run":"echo first"}],"outputs":{"result":"first"}}}
{"build":{"steps":[{"id":"a","run":"echo second"}],"outputs":{"result":"${{ steps.a.outputs.value }}"}}}`,
		},
		{
			name: "retained injected producer supports later output",
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}],"pre-steps":[{"id":"b","run":"echo setup"}],"outputs":{"first":"${{ steps.a.outputs.value }}"}}}
{"build":{"outputs":{"second":"${{ steps.b.outputs.value }}"}}}`,
		},
		{
			name: "main injected producer resolves discarded import producer",
			mainJobs: map[string]any{"build": map[string]any{
				"setup-steps": []any{map[string]any{"id": "b", "run": "echo b"}},
			}},
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}],"outputs":{"result":"first"}}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"result":"${{ STEPS['B'].outputs.value }}"}}}`,
		},
		{
			name: "activation regular steps are concatenated",
			imports: `{"activation":{"steps":[{"id":"a","run":"echo a"}],"outputs":{"first":"${{ steps.a.outputs.value }}"}}}
{"activation":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"second":"${{ steps.b.outputs.value }}"}}}`,
		},
		{
			name: "quoted step syntax is not a reference",
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}]}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"result":"${{ 'steps.b.outputs.value' }}"}}}`,
		},
		{
			name: "unrelated preexisting missing reference is outside merge validation",
			imports: `{"build":{"steps":[{"id":"a","run":"echo a"}]}}
{"build":{"steps":[{"id":"b","run":"echo b"}],"outputs":{"result":"${{ steps.unknown.outputs.value }}"}}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result, err := (&Compiler{}).mergeJobsFromImports(tt.mainJobs, importsResultFromJobJSONLines(t, tt.imports))
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.ErrorContains(t, err, "pre-steps")
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				require.NotEmpty(t, result)
			}
		})
	}
}

func TestImportedJobOutputsRejectDiscardedProducer(t *testing.T) {
	dir := testutil.TempDir(t, "discarded-output-producer")
	for _, id := range []string{"a", "b"} {
		component := fmt.Sprintf(`---
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - id: %s
        run: echo "value=%s" >> "$GITHUB_OUTPUT"
    outputs:
      result: ${{ steps.%s.outputs.value }}
---
`, id, id, id)
		require.NoError(t, os.WriteFile(filepath.Join(dir, id+".md"), []byte(component), 0o644))
	}
	workflow := `---
on: workflow_dispatch
engine: copilot
strict: false
permissions:
  contents: read
imports:
  - ./a.md
  - ./b.md
---
Test discarded output producer.
`
	path := filepath.Join(dir, "workflow.md")
	require.NoError(t, os.WriteFile(path, []byte(workflow), 0o644))
	err := NewCompiler().CompileWorkflow(path)
	require.ErrorContains(t, err, `jobs.build.outputs.result references discarded regular step "b"`)
	require.NoFileExists(t, filepath.Join(dir, "workflow.lock.yml"))
}

func TestImportedJobOutputsCompile(t *testing.T) {
	for _, jobName := range []string{"build", "pre_activation"} {
		t.Run(jobName, func(t *testing.T) {
			tmpDir := testutil.TempDir(t, "imported-job-outputs")
			for _, name := range []string{"first", "second"} {
				component := fmt.Sprintf(`---
jobs:
  %s:
    outputs:
      %s: ${{ steps.%s.outputs.value }}
      shared: %s
    pre-steps:
      - id: %s
        run: echo "value=%s" >> "$GITHUB_OUTPUT"
---
`, jobName, name, name, name, name, name)
				require.NoError(t, os.WriteFile(filepath.Join(tmpDir, name+".md"), []byte(component), 0o644))
			}
			customJobFields := ""
			if jobName == "build" {
				customJobFields = "    runs-on: ubuntu-latest\n"
			}
			workflow := fmt.Sprintf(`---
on: workflow_dispatch
engine: copilot
strict: false
permissions:
  contents: read
imports:
  - ./first.md
  - ./second.md
jobs:
  %s:
%s    outputs:
      main: ${{ steps.main.outputs.value }}
      shared: main
    pre-steps:
      - id: main
        run: echo "value=main" >> "$GITHUB_OUTPUT"
---
Test imported job outputs.
`, jobName, customJobFields)
			workflowPath := filepath.Join(tmpDir, "workflow.md")
			require.NoError(t, os.WriteFile(workflowPath, []byte(workflow), 0o644))
			require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
			lockContent, err := os.ReadFile(filepath.Join(tmpDir, "workflow.lock.yml"))
			require.NoError(t, err)
			var compiled struct {
				Jobs map[string]struct {
					Outputs map[string]string `yaml:"outputs"`
					Steps   []map[string]any  `yaml:"steps"`
				} `yaml:"jobs"`
			}
			require.NoError(t, yaml.Unmarshal(lockContent, &compiled))
			job := compiled.Jobs[jobName]
			for _, name := range []string{"first", "second", "main"} {
				require.Equal(t, "${{ steps."+name+".outputs.value }}", job.Outputs[name])
			}
			require.Equal(t, "main", job.Outputs["shared"])
			var stepIDs []string
			for _, step := range job.Steps {
				if id, ok := step["id"].(string); ok && (id == "first" || id == "second" || id == "main") {
					stepIDs = append(stepIDs, id)
				}
			}
			require.Equal(t, []string{"first", "second", "main"}, stepIDs)
		})
	}
}

// TestMergeJobsFromImports_MultipleImportsPreserveOrder ensures that when
// more than one import defines the same built-in job (e.g. jobs.activation),
// their injected step fields are accumulated in import declaration order
// before the main workflow's steps are appended, rather than being reversed.
func TestMergeJobsFromImports_MultipleImportsPreserveOrder(t *testing.T) {
	c := &Compiler{}

	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:     "first.md",
				Sequence: 1,
				Frontmatter: map[string]any{
					"jobs": map[string]any{
						"activation": map[string]any{
							"steps": []any{
								map[string]any{"name": "step-A"},
							},
						},
					},
				},
			},
			{
				Path:     "third.md",
				Sequence: 3,
				Frontmatter: map[string]any{
					"jobs": map[string]any{
						"activation": map[string]any{
							"steps": []any{
								map[string]any{"name": "step-C"},
							},
						},
					},
				},
			},
		},
		YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
			{
				Path:     "second.yml",
				Sequence: 2,
				Jobs: map[string]any{
					"activation": map[string]any{
						"steps": []any{
							map[string]any{"name": "step-B"},
						},
					},
				},
			},
		},
	}

	mainJobs := map[string]any{
		"activation": map[string]any{
			"steps": []any{
				map[string]any{"name": "step-main"},
			},
		},
	}

	result, err := c.mergeJobsFromImports(mainJobs, importsResult)
	require.NoError(t, err)

	activationJob, ok := result["activation"].(map[string]any)
	require.True(t, ok, "expected activation job in merged result")

	stepsAny, ok := activationJob["steps"].([]any)
	require.True(t, ok, "expected steps field on activation job")
	require.Len(t, stepsAny, 4)

	var names []string
	for _, s := range stepsAny {
		stepMap, ok := s.(map[string]any)
		require.True(t, ok)
		name, ok := stepMap["name"].(string)
		require.True(t, ok)
		names = append(names, name)
	}

	require.Equal(t, []string{"step-A", "step-B", "step-C", "step-main"}, names)
}

func TestProcessAndMergeServices_CrossFormatAndDuplicateHandling(t *testing.T) {
	t.Run("merges non-conflicting Markdown and YAML services with main precedence", func(t *testing.T) {
		compiler := NewCompiler()
		frontmatter := map[string]any{
			"services": map[string]any{
				"main_only": map[string]any{"image": "nginx:1.27"},
				"cache":     map[string]any{"image": "redis:7"},
			},
		}
		importsResult := &parser.ImportsResult{
			YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
				{
					Path:     "first.yml",
					Sequence: 1,
					Services: map[string]any{
						"db_postgres": map[string]any{"image": "postgres:16"},
						"cache":       map[string]any{"image": "redis:5"},
					},
				},
			},
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path:     "second.md",
					Sequence: 2,
					Frontmatter: map[string]any{
						"services": map[string]any{
							"search": map[string]any{"image": "opensearch:2"},
						},
					},
				},
			},
		}

		services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)
		require.Contains(t, renderedSetting(t, "services", services), "postgres:16")
		require.Contains(t, renderedSetting(t, "services", services), "opensearch:2")
		require.Contains(t, renderedSetting(t, "services", services), "redis:7")
		require.NotContains(t, renderedSetting(t, "services", services), "redis:5")
		require.Contains(t, renderedSetting(t, "services", services), "nginx:1.27")
		// Main frontmatter services map must not be mutated.
		require.Len(t, frontmatter["services"].(map[string]any), 2)
	})

	t.Run("duplicate service ID across Markdown imports preserves legacy conflict handling", func(t *testing.T) {
		compiler := NewCompiler()
		frontmatter := map[string]any{
			"services": map[string]any{
				"main_svc": map[string]any{"image": "nginx:1.27"},
			},
		}
		importsResult := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path:     "first.md",
					Sequence: 1,
					Frontmatter: map[string]any{
						"services": map[string]any{
							"postgres": map[string]any{"image": "postgres:14"},
							"redis":    map[string]any{"image": "redis:6"},
						},
					},
				},
				{
					Path:     "second.md",
					Sequence: 2,
					Frontmatter: map[string]any{
						"services": map[string]any{
							"postgres": map[string]any{"image": "postgres:16"},
						},
					},
				},
			},
		}

		services, _ := processAndMergeServices(&compiler.report, frontmatter, importsResult)
		require.Contains(t, renderedSetting(t, "services", services), "nginx:1.27")
		require.NotContains(t, renderedSetting(t, "services", services), "postgres:14")
		require.NotContains(t, renderedSetting(t, "services", services), "postgres:16")
		require.NotContains(t, renderedSetting(t, "services", services), "redis:6")
	})

	t.Run("duplicate service ID across Markdown and YAML imports preserves legacy conflict handling", func(t *testing.T) {
		compiler := NewCompiler()
		importsResult := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path:     "first.md",
					Sequence: 1,
					Frontmatter: map[string]any{
						"services": map[string]any{
							"db_postgres": map[string]any{"image": "postgres:14"},
						},
					},
				},
			},
			YAMLWorkflowImports: []parser.ImportedYAMLWorkflow{
				{
					Path:     "second.yml",
					Sequence: 2,
					Services: map[string]any{
						"db_postgres": map[string]any{"image": "postgres:16"},
					},
				},
			},
		}

		services, _ := processAndMergeServices(&compiler.report, map[string]any{}, importsResult)
		require.Empty(t, services)
	})
}

func TestExtractCustomJobConcurrency_DoesNotMutateImportedFrontmatter(t *testing.T) {
	concurrencyMap := map[string]any{"group": "custom-group"}
	importedJob := map[string]any{
		"runs-on":     "ubuntu-latest",
		"concurrency": concurrencyMap,
		"steps":       []any{map[string]any{"run": "echo ok"}},
	}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path:     "shared.md",
				Sequence: 1,
				Frontmatter: map[string]any{
					"jobs": map[string]any{"worker": importedJob},
				},
			},
		},
	}

	compiler := NewCompiler()
	merged, err := compiler.mergeJobsFromImports(nil, importsResult)
	require.NoError(t, err)

	job := &Job{Name: "worker"}
	require.NoError(t, extractCustomJobConcurrency(job, "worker", merged["worker"].(map[string]any)))
	require.Contains(t, renderedSetting(t, "concurrency", job.Concurrency), "cancel-in-progress: false")
	_, mutated := concurrencyMap["cancel-in-progress"]
	require.False(t, mutated, "extractCustomJobConcurrency must not mutate parser-owned concurrency map")
}

func TestMixedMarkdownAndYAMLJobsAndServicesCompile(t *testing.T) {
	tmpDir := testutil.TempDir(t, "mixed-md-yaml-jobs-services")

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "md-first.md"), []byte(`---
jobs:
  md_job:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 1
  activation:
    steps:
      - id: act_first
        run: echo first
services:
  md_redis:
    image: redis:7
---
Markdown first.
`), 0o644))

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "yaml-second.yml"), []byte(`name: Imported YAML Workflow
on: workflow_dispatch
jobs:
  yaml_job:
    runs-on: ubuntu-latest
    services:
      postgres:
        image: postgres:16
        ports:
          - 5432:5432
    steps:
      - uses: actions/checkout@v7
        with:
          fetch-depth: 1
  activation:
    steps:
      - id: act_second
        run: echo second
`), 0o644))

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "md-third.md"), []byte(`---
jobs:
  activation:
    steps:
      - id: act_third
        run: echo third
---
Markdown third.
`), 0o644))

	workflowPath := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
strict: false
sandbox:
  agent:
    runtime: docker-sudo-iptables
permissions:
  contents: read
imports:
  - ./md-first.md
  - ./yaml-second.yml
  - ./md-third.md
jobs:
  activation:
    steps:
      - id: act_main
        run: echo main
---
Mixed Markdown and YAML jobs and services workflow.
`), 0o644))

	require.NoError(t, NewCompiler().CompileWorkflow(workflowPath))
	lockContent, err := os.ReadFile(filepath.Join(tmpDir, "main.lock.yml"))
	require.NoError(t, err)

	var compiled struct {
		Jobs map[string]struct {
			Services map[string]any   `yaml:"services"`
			Steps    []map[string]any `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(lockContent, &compiled))

	require.Contains(t, compiled.Jobs, "md_job")
	require.Contains(t, compiled.Jobs, "yaml_job")
	for _, name := range []string{"md_job", "yaml_job"} {
		var fetchDepths []any
		for _, step := range compiled.Jobs[name].Steps {
			if uses, ok := step["uses"].(string); ok && strings.HasPrefix(uses, "actions/checkout@") {
				inputs, ok := step["with"].(map[string]any)
				require.True(t, ok, name)
				fetchDepths = append(fetchDepths, inputs["fetch-depth"])
			}
		}
		require.Equal(t, []any{uint64(1)}, fetchDepths, name)
	}

	// Agent job receives merged services from both Markdown and YAML imports.
	agentServices := compiled.Jobs["agent"].Services
	require.Contains(t, agentServices, "md_redis")
	require.Contains(t, agentServices, "yaml_job_postgres")

	// Activation steps preserve exact cross-format BFS encounter order before main.
	var stepIDs []string
	for _, step := range compiled.Jobs["activation"].Steps {
		if id, ok := step["id"].(string); ok && strings.HasPrefix(id, "act_") {
			stepIDs = append(stepIDs, id)
		}
	}
	require.Equal(t, []string{"act_first", "act_second", "act_third", "act_main"}, stepIDs)
}

func TestImportedYAMLJobRejectsOverflowedTimeout(t *testing.T) {
	tmpDir := testutil.TempDir(t, "imported-yaml-job-timeout")
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "worker.yml"), []byte(`name: Imported worker
on: workflow_dispatch
jobs:
  worker:
    runs-on: ubuntu-latest
    timeout-minutes: 9223372036854775808
    steps:
      - run: echo worker
`), 0o644))

	workflowPath := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(workflowPath, []byte(`---
on: workflow_dispatch
engine: copilot
permissions:
  contents: read
imports:
  - ./worker.yml
---
Import a worker with an out-of-range timeout.
`), 0o644))

	require.ErrorContains(t, NewCompiler().CompileWorkflow(workflowPath), "job 'worker' timeout-minutes must be a positive integer, got 9223372036854775808")
}
