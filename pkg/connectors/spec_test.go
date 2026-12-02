//go:build !integration

package connectors_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/connectors"
)

// TestConnectorSpec retains the existing legacy fixture smoke check through the
// exported document-loading API; the fixture is not a README usage example.
func TestConnectorSpec(t *testing.T) {
	spec, err := connectors.LoadSpec("testdata/example.yaml")
	require.NoError(t, err, "the existing example should remain a valid connector specification")
	require.NotNil(t, spec, "loading a valid specification should return its document")
	if spec.ID != "example.com/issues" || len(spec.Triggers) != 1 || len(spec.MCP) != 1 || len(spec.SafeOutputs) != 1 || len(spec.Context) != 1 {
		t.Fatal("example must exercise all four capability types")
	}
}

// Versioned YAML fixtures exercise legacy compatibility, not Markdown authoring.
func TestProviderFixtures(t *testing.T) {
	files, err := filepath.Glob("testdata/providers/*/spec.yaml")
	require.NoError(t, err, "the existing legacy provider fixture glob should be valid")
	require.NotEmpty(t, files, "legacy provider specification fixtures should be present")
	for _, file := range files {
		t.Run(filepath.Base(filepath.Dir(file)), func(t *testing.T) {
			_, err := connectors.LoadSpec(file)
			require.NoError(t, err, "legacy provider fixture %s should remain loadable", file)
		})
	}
}

// TestSpec_PublicAPI_Decode enforces "Additional exported operations": document
// loading is strict. This extends the existing unknown-field regression.
func TestSpec_PublicAPI_Decode(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "known field", input: `{"id":"spec-enforcer"}`},
		{name: "unknown field", input: `{"apiVersion":"x","surprise":true}`, wantErr: true},
		{name: "incorrect field type", input: `{"id":[]}`, wantErr: true},
		{name: "malformed document", input: `{"id":`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var spec connectors.ConnectorSpec
			err := connectors.Decode([]byte(tt.input), &spec)
			if tt.wantErr {
				assert.Error(t, err, "strict loading should reject %s", tt.name)
				return
			}
			require.NoError(t, err, "strict decoding should accept a known field with its declared type")
			assert.Equal(t, "spec-enforcer", spec.ID, "decoding should preserve the declared field value")
		})
	}
}

// TestSpec_PublicAPI_DecodeDocumentBound enforces the README's documented
// MaxDocumentBytes bound using the same syntactically valid JSON at each size.
func TestSpec_PublicAPI_DecodeDocumentBound(t *testing.T) {
	require.GreaterOrEqual(t, connectors.MaxDocumentBytes, 2, "the document limit should accommodate an empty JSON object")
	tests := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{name: "small document", size: 2},
		{name: "at the document limit", size: connectors.MaxDocumentBytes},
		{name: "beyond the document limit", size: connectors.MaxDocumentBytes + 1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := []byte("{}" + strings.Repeat(" ", tt.size-2))
			var document struct{}
			err := connectors.Decode(input, &document)
			if tt.wantErr {
				assert.Error(t, err, "document loading should reject input larger than MaxDocumentBytes")
				return
			}
			require.NoError(t, err, "valid JSON of size %d should fit the documented input bound", tt.size)
		})
	}
}

// SPEC_AMBIGUITY: README.md delegates declaration syntax, phases, event rules,
// and execution details to CONTRACT.md. No detailed runtime cases or exact
// numeric constant values are inferred from that delegation.
