//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFormatRunsOn tests the YAML serialisation of runs-on values.
func TestFormatRunsOn(t *testing.T) {
	const def = "ubuntu-slim"

	tests := []struct {
		name     string
		runsOn   RunsOnValue
		expected string
	}{
		{"nil uses default", nil, def},
		{"empty slice uses default", RunsOnValue{}, def},
		{"empty string element uses default", RunsOnValue{""}, def},
		{"single label", RunsOnValue{"custom-runner"}, "custom-runner"},
		{"single self-hosted label", RunsOnValue{"self-hosted"}, "self-hosted"},
		{"multi-label array", RunsOnValue{"self-hosted", "linux"}, `["self-hosted","linux"]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatRunsOn(tt.runsOn, def)
			assert.Equal(t, tt.expected, got, "FormatRunsOn should return expected YAML value")
		})
	}
}

// writeAWJSON creates .github/workflows/aw.json with the given JSON content.
func writeAWJSON(t *testing.T, gitRoot, content string) {
	t.Helper()
	writeAWJSONRaw(t, gitRoot, content)
}

// writeAWJSONRaw creates .github/workflows/aw.json with raw (possibly invalid) content.
func writeAWJSONRaw(t *testing.T, gitRoot, content string) {
	t.Helper()
	dir := filepath.Join(gitRoot, ".github", "workflows")
	require.NoError(t, os.MkdirAll(dir, 0o755), "failed to create workflows dir")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "aw.json"), []byte(content), 0o600), "failed to write aw.json")
}
