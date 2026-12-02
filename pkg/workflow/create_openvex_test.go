//go:build !integration

package workflow

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateOpenVEXCompile(t *testing.T) {
	for _, tt := range []struct {
		name        string
		config      string
		wantMax     string
		wantWrites  bool
		wantAppStep string
	}{
		{name: "default max", config: "  create-openvex:\n", wantMax: "1", wantWrites: true},
		{name: "configured max", config: "  create-openvex:\n    max: 2\n", wantMax: "2", wantWrites: true},
		{name: "unlimited max", config: "  create-openvex:\n    max: -1\n", wantMax: "-1", wantWrites: true},
		{name: "null max uses default", config: "  create-openvex:\n    max: null\n", wantMax: "1", wantWrites: true},
		{name: "staged", config: "  create-openvex:\n    staged: true\n", wantMax: "1"},
		{
			name:        "per-handler app",
			config:      "  create-openvex:\n    github-app:\n      client-id: ${{ vars.APP_ID }}\n      private-key: ${{ secrets.APP_KEY }}\n",
			wantMax:     "1",
			wantWrites:  true,
			wantAppStep: "create-openvex-app-token",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "openvex.md")
			content := "---\non: workflow_dispatch\nstrict: false\nengine: copilot\nsafe-outputs:\n  create-issue: false\n  report-missing-tool: false\n  report-missing-data: false\n" + tt.config + "---\nCreate a reviewable OpenVEX statement.\n"
			require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
			compiler := NewCompiler(WithVersion("test"))
			require.NoError(t, compiler.CompileWorkflow(path))
			data, err := compiler.ParseWorkflowFile(path)
			require.NoError(t, err)
			require.NotNil(t, data.SafeOutputs.CreateOpenVEX)
			assert.Equal(t, tt.wantMax, *data.SafeOutputs.CreateOpenVEX.Max)
			assert.Contains(t, computeEnabledToolNames(data), "create_openvex")
			assert.True(t, hasHandlerManagerTypes(data))
			assert.Equal(t, "create_openvex", safeOutputFieldMapping["CreateOpenVEX"])
			handlerConfig := handlerRegistry["create_openvex"](data.SafeOutputs)
			max, err := strconv.Atoi(tt.wantMax)
			require.NoError(t, err)
			if max == -1 {
				assert.NotContains(t, handlerConfig, "max")
				assert.Equal(t, true, handlerConfig["max_unlimited"])
			} else {
				assert.Equal(t, max, handlerConfig["max"])
			}
			lock, err := os.ReadFile(strings.TrimSuffix(path, ".md") + ".lock.yml")
			require.NoError(t, err)
			compiled := string(lock)
			assert.Contains(t, compiled, `"create_openvex"`)
			if tt.wantWrites {
				assert.Contains(t, compiled, "contents: write")
				assert.Contains(t, compiled, "pull-requests: write")
			} else {
				assert.NotContains(t, compiled, "contents: write")
				assert.NotContains(t, compiled, "pull-requests: write")
			}
			if tt.wantAppStep != "" {
				assert.Contains(t, compiled, tt.wantAppStep)
			}
		})
	}
}
