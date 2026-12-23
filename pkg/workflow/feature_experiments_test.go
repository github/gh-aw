//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/experiments"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolveExperimentsDoesNotMutateParserInput(t *testing.T) {
	t.Parallel()

	localExperiments := map[string]any{
		"prompt_style": []any{"concise", "detailed"},
	}
	frontmatter := map[string]any{
		"experiments": localExperiments,
	}
	importsResult := &parser.ImportsResult{
		Frontmatters: []parser.ImportedFrontmatter{
			{
				Path: "shared-broker.md",
				Frontmatter: map[string]any{
					"experiments": map[string]any{
						"storage":    "broker",
						"broker-url": "https://shared.example/assign",
					},
				},
			},
		},
	}

	data := &WorkflowData{}
	resolvedExperiments, resolveErr := resolveExperiments(frontmatter, importsResult)
	require.NoError(t, resolveErr)
	data.Experiments = resolvedExperiments

	assert.Equal(t, experiments.StorageBroker, data.Experiments.Storage)
	assert.Equal(t, "https://shared.example/assign", data.Experiments.BrokerURL)
	assert.Equal(t, map[string][]string{"prompt_style": {"concise", "detailed"}}, data.Experiments.Variants())

	// Confirm the raw frontmatter map was not patched with imported broker settings.
	assert.NotContains(t, localExperiments, "storage")
	assert.NotContains(t, localExperiments, "broker-url")
	assert.Equal(t, map[string]any{"prompt_style": []any{"concise", "detailed"}}, frontmatter["experiments"])
}

func TestParseWorkflowExperimentsResolvesImportedBroker(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nexperiments:\n  storage: broker\n  broker-url: https://broker.example/assign\n---\n"), 0o600))
	source := "---\non: workflow_dispatch\nstrict: false\nimports: [shared.md]\nexperiments:\n  prompt_style: [concise, detailed]\n---\nTest.\n"
	file := filepath.Join(dir, "workflow.md")

	compiler := NewCompiler(WithNoEmit(true))
	compiler.gitRoot = dir
	data, err := compiler.ParseWorkflowString(source, file)
	require.NoError(t, err)

	assert.Equal(t, experiments.StorageBroker, data.Experiments.Storage)
	assert.Equal(t, "https://broker.example/assign", data.Experiments.BrokerURL)
	assert.Equal(t, map[string][]string{"prompt_style": {"concise", "detailed"}}, data.Experiments.Variants())
	assert.NotContains(t, data.Document.Source.Frontmatter()["experiments"], "storage")
	assert.NotContains(t, data.Document.Source.Frontmatter()["experiments"], "broker-url")
}

func TestExperimentsLargeWholeFloatWeightPreservedInSpec(t *testing.T) {
	t.Parallel()

	decoded, err := experiments.Decode(map[string]any{
		"prompt": map[string]any{
			"variants": []any{"control", "candidate"},
			"weight":   []any{1e16, 0.0},
		},
	})
	require.NoError(t, err)
	spec := buildExperimentSpecJSON(decoded.Experiments)
	assert.JSONEq(t, `{"prompt":{"variants":["control","candidate"],"weight":[10000000000000000,0]}}`, spec)
}
