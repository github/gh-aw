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

func TestResolveExperimentsDoesNotMutateRawFrontmatter(t *testing.T) {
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
	require.NoError(t, NewCompiler().resolveExperiments(frontmatter, data, importsResult))

	assert.Equal(t, experiments.StorageBroker, data.Slices.Experiments.Storage)
	assert.Equal(t, "https://shared.example/assign", data.Slices.Experiments.BrokerURL)
	assert.Equal(t, map[string][]string{"prompt_style": {"concise", "detailed"}}, data.Slices.Experiments.Variants())
	assert.Equal(t, ExperimentsStorageBroker, data.ExperimentsStorage)
	assert.Equal(t, "https://shared.example/assign", data.ExperimentsBrokerURL)
	assert.Equal(t, map[string][]string{"prompt_style": {"concise", "detailed"}}, data.Experiments)
	assert.Equal(t, data.Slices.Experiments.Experiments, data.ExperimentConfigs)

	// Confirm the raw frontmatter map was not patched with imported broker settings.
	assert.NotContains(t, localExperiments, "storage")
	assert.NotContains(t, localExperiments, "broker-url")
	assert.Equal(t, map[string]any{"prompt_style": []any{"concise", "detailed"}}, frontmatter["experiments"])
}

func TestParseWorkflowExperimentsSlicePopulatesCompatibilityFields(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\nexperiments:\n  storage: broker\n  broker-url: https://broker.example/assign\n---\n"), 0o600))
	source := "---\non: workflow_dispatch\nstrict: false\nimports: [shared.md]\nexperiments:\n  prompt_style: [concise, detailed]\n---\nTest.\n"
	file := filepath.Join(dir, "workflow.md")

	compiler := NewCompiler(WithNoEmit(true))
	compiler.gitRoot = dir
	data, err := compiler.ParseWorkflowString(source, file)
	require.NoError(t, err)

	assert.Equal(t, experiments.StorageBroker, data.Slices.Experiments.Storage)
	assert.Equal(t, "https://broker.example/assign", data.Slices.Experiments.BrokerURL)
	assert.Equal(t, map[string][]string{"prompt_style": {"concise", "detailed"}}, data.Slices.Experiments.Variants())
	assert.Equal(t, ExperimentsStorageBroker, data.ExperimentsStorage)
	assert.Equal(t, "https://broker.example/assign", data.ExperimentsBrokerURL)
	assert.Equal(t, data.Slices.Experiments.Experiments, data.ExperimentConfigs)
	assert.NotContains(t, data.RawFrontmatter["experiments"], "storage")
	assert.NotContains(t, data.RawFrontmatter["experiments"], "broker-url")
}

func TestParseFrontmatterConfigPreservesExperimentMetadataForCLIValidation(t *testing.T) {
	t.Parallel()

	cfg, err := ParseFrontmatterConfig(map[string]any{
		"experiments": map[string]any{
			"quality": map[string]any{
				"variants":        []any{"control", "candidate"},
				"metric":          "adoption:accepted",
				"adoption_window": "3d",
			},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, cfg.ExperimentConfigs["quality"])
	assert.Equal(t, "3d", cfg.ExperimentConfigs["quality"].OutcomeWindow)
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
	spec := buildExperimentSpecJSON(decoded.Variants(), decoded.Experiments, []string{"prompt"})
	assert.JSONEq(t, `{"prompt":{"variants":["control","candidate"],"weight":[10000000000000000,0]}}`, spec)
}
