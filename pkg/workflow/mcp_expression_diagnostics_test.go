//go:build !integration

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMCPCompatibilityDiagnosticsCompilerPaths(t *testing.T) {
	for _, api := range []string{"file", "string"} {
		for _, imported := range []bool{false, true} {
			for _, invalid := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/imported=%t/invalid=%t", api, imported, invalid), func(t *testing.T) {
					dir := t.TempDir()
					path := filepath.Join(dir, "workflow.md")
					value := "${WORKSPACE_FALLBACK:-/tmp}"
					if invalid {
						value = `${{ github.ref }}:\${PRIVATE_CREDENTIAL}`
					}
					mcp := "mcp-servers:\n  example:\n    type: http\n    url: https://example.test/mcp\n    headers:\n      X-Value: '" + value + "'\n"
					if imported {
						require.NoError(t, os.WriteFile(filepath.Join(dir, "shared.md"), []byte("---\n"+mcp+"---\n"), 0600))
						mcp = "imports:\n  - shared.md\n"
					}
					source := "---\non: push\nstrict: false\npermissions:\n  contents: read\n" + mcp + "---\nInspect the configured tool.\n"
					require.NoError(t, os.WriteFile(path, []byte(source), 0600))
					compiler := NewCompiler()
					var compileErr error
					stderr := testutil.CaptureStderr(t, func() {
						if api == "file" {
							compileErr = compiler.CompileWorkflow(path)
						} else {
							data, err := compiler.ParseWorkflowString(source, path)
							compileErr = err
							if err == nil {
								_, compileErr = compiler.CompileToYAML(data, path)
							}
						}
					})
					if invalid {
						require.ErrorContains(t, compileErr, "mcp-servers.example.headers.X-Value")
						assert.Contains(t, compileErr.Error(), "startup would reject")
						assert.NotContains(t, compileErr.Error(), "PRIVATE_CREDENTIAL")
						require.NoFileExists(t, filepath.Join(dir, "workflow.lock.yml"))
					} else {
						require.NoError(t, compileErr)
						assert.Contains(t, stderr, "mcp-servers.example.headers.X-Value")
						assert.Equal(t, 1, strings.Count(stderr, "shell computations and parameter operators remain literal"))
						assert.Positive(t, compiler.BatchReport().WarningCount)
						assert.NotContains(t, stderr, "WORKSPACE_FALLBACK")
					}
				})
			}
		}
	}
}
