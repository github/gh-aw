package workflow

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Generation-only fixtures can omit host validation, unlike production callers.
func (c *Compiler) generateYAML(data *WorkflowData, markdownPath string) (string, []string, []string, error) {
	if !c.compileState.active {
		defer c.finishRun(c.engineCatalog)
		c.resetForCompile(data, markdownPath)
	}
	doc, err := c.prepareWorkflowYAML(data, markdownPath)
	if err != nil {
		return "", nil, nil, err
	}
	return doc.finalize(markdownPath, func(string) error { return nil })
}

func TestYAMLFinalizationInventoriesAndVerification(t *testing.T) {
	compiler := NewCompiler()
	compiler.dryRun = true
	compiler.repositoryPins.prefixes = map[string]string{"actions/": "mirror/actions-"}
	checkout := getActionPin("actions/checkout")
	mapped := strings.Replace(checkout, "actions/", "mirror/actions-", 1)
	doc := yamlFinalization{
		compiler: compiler,
		data:     &WorkflowData{Name: "Reusable", Triggers: TriggerSummary{YAML: "on:\n  workflow_call:"}},
		content: `env:
  KEEP: ${{ secrets.ENV_ONLY }}
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: ` + checkout + `
        env:
          OTEL_ENDPOINT: ${{ secrets.TRACE_ONLY }}
          KEEP: ${{ secrets.JOB_ONLY }}



`,
	}
	var verified string
	content, secrets, refs, err := doc.finalize("reusable.md", func(finished string) error {
		verified = finished
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, content, verified)
	require.Equal(t, normalizeBlankLines(content), content)
	require.NotContains(t, content, "TRACE_ONLY")
	require.Equal(t, []string{"ENV_ONLY", "JOB_ONLY"}, secrets)
	for _, secret := range secrets {
		require.Contains(t, content, secret+":\n        required: false")
	}
	require.Equal(t, []string{mapped}, refs)
	require.Contains(t, content, "#   - "+mapped)
	require.Contains(t, content, "uses: "+mapped)
	manifest, err := ExtractGHAWManifestFromLockFile(content)
	require.NoError(t, err)
	require.NotNil(t, manifest)
	require.Equal(t, parseActionRefs(refs), manifest.Actions)
}
