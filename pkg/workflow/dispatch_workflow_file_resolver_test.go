//go:build !integration

package workflow

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFindWorkflowFileResultToolSource(t *testing.T) {
	tests := []struct {
		name      string
		result    findWorkflowFileResult
		path      string
		extension string
		useMD     bool
		found     bool
	}{
		{
			name:   "none exist",
			result: findWorkflowFileResult{},
		},
		{
			name:      "lock preferred over yml and md",
			result:    findWorkflowFileResult{lockExists: true, lockPath: "w.lock.yml", ymlExists: true, ymlPath: "w.yml", mdExists: true, mdPath: "w.md"},
			path:      "w.lock.yml",
			extension: ".lock.yml",
			found:     true,
		},
		{
			name:      "yml preferred over md and keeps its extension",
			result:    findWorkflowFileResult{ymlExists: true, ymlPath: "w.yaml", mdExists: true, mdPath: "w.md"},
			path:      "w.yaml",
			extension: ".yaml",
			found:     true,
		},
		{
			name:      "md only compiles to lock.yml",
			result:    findWorkflowFileResult{mdExists: true, mdPath: "w.md"},
			path:      "w.md",
			extension: ".lock.yml",
			useMD:     true,
			found:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, extension, useMD, found := tt.result.toolSource()
			assert.Equal(t, tt.path, path, "path")
			assert.Equal(t, tt.extension, extension, "extension")
			assert.Equal(t, tt.useMD, useMD, "useMD")
			assert.Equal(t, tt.found, found, "found")
		})
	}
}
