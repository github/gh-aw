//go:build !integration

package cli

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/github/gh-aw/pkg/workflow"
	"github.com/stretchr/testify/require"
)

// TestMCPToolOutputSchemas verifies that output schemas are correctly generated for MCP tools
func TestMCPToolOutputSchemas(t *testing.T) {
	t.Parallel()
	t.Run("logs schema can be generated (for future use)", func(t *testing.T) {
		// The logs tool currently doesn't use output schemas, but we verify
		// the helper can generate them for when they're needed in the future
		schema, err := GenerateSchema[LogsData]()
		if err != nil {
			t.Fatalf("Failed to generate schema for LogsData: %v", err)
		}

		if schema == nil {
			t.Fatal("Expected non-nil schema for LogsData")
		}

		// Check that it's an object schema
		if schema.Type != "object" {
			t.Errorf("Expected schema type 'object', got '%s'", schema.Type)
		}

		// Check that it has the expected properties
		expectedProps := []string{"summary", "runs", "logs_location"}
		for _, prop := range expectedProps {
			if _, ok := schema.Properties[prop]; !ok {
				t.Errorf("Expected property '%s' in logs schema", prop)
			}
		}

		// Verify it can be marshaled to JSON (for MCP transport)
		schemaJSON, err := json.Marshal(schema)
		if err != nil {
			t.Fatalf("Failed to marshal logs schema to JSON: %v", err)
		}

		if len(schemaJSON) == 0 {
			t.Error("Expected non-empty JSON schema")
		}

		t.Logf("Logs schema JSON length: %d bytes (ready for future use)", len(schemaJSON))
	})

	t.Run("audit schema can be generated (for future use)", func(t *testing.T) {
		// The audit tool currently doesn't use output schemas (output can be filtered with jq),
		// but we verify the helper can generate them for when they're needed in the future
		schema, err := GenerateSchema[AuditData]()
		if err != nil {
			t.Fatalf("Failed to generate schema for AuditData: %v", err)
		}

		if schema == nil {
			t.Fatal("Expected non-nil schema for AuditData")
		}

		// Check that it's an object schema
		if schema.Type != "object" {
			t.Errorf("Expected schema type 'object', got '%s'", schema.Type)
		}

		// Check that it has the expected properties
		expectedProps := []string{"overview", "metrics", "downloaded_files"}
		for _, prop := range expectedProps {
			if _, ok := schema.Properties[prop]; !ok {
				t.Errorf("Expected property '%s' in audit schema", prop)
			}
		}

		// Verify it can be marshaled to JSON (for MCP transport)
		schemaJSON, err := json.Marshal(schema)
		if err != nil {
			t.Fatalf("Failed to marshal audit schema to JSON: %v", err)
		}

		if len(schemaJSON) == 0 {
			t.Error("Expected non-empty JSON schema")
		}

		t.Logf("Audit schema JSON length: %d bytes (ready for future use)", len(schemaJSON))
	})

	t.Run("published audit schema registers dependency evidence", func(t *testing.T) {
		data, err := GenerateNamedOutputSchema("audit")
		require.NoError(t, err)
		var document map[string]any
		require.NoError(t, json.Unmarshal(data, &document))
		oneOf, ok := document["oneOf"].([]any)
		require.True(t, ok)
		require.NotEmpty(t, oneOf)
		auditOutput, ok := oneOf[0].(map[string]any)
		require.True(t, ok)
		properties, ok := auditOutput["properties"].(map[string]any)
		require.True(t, ok)
		evidence, ok := properties["dependency_evidence"].(map[string]any)
		require.True(t, ok, "published audit output should include the named dependency evidence payload")
		require.Contains(t, evidence, "items")
		items, ok := evidence["items"].(map[string]any)
		require.True(t, ok)
		itemProperties, ok := items["properties"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, itemProperties, "workflow_id")
		require.Contains(t, itemProperties, "attempt")
		require.Contains(t, itemProperties, "workflow_ref")
		assertUnsupportedToolEnum(t, itemProperties)

		timeoutOutput, ok := oneOf[len(oneOf)-2].(map[string]any)
		require.True(t, ok)
		timeoutProperties, ok := timeoutOutput["properties"].(map[string]any)
		require.True(t, ok)
		for _, name := range []string{"dependency_evidence", "jobs", "missing_tools", "missing_data", "mcp_failures"} {
			require.Contains(t, timeoutProperties, name)
		}
		timeoutEvidence, ok := timeoutProperties["dependency_evidence"].(map[string]any)
		require.True(t, ok)
		timeoutEvidenceItems, ok := timeoutEvidence["items"].(map[string]any)
		require.True(t, ok)
		timeoutEvidenceProps, ok := timeoutEvidenceItems["properties"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, timeoutEvidenceProps, "workflow_ref")
		assertUnsupportedToolEnum(t, timeoutEvidenceProps)

		jobOutput, ok := oneOf[len(oneOf)-1].(map[string]any)
		require.True(t, ok)
		jobProperties, ok := jobOutput["properties"].(map[string]any)
		require.True(t, ok)
		jobEvidence, ok := jobProperties["dependency_evidence"].(map[string]any)
		require.True(t, ok, "successful job-evidence output must be a named published schema shape")
		jobEvidenceItems, ok := jobEvidence["items"].(map[string]any)
		require.True(t, ok)
		jobEvidenceProps, ok := jobEvidenceItems["properties"].(map[string]any)
		require.True(t, ok)
		require.Contains(t, jobEvidenceProps, "workflow_id")
		require.Contains(t, jobEvidenceProps, "attempt")
		require.Contains(t, jobEvidenceProps, "workflow_ref")
		assertUnsupportedToolEnum(t, jobEvidenceProps)
	})

	t.Run("status tool array schema can be generated", func(t *testing.T) {
		// Even though status tool doesn't use the schema (MCP requires objects),
		// verify the helper can generate a schema for the array type
		schema, err := GenerateSchema[[]WorkflowStatus]()
		if err != nil {
			t.Fatalf("Failed to generate schema for []WorkflowStatus: %v", err)
		}

		if schema == nil {
			t.Fatal("Expected non-nil schema for []WorkflowStatus")
		}

		// This will be an array schema
		// In v0.4.0+, nullable arrays use Types []string with ["null", "array"]
		// instead of Type string with "array"
		isArray := schema.Type == "array" || slices.Contains(schema.Types, "array")
		if !isArray {
			t.Errorf("Expected schema to be an array type, got Type='%s', Types=%v", schema.Type, schema.Types)
		}

		t.Log("Note: Status tool cannot use this schema in MCP because output schemas must be objects")
	})
}

func assertUnsupportedToolEnum(t *testing.T, properties map[string]any) {
	t.Helper()
	unsupportedTool, ok := properties["unsupported_tool"].(map[string]any)
	require.True(t, ok)
	require.ElementsMatch(t, []any{
		string(workflow.RuntimeDiagnosticToolNPM),
		string(workflow.RuntimeDiagnosticToolUV),
		string(workflow.RuntimeDiagnosticToolNuGet),
		string(workflow.RuntimeDiagnosticToolPip),
		string(workflow.RuntimeDiagnosticToolYarn),
		string(workflow.RuntimeDiagnosticToolPNPM),
		string(workflow.RuntimeDiagnosticToolBun),
	}, unsupportedTool["enum"])
}
