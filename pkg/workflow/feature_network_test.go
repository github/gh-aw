//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/observability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNetworkSliceImportResolutionAndCompatibility(t *testing.T) {
	tmpDir := t.TempDir()
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	sharedContent := `---
network:
  allowed:
    - node
    - extra.example.com
  blocked:
    - tracker.example.com
  hosted-web:
    allowed:
      - docs.github.com
---

Shared workflow instructions.
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "net.md"), []byte(sharedContent), 0o644))

	mainContent := `---
on: workflow_dispatch
engine: claude
imports:
  - shared/net.md
network:
  allowed:
    - defaults
    - python
  hosted-web: false
---

Main workflow instructions.
`
	mainPath := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o644))

	compiler := NewCompiler(WithNoEmit(true))
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)

	wantAllowed := []string{"defaults", "extra.example.com", "node", "python"}
	assert.Equal(t, wantAllowed, data.Slices.Network.Allowed)
	assert.Equal(t, []string{"tracker.example.com"}, data.Slices.Network.Blocked)
	require.NotNil(t, data.Slices.Network.HostedWeb)
	assert.False(t, data.Slices.Network.HostedWeb.Enabled)

	require.NotNil(t, data.NetworkPermissions)
	assert.Equal(t, wantAllowed, data.NetworkPermissions.Allowed)
	assert.Equal(t, []string{"tracker.example.com"}, data.NetworkPermissions.Blocked)
	require.NotNil(t, data.NetworkPermissions.HostedWeb)
	assert.False(t, data.NetworkPermissions.HostedWeb.Enabled)
}

func TestNetworkSliceRejectsImportedWildcardInStrictMode(t *testing.T) {
	tmpDir := t.TempDir()
	sharedDir := filepath.Join(tmpDir, "shared")
	require.NoError(t, os.MkdirAll(sharedDir, 0o755))

	sharedContent := `---
network:
  allowed:
    - "*"
---

Shared wildcard import.
`
	require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "wildcard.md"), []byte(sharedContent), 0o644))

	mainContent := `---
on: workflow_dispatch
engine: copilot
strict: true
imports:
  - shared/wildcard.md
network:
  allowed:
    - github.com
---

Main workflow.
`
	mainPath := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o644))

	compiler := NewCompiler(WithNoEmit(true))
	_, err := compiler.ParseWorkflowFile(mainPath)
	require.Error(t, err)
	require.ErrorContains(t, err, "strict mode: wildcard '*' is not allowed")
}

func TestAppendObservabilityAllowedDomainsUpdatesSliceAndCompatField(t *testing.T) {
	data := &WorkflowData{
		Slices: FeatureSlices{
			Network: NetworkPermissions{
				Allowed:           []string{"defaults"},
				ExplicitlyDefined: true,
			},
		},
		NetworkPermissions: &NetworkPermissions{
			Allowed:           []string{"defaults"},
			ExplicitlyDefined: true,
		},
	}

	resolved := observability.Resolved{
		Endpoints: []observability.ResolvedEndpoint{
			{URL: "https://traces.example.com:4317"},
		},
	}

	appendObservabilityAllowedDomains(data, resolved)

	assert.Equal(t, []string{"defaults", "traces.example.com"}, data.Slices.Network.Allowed)
	assert.Equal(t, []string{"defaults", "traces.example.com"}, data.NetworkPermissions.Allowed)
}

func TestNetworkSliceImportEmptyAndDefaultsPreserveAllowlist(t *testing.T) {
	tests := []struct {
		name            string
		importedNetwork string
	}{
		{name: "empty object", importedNetwork: "network: {}"},
		{name: "empty blocked list", importedNetwork: "network:\n  blocked: []"},
		{name: "allowed-input false", importedNetwork: "network:\n  allowed-input: false"},
		{name: "defaults shorthand", importedNetwork: "network: defaults"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			sharedDir := filepath.Join(tmpDir, "shared")
			require.NoError(t, os.MkdirAll(sharedDir, 0o755))

			sharedContent := "---\n" + tc.importedNetwork + "\n---\n\nShared fragment.\n"
			require.NoError(t, os.WriteFile(filepath.Join(sharedDir, "frag.md"), []byte(sharedContent), 0o644))

			mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - shared/frag.md
network:
  allowed:
    - api.example.com
---

Main workflow.
`
			mainPath := filepath.Join(tmpDir, "main.md")
			require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o644))

			compiler := NewCompiler(WithNoEmit(true))
			data, err := compiler.ParseWorkflowFile(mainPath)
			require.NoError(t, err)
			assert.Equal(t, []string{"api.example.com"}, data.Slices.Network.Allowed)
			require.NotNil(t, data.NetworkPermissions)
			assert.Equal(t, []string{"api.example.com"}, data.NetworkPermissions.Allowed)
		})
	}
}

func TestNetworkSliceRelaxedImportSkipsMalformedNetworkAndMergesSteps(t *testing.T) {
	tmpDir := t.TempDir()
	// Place the imported markdown outside .github/workflows so relaxed validation applies.
	docsDir := filepath.Join(tmpDir, "docs")
	require.NoError(t, os.MkdirAll(docsDir, 0o755))

	relaxedImport := `---
network:
  allowed: "not-an-array"
steps:
  - name: Relaxed shared step
    run: echo hello
---

Shared documentation snippet.
`
	require.NoError(t, os.WriteFile(filepath.Join(docsDir, "shared.md"), []byte(relaxedImport), 0o644))

	mainContent := `---
on: workflow_dispatch
engine: copilot
imports:
  - docs/shared.md
network:
  allowed:
    - api.example.com
---

Main workflow.
`
	mainPath := filepath.Join(tmpDir, "main.md")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainContent), 0o644))

	compiler := NewCompiler(WithNoEmit(true))
	data, err := compiler.ParseWorkflowFile(mainPath)
	require.NoError(t, err)
	assert.Equal(t, []string{"api.example.com"}, data.Slices.Network.Allowed)
	assert.Contains(t, data.CustomSteps, "Relaxed shared step")
}
