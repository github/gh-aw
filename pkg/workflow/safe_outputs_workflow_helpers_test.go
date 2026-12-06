//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestResolveWorkflowExtension(t *testing.T) {
	tests := []struct {
		name       string
		fileResult *findWorkflowFileResult
		expected   string
		path       string
		useMD      bool
		found      bool
	}{
		{
			name:       "prefers lock file",
			fileResult: &findWorkflowFileResult{lockExists: true, lockPath: "path/to/workflow.lock.yml", ymlExists: true, ymlPath: "path/to/workflow.yml", mdExists: true, mdPath: "path/to/workflow.md"},
			expected:   ".lock.yml",
			path:       "path/to/workflow.lock.yml",
			found:      true,
		},
		{
			name:       "uses yml file",
			fileResult: &findWorkflowFileResult{ymlExists: true, ymlPath: "path/to/workflow.yml", mdExists: true, mdPath: "path/to/workflow.md"},
			expected:   ".yml",
			path:       "path/to/workflow.yml",
			found:      true,
		},
		{
			name:       "uses yaml file",
			fileResult: &findWorkflowFileResult{ymlExists: true, ymlPath: "path/to/workflow.yaml"},
			expected:   ".yaml",
			path:       "path/to/workflow.yaml",
			found:      true,
		},
		{
			name:       "falls back to md as lock",
			fileResult: &findWorkflowFileResult{mdExists: true, mdPath: "path/to/workflow.md"},
			expected:   ".lock.yml",
			path:       "path/to/workflow.md",
			useMD:      true,
			found:      true,
		},
		{
			name:       "no file found",
			fileResult: &findWorkflowFileResult{lockPath: "path/to/workflow.lock.yml", ymlPath: "path/to/workflow.yml", mdPath: "path/to/workflow.md"},
			expected:   "",
			found:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extension, found := resolveWorkflowExtension(tt.fileResult)
			assert.Equal(t, tt.expected, extension)
			assert.Equal(t, tt.found, found)

			path, sourceExtension, useMD, sourceFound := resolveWorkflowToolSource(tt.fileResult)
			assert.Equal(t, tt.path, path)
			assert.Equal(t, tt.expected, sourceExtension)
			assert.Equal(t, tt.useMD, useMD)
			assert.Equal(t, tt.found, sourceFound)
		})
	}
}
