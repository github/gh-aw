package bom

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAgBOMUpstreamFixture(t *testing.T) {
	data, err := os.ReadFile("acs/testdata/sample-agbom-v0.1.0.json")
	require.NoError(t, err)
	require.NoError(t, ValidateAgBOM(data))
	var document map[string]any
	require.NoError(t, json.Unmarshal(data, &document))
	expected := document["agbom_hash"]
	delete(document, "agbom_hash")
	hash, err := AgBOMDigest(document)
	require.NoError(t, err)
	require.Equal(t, expected, hash)
	document["generated_at"] = "2026-12-05T12:00:00Z"
	generated, err := ExportAgBOM(document)
	require.NoError(t, err)
	require.NoError(t, ValidateAgBOM(generated))
	require.ErrorContains(t, ValidateAgBOM([]byte(`{"agbom_version":"0.1.0","agent":{"agent_id":"test"},"components":[{"id":"s","type":"skill","name":"partial"}]}`)), "schemas")
}

func TestValidateAgBOMRejectsCycloneDX(t *testing.T) {
	require.ErrorContains(t, ValidateAgBOM([]byte(`{"bomFormat":"CycloneDX","specVersion":"1.7","metadata":{"component":{"properties":[{"name":"gh-aw:kind","value":"obom"}]}}}`)), "expected ACS AgBOM version")
}
