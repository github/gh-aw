package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompileDeclarativeMemorySchemasWithoutScripts(t *testing.T) {
	dir := t.TempDir()
	workflowPath := filepath.Join(dir, "memory.md")
	source := `---
name: Declarative memory schemas
on: workflow_dispatch
engine: copilot
strict: false
tools:
  repo-memory:
    allowed-extensions: [".json", ".jsonl"]
    validation:
      json-schemas:
        - file: state.json
          schema:
            type: object
            required: [version, items]
            additionalProperties: false
            properties:
              version:
                enum: [1]
              items:
                type: array
                items:
                  type: string
        - file: archive/events.jsonl
          schema:
            type: object
            required: [id, status]
            additionalProperties: false
            properties:
              id:
                type: integer
              status:
                enum: [open, closed]
        - schema:
            type: object
  cache-memory:
    allowed-extensions: [".json"]
    validation:
      json-schemas:
        - file: state.json
          schema:
            type: object
  drive-memory:
    drive-name: schema-example
    validation:
      json-schemas:
        - file: state.json
          schema:
            type: object
---

Validate persistent memory with schemas.
`
	require.NoError(t, os.WriteFile(workflowPath, []byte(source), 0o644))
	compiler := NewCompiler()
	require.NoError(t, compiler.CompileWorkflow(workflowPath))
	compiled, err := os.ReadFile(filepath.Join(dir, "memory.lock.yml"))
	require.NoError(t, err)
	lockYAML := string(compiled)

	assert.Contains(t, lockYAML, "MEMORY_JSON_SCHEMAS_B64:")
	assert.Contains(t, lockYAML, "MEMORY_JSON_SCHEMAS_REQUIRED: 'true'")
	assert.Contains(t, lockYAML, "Validate repo-memory domain content")
	assert.Contains(t, lockYAML, "Validate cache-memory file types")
	validationIndex := strings.Index(lockYAML, "- name: Validate cache-memory file types")
	commitIndex := strings.Index(lockYAML, "- name: Commit cache-memory changes")
	require.GreaterOrEqual(t, validationIndex, 0)
	require.Greater(t, commitIndex, validationIndex)
	assert.Contains(t, lockYAML[commitIndex:], "if: always() && steps."+cacheMemoryValidationStepID("default")+".outcome == 'success'")
	assert.Contains(t, lockYAML, "Validate drive-memory file types")
	assert.Contains(t, lockYAML, "push_repo_memory:")
	assert.NotContains(t, lockYAML, "VALIDATION_SCRIPT_B64:")
	require.GreaterOrEqual(t, strings.Count(lockYAML, "MEMORY_JSON_SCHEMAS_REQUIRED: 'true'"), 4)
}

func TestMemorySchemaContractFixtures(t *testing.T) {
	data, err := os.ReadFile("../../actions/setup/js/memory_schema_contract.fixtures.json")
	require.NoError(t, err)
	var fixtures []struct {
		Name   string         `json:"name"`
		Valid  bool           `json:"valid"`
		Schema map[string]any `json:"schema"`
	}
	require.NoError(t, json.Unmarshal(data, &fixtures))
	for _, fixture := range fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			_, err := memory.ParseValidationConfig(map[string]any{
				"validation": map[string]any{
					"json-schemas": []any{
						map[string]any{"schema": fixture.Schema},
					},
				},
			}, "validation")
			if fixture.Valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestParseMemoryValidationConfigUsesTimeoutMinutes(t *testing.T) {
	config, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"script":          "console.log('validate')",
			"timeout-minutes": 2,
		},
	}, "tools.cache-memory.validation")

	require.NoError(t, err)
	require.NotNil(t, config)
	assert.Equal(t, 2, config.TimeoutMinutes)
	assert.Equal(t, 120, memoryValidationTimeoutSeconds(config))
}
