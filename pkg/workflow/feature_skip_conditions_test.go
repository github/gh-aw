//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/stringutil"
	"github.com/github/gh-aw/pkg/testutil"
	"github.com/github/gh-aw/pkg/workflow/feature/skipconditions"
	"github.com/github/gh-aw/pkg/workflow/triggers"
)

func TestPreActivationSkipValuesAndOrder(t *testing.T) {
	const query = `is:issue label:"a: b #2"`
	var data WorkflowData
	data.Triggers.SkipConditions = skipconditions.Config{
		IfMatch: &skipconditions.MatchConfig{Query: query, Max: 2},
		Roles:   []string{"admin", "write"},
	}
	steps := skipConditionSteps("actions/github-script@v8", "1.10", "${{ secrets.SEARCH }}", data.Triggers)
	text := strings.Join(testRenderedList(generatedSteps(steps)), "")
	var decoded []struct {
		Env  map[string]string `yaml:"env"`
		With map[string]string `yaml:"with"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(text), &decoded))
	require.Len(t, decoded, 2)
	assert.Equal(t, query, decoded[0].Env["GH_AW_SKIP_QUERY"])
	assert.Equal(t, "1.10", decoded[0].Env["GH_AW_WORKFLOW_NAME"])
	assert.Equal(t, "2", decoded[0].Env["GH_AW_SKIP_MAX_MATCHES"])
	assert.Equal(t, "${{ secrets.SEARCH }}", decoded[0].With["github-token"])
	assert.Equal(t, "admin,write", decoded[1].Env["GH_AW_SKIP_ROLES"])
	assert.Equal(t, "${{ secrets.GITHUB_TOKEN }}", decoded[1].With["github-token"])
}

func TestResolveSkipConditions(t *testing.T) {
	t.Run("merges parse-time settings with ordered imports", func(t *testing.T) {
		data := &WorkflowData{}
		on := map[string]any{
			"skip-if-match": map[string]any{"query": "is:issue", "max": 4, "scope": "none"},
			"skip-roles":    []any{"admin"},
			"skip-bots":     []any{"dependabot[bot]"},
		}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/a.md",
					Frontmatter: map[string]any{
						"on": map[string]any{
							"skip-roles": []any{"admin", "maintain"},
							"skip-bots":  []any{"copilot"},
						},
					},
				},
			},
		}
		var err error
		data.Triggers.SkipConditions, err = resolveSkipConditions(map[string]any{"on": on}, imports)
		require.NoError(t, err)

		assert.Equal(t, &skipconditions.MatchConfig{Query: "is:issue", Max: 4, Scope: "none"}, data.Triggers.SkipConditions.IfMatch)
		assert.Equal(t, []string{"admin", "maintain"}, data.Triggers.SkipConditions.Roles)
		assert.Equal(t, []string{
			"dependabot[bot]",
			"copilot-swe-agent",
			"Copilot",
			"copilot",
			"@app/copilot-swe-agent",
		}, data.Triggers.SkipConditions.Bots)
	})

	t.Run("trigger shape controls imported search gates while always unioning roles and bots", func(t *testing.T) {
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path: "shared/gates.md",
					Frontmatter: map[string]any{
						"on": map[string]any{
							"skip-if-match":    "is:issue is:open label:imported",
							"skip-if-no-match": map[string]any{"query": "is:pr is:open", "min": 2},
							"skip-roles":       []any{"write"},
							"skip-bots":        []any{"renovate[bot]"},
						},
					},
				},
			},
		}

		for _, tc := range []struct {
			name        string
			frontmatter map[string]any

			wantSearchGates bool
		}{
			{
				name:        "absent on inherits search gates",
				frontmatter: map[string]any{"engine": "claude"},

				wantSearchGates: true,
			},
			{
				name:        "mapping on inherits search gates",
				frontmatter: map[string]any{"on": map[string]any{"schedule": "daily"}},

				wantSearchGates: true,
			},
			{
				name:        "scalar on ignores imported search gates",
				frontmatter: map[string]any{"on": "push"},

				wantSearchGates: false,
			},
			{
				name:        "list on ignores imported search gates",
				frontmatter: map[string]any{"on": []any{"push", "pull_request"}},

				wantSearchGates: false,
			},
			{
				name:        "explicit null on ignores imported search gates",
				frontmatter: map[string]any{"on": nil},

				wantSearchGates: false,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				data := &WorkflowData{}
				var err error
				data.Triggers.SkipConditions, err = resolveSkipConditions(tc.frontmatter, imports)
				require.NoError(t, err)

				if tc.wantSearchGates {
					assert.Equal(t, &skipconditions.MatchConfig{Query: "is:issue is:open label:imported", Max: 1}, data.Triggers.SkipConditions.IfMatch)
					assert.Equal(t, &skipconditions.NoMatchConfig{Query: "is:pr is:open", Min: 2}, data.Triggers.SkipConditions.IfNoMatch)
				} else {
					assert.Nil(t, data.Triggers.SkipConditions.IfMatch)
					assert.Nil(t, data.Triggers.SkipConditions.IfNoMatch)
				}
				assert.Equal(t, []string{"write"}, data.Triggers.SkipConditions.Roles)
				assert.Equal(t, []string{"renovate[bot]"}, data.Triggers.SkipConditions.Bots)
				assert.True(t, skipConditionsRequirePreActivationJob(data.Triggers.SkipConditions))
			})
		}
	})

	t.Run("non-mapping on metadata in imported markdown is ignored", func(t *testing.T) {
		data := &WorkflowData{}
		imports := &parser.ImportsResult{
			Frontmatters: []parser.ImportedFrontmatter{
				{
					Path:        "docs/notes.md",
					Frontmatter: map[string]any{"on": true},
				},
			},
		}
		var err error
		data.Triggers.SkipConditions, err = resolveSkipConditions(map[string]any{"on": map[string]any{"push": nil}}, imports)
		require.NoError(t, err)
		assert.Equal(t, skipconditions.Config{}, data.Triggers.SkipConditions)
	})

	t.Run("skip-if-check-failing alone does not require pre_activation job", func(t *testing.T) {
		data := &WorkflowData{
			Triggers: TriggerSummary{
				SkipConditions: skipconditions.Config{
					IfCheckFailing: &skipconditions.CheckFailingConfig{},
				},
			},
		}
		assert.False(t, skipConditionsRequirePreActivationJob(data.Triggers.SkipConditions))

		tmpDir := testutil.TempDir(t, "skip-check-failing-parity")
		workflowFile := filepath.Join(tmpDir, "workflow.md")
		content := "---\non:\n  pull_request:\n    types: [opened]\n  roles: all\n  skip-if-check-failing: true\nengine: claude\n---\n\nCheck failing parity test.\n"
		require.NoError(t, os.WriteFile(workflowFile, []byte(content), 0600))

		c := NewCompiler()
		require.NoError(t, c.CompileWorkflow(workflowFile))

		lockContent, err := os.ReadFile(stringutil.MarkdownToLockFile(workflowFile))
		require.NoError(t, err)
		assert.NotContains(t, string(lockContent), "pre_activation:")
	})

	t.Run("zero-value WorkflowData has no configured skip conditions", func(t *testing.T) {
		data := &WorkflowData{}
		assert.False(t, skipConditionsRequirePreActivationJob(data.Triggers.SkipConditions))
		assert.False(t, hasSkipConditionsSearchGate(data.Triggers.SkipConditions))
		assert.False(t, hasSkipAuthorAssociations(data.Triggers.SkipConditions))
		assert.Nil(t, applySkipConditionsPreActivationPermissions(data.Triggers.SkipConditions, nil))
		assert.Equal(t, "base", applySkipConditionsIfGuard(data.Triggers.SkipConditions, "base"))
	})

	t.Run("imported search gate preserves role-check parity on safe-only triggers", func(t *testing.T) {
		c := NewCompiler()
		frontmatter := map[string]any{
			"on": map[string]any{
				"schedule":          []any{map[string]any{"cron": "0 8 * * *"}},
				"workflow_dispatch": nil,
			},
		}
		data := &WorkflowData{Triggers: triggers.Summarize(frontmatter)}
		data.Triggers.TriggerAccess.Roles = []string{"admin", "maintainer", "write"}
		require.False(t, c.standaloneSteps().needsRoleCheck(data), "safe-only triggers should not need a role check without the search gate")
		data.Triggers.SkipConditions = skipconditions.Config{
			IfMatch: &skipconditions.MatchConfig{Query: "is:issue is:open", Max: 1},
		}
		assert.True(t, c.standaloneSteps().needsRoleCheck(data))

		data.Triggers.TriggerAccess.Roles = []string{"all"}
		assert.False(t, c.standaloneSteps().needsRoleCheck(data))
	})
}

func TestImportedSkipSearchGateCommandParity(t *testing.T) {
	for _, trigger := range []string{"slash_command", "label_command"} {
		t.Run(trigger, func(t *testing.T) {
			dir := testutil.TempDir(t, "skip-import-command")
			const gate = "  skip-if-match: 'is:issue is:open label:blocked'\n"
			require.NoError(t, os.WriteFile(filepath.Join(dir, "shared-skip.md"), []byte("---\non:\n"+gate+"---\n"), 0o600))

			workflow := filepath.Join(dir, "workflow.md")
			const suffix = "---\nTest command trigger parity.\n"
			prefix := "---\nengine: copilot\non:\n  " + trigger + ": triage\n"
			require.NoError(t, os.WriteFile(workflow, []byte(prefix+gate+suffix), 0o600))
			authored, err := NewCompiler().ParseWorkflowFile(workflow)
			require.NoError(t, err)
			require.NotEmpty(t, authored.If)

			require.NoError(t, os.WriteFile(workflow, []byte(prefix+"imports: [./shared-skip.md]\n"+suffix), 0o600))
			imported, err := NewCompiler().ParseWorkflowFile(workflow)
			require.NoError(t, err)
			assert.Equal(t, authored.If, imported.If)
			assert.Contains(t, imported.Triggers.YAML, "# skip-if-match: is:issue is:open label:blocked")
		})
	}
}

func TestImportedSkipIfMatchCommentGolden(t *testing.T) {
	t.Run("combined with reaction renders commented skip-if-match without mutating frontmatter", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "skip-import-reaction-golden")
		sharedFile := filepath.Join(tmpDir, "shared-skip.md")
		require.NoError(t, os.WriteFile(sharedFile, []byte(`---
on:
  skip-if-match: 'is:issue is:open label:blocked'
---
`), 0o600))

		workflowFile := filepath.Join(tmpDir, "reaction-workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(`---
on:
  issues:
    types: [opened]
  reaction: eyes
engine: claude
imports:
  - ./shared-skip.md
---

# Imported skip-if-match with reaction
`), 0o600))

		c := NewCompiler()
		data, err := c.ParseWorkflowFile(workflowFile)
		require.NoError(t, err)

		assert.Equal(t, `"on":
  issues:
    types:
      - opened
# skip-if-match: is:issue is:open label:blocked # Skip-if-match processed as search check in pre-activation job`, data.Triggers.YAML)
		assert.NotContains(t, data.Document.Source.Frontmatter()["on"], "skip-if-match")

		output, err := c.CompileToYAML(data, workflowFile)
		require.NoError(t, err)
		assert.Contains(t, output, "# skip-if-match: is:issue is:open label:blocked # Skip-if-match processed as search check in pre-activation job")
		assert.Contains(t, output, `GH_AW_SKIP_QUERY: "is:issue is:open label:blocked"`)
	})

	t.Run("combined with webhook trigger renders commented skip-if-match without mutating frontmatter", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "skip-import-webhook-golden")
		sharedFile := filepath.Join(tmpDir, "shared-skip.md")
		require.NoError(t, os.WriteFile(sharedFile, []byte(`---
on:
  skip-if-match:
    query: "is:issue is:open label:blocked"
    max: 2
---
`), 0o600))

		workflowFile := filepath.Join(tmpDir, "webhook-workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(`---
on:
  gateway-dispatch:
    projects-items:
      project_id: PVT_example
      types: [edited]
permissions:
  contents: read
engine: copilot
imports:
  - ./shared-skip.md
---

# Imported skip-if-match with webhook trigger
`), 0o600))

		c := newWebhookCompiler()
		data, err := c.ParseWorkflowFile(workflowFile)
		require.NoError(t, err)

		assert.Equal(t, `"on":
  repository_dispatch:
    types:
      - `+WebhookDispatchEventType("webhook-workflow")+`
# skip-if-match: # Skip-if-match processed as search check in pre-activation job
# max: 2
# query: is:issue is:open label:blocked`, data.Triggers.YAML)
		assert.NotContains(t, data.Document.Source.Frontmatter()["on"], "skip-if-match")

		output, err := c.CompileToYAML(data, workflowFile)
		require.NoError(t, err)
		assert.Contains(t, output, "# skip-if-match: # Skip-if-match processed as search check in pre-activation job\n# max: 2\n# query: is:issue is:open label:blocked")
		assert.Contains(t, output, `GH_AW_SKIP_QUERY: "is:issue is:open label:blocked"`)
		assert.Contains(t, output, `GH_AW_SKIP_MAX_MATCHES: "2"`)
	})

	t.Run("malformed imported skip-if-match fails compile naming the import", func(t *testing.T) {
		tmpDir := testutil.TempDir(t, "skip-import-malformed")
		sharedFile := filepath.Join(tmpDir, "shared-bad.md")
		require.NoError(t, os.WriteFile(sharedFile, []byte(`---
on:
  skip-if-match:
    max: 3
---
`), 0o600))

		workflowFile := filepath.Join(tmpDir, "workflow.md")
		require.NoError(t, os.WriteFile(workflowFile, []byte(`---
on:
  schedule:
    - cron: "0 8 * * *"
engine: claude
imports:
  - ./shared-bad.md
---

# Malformed imported skip-if-match
`), 0o600))

		c := NewCompiler()
		err := c.CompileWorkflow(workflowFile)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `import "./shared-bad.md":`)
		assert.Contains(t, err.Error(), "skip-if-match object must have a 'query' field")
	})
}
