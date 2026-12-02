//go:build !integration

package cli

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileToolPreservesLocalActionlintWhenDockerUnavailable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test binaries use a POSIX shell")
	}

	t.Setenv(localScannerTrustEnv, "true")
	dir := t.TempDir()
	installTestScanner(t, dir, "actionlint", minActionlintVersion)
	t.Setenv("PATH", dir)
	ResetDockerPullState()
	t.Cleanup(ResetDockerPullState)

	var capturedArgs []string
	mockExec := func(ctx context.Context, args ...string) *exec.Cmd {
		capturedArgs = slices.Clone(args)
		return exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s' "$1"`, "sh",
			`[{"workflow":"test.md","valid":true,"errors":[],"warnings":[]}]`)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "gh-aw", Version: "test"}, nil)
	require.NoError(t, registerCompileTool(server, mockExec, "", true))
	session := connectInMemory(t, server)

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "compile",
		Arguments: map[string]any{
			"workflows":  []string{"test.md"},
			"actionlint": true,
			"grant":      true,
		},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	assert.Contains(t, capturedArgs, "--actionlint", "the local scanner must survive the Docker fallback")
	assert.NotContains(t, capturedArgs, "--grant", "Docker-only scanning must be skipped")
	assert.Contains(t, capturedArgs, "compile")
	assert.Contains(t, capturedArgs, "--validate")
	assert.Contains(t, capturedArgs, "--json")
	assert.Contains(t, capturedArgs, "test.md")

	var results []ValidationResult
	require.NoError(t, json.Unmarshal([]byte(extractTextResult(t, result)), &results))
	require.Len(t, results, 1)
	assert.Equal(t, "test.md", results[0].Workflow)
	assert.True(t, results[0].Valid, "skipping Docker-only scanners must not invalidate compilation")
	assert.Empty(t, results[0].Errors)
	require.Len(t, results[0].Warnings, 1)
	assert.Equal(t, "docker_unavailable", results[0].Warnings[0].Type)
	assert.Equal(t, dockerUnavailableMessage, results[0].Warnings[0].Message)

	repeatedResult, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "compile",
		Arguments: map[string]any{
			"workflows":  []string{"test.md"},
			"actionlint": true,
			"grant":      true,
		},
	})
	require.NoError(t, err)
	require.False(t, repeatedResult.IsError)
	assert.JSONEq(t, extractTextResult(t, result), extractTextResult(t, repeatedResult))
	assert.Contains(t, capturedArgs, "--actionlint")
	assert.NotContains(t, capturedArgs, "--grant")
}

func TestCompileToolPreservesLocalContainerScannersWhenDockerUnavailable(t *testing.T) {
	t.Setenv(localScannerTrustEnv, "true")
	dir := t.TempDir()
	t.Setenv("SCANNER_ARGS_FILE", filepath.Join(dir, "args"))
	installContainerScanner(t, dir, "syft", minSyftVersion, "", "", 0)
	installContainerScanner(t, dir, "grype", minGrypeVersion, "", "", 0)
	installContainerScanner(t, dir, "grant", minGrantVersion, "", "", 0)
	mockCommand := installContainerScanner(t, dir, "compilemock", "",
		`[{"workflow":"test.md","valid":true,"errors":[],"warnings":[]},{"scope":"batch","workflow":"syft","valid":true,"errors":[],"warnings":[],"syft":{"index_path":"sboms/run/index.json","scan_status":"complete"}}]`, "", 0)
	t.Setenv("PATH", dir)
	ResetDockerPullState()
	SetMockDockerAvailable(false)
	t.Cleanup(ResetDockerPullState)

	var capturedArgs []string
	mockExec := func(ctx context.Context, args ...string) *exec.Cmd {
		capturedArgs = slices.Clone(args)
		return exec.CommandContext(ctx, mockCommand, "compile")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "gh-aw", Version: "test"}, nil)
	require.NoError(t, registerCompileTool(server, mockExec, "", true))
	session := connectInMemory(t, server)
	params := &mcp.CallToolParams{
		Name: "compile",
		Arguments: map[string]any{
			"workflows":       []string{"test.md"},
			"syft":            true,
			"syft_output_dir": "sboms",
			"grype":           true,
			"grant":           true,
			"runner-guard":    true,
		},
	}

	result, err := session.CallTool(context.Background(), params)
	require.NoError(t, err)
	require.False(t, result.IsError)
	for _, flag := range []string{"--syft", "--grype", "--grant"} {
		assert.Contains(t, capturedArgs, flag)
	}
	assert.Contains(t, capturedArgs, "--syft-output-dir")
	assert.Contains(t, capturedArgs, "sboms")
	assert.NotContains(t, capturedArgs, "--runner-guard")

	var results []ValidationResult
	require.NoError(t, json.Unmarshal([]byte(extractTextResult(t, result)), &results))
	require.Len(t, results, 2)
	require.Len(t, results[0].Warnings, 1)
	assert.Equal(t, "docker_unavailable", results[0].Warnings[0].Type)
	require.NotNil(t, results[1].Syft)
	assert.Equal(t, "sboms/run/index.json", results[1].Syft.IndexPath)
	assert.Equal(t, "complete", results[1].Syft.ScanStatus)

	t.Setenv("GH_AW_TEST_SCANNER_GRANT_VERSION", "0.7.9")
	result, err = session.CallTool(context.Background(), params)
	require.NoError(t, err)
	require.False(t, result.IsError)
	assert.Contains(t, capturedArgs, "--syft")
	assert.Contains(t, capturedArgs, "--grype")
	assert.NotContains(t, capturedArgs, "--grant")
}
