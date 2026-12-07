//go:build !integration

package bom_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/github/gh-aw/pkg/bom"
)

// TestSpec_PublicAPI_LockHash enforces Public API: lowercase SHA-256 of the
// exact supplied bytes, including any trailing newline.
func TestSpec_PublicAPI_LockHash(t *testing.T) {
	tests := []struct {
		name string
		lock []byte
		want string
	}{
		{name: "empty", lock: []byte{}, want: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{name: "text", lock: []byte("abc"), want: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{name: "trailing newline", lock: []byte("abc\n"), want: "edeaaff3f1774ad2888673770c6d64097e391bc362d7d6fb34982ddf0efd18cb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, bom.LockHash(tt.lock), "LockHash should hash the exact lock bytes")
		})
	}
}

// TestSpec_PublicAPI_Export enforces Public API and Inventory and determinism:
// supplied components and services produce deterministic, valid CycloneDX 1.7.
func TestSpec_PublicAPI_Export(t *testing.T) {
	for _, kind := range []string{"sbom"} {
		t.Run(kind, func(t *testing.T) {
			in := specInput(kind)
			state := "declared"
			in.Entries = []bom.Entry{
				{Type: "library", Name: "specified-library", State: state, Kind: kind},
				{
					Type: "service", Name: "specified-service", Version: "1.2.3",
					State: state, Kind: kind,
					Endpoints: []string{"https://service.example/api/resource?view=compact#section"},
				},
			}
			first, err := bom.Export(in)
			require.NoError(t, err, "the supplied %s evidence should export", kind)
			second, err := bom.Export(in)
			require.NoError(t, err, "exporting identical %s evidence should succeed again", kind)
			assert.Equal(t, first, second, "identical inventory evidence should produce identical bytes")
			require.NoError(t, bom.Validate(first), "Export should produce schema-valid CycloneDX 1.7")

			var document struct {
				SpecVersion string `json:"specVersion"`
				Components  []struct {
					Name    string `json:"name"`
					Version string `json:"version"`
					Ref     string `json:"bom-ref"`
				} `json:"components"`
				Services []struct {
					Name      string   `json:"name"`
					Version   string   `json:"version"`
					Ref       string   `json:"bom-ref"`
					Endpoints []string `json:"endpoints"`
				} `json:"services"`
				Compositions []struct {
					Aggregate string `json:"aggregate"`
				} `json:"compositions"`
			}
			require.NoError(t, json.Unmarshal(first, &document), "exported inventory should decode as JSON")
			assert.Equal(t, "1.7", document.SpecVersion, "the exported schema version should be 1.7")
			require.Len(t, document.Components, 1, "only the supplied component should be inventoried")
			assert.Equal(t, "specified-library", document.Components[0].Name, "the supplied component name should be retained")
			assert.Empty(t, document.Components[0].Version, "an unspecified component version should not be inferred")
			assert.NotEmpty(t, document.Components[0].Ref, "the supplied component should have a content reference")
			require.Len(t, document.Services, 1, "only the supplied service should be inventoried")
			assert.Equal(t, "specified-service", document.Services[0].Name, "the supplied service name should be retained")
			assert.Equal(t, "1.2.3", document.Services[0].Version, "the supplied service version should be retained")
			assert.NotEmpty(t, document.Services[0].Ref, "the supplied service should have a content reference")
			assert.Equal(t, []string{"https://service.example"}, document.Services[0].Endpoints,
				"service endpoints should omit paths, queries, and fragments")
			require.NotEmpty(t, document.Compositions, "inventory composition should be represented")
			for _, composition := range document.Compositions {
				assert.Equal(t, "incomplete", composition.Aggregate, "SBOM inventories should declare incomplete composition")
			}
		})
	}
}

// TestSpec_PublicAPI_ExportKind enforces the Input type's documented kind set.
func TestSpec_PublicAPI_ExportKind(t *testing.T) {
	for _, kind := range []string{"", "unsupported", "obom"} {
		t.Run("invalid kind="+kind, func(t *testing.T) {
			_, err := bom.Export(specInput(kind))
			assert.Error(t, err, "CycloneDX export must be SBOM only")
		})
	}
}

// TestSpec_PublicAPI_Validate enforces Public API: exactly one schema-valid
// JSON document with specVersion 1.7 is required.
func TestSpec_PublicAPI_Validate(t *testing.T) {
	valid, err := bom.Export(specInput("sbom"))
	require.NoError(t, err, "the validation fixture should export")
	var document map[string]any
	require.NoError(t, json.Unmarshal(valid, &document), "the validation fixture should decode")
	document["specVersion"] = "1.6"
	older, err := json.Marshal(document)
	require.NoError(t, err, "the older-version fixture should encode")
	tests := []struct {
		name    string
		data    []byte
		wantErr bool
	}{
		{name: "exported inventory", data: valid},
		{name: "malformed JSON", data: []byte("{"), wantErr: true},
		{name: "missing schema fields", data: []byte("{}"), wantErr: true},
		{name: "older spec version", data: older, wantErr: true},
		{name: "multiple JSON documents", data: append(append([]byte{}, valid...), valid...), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := bom.Validate(tt.data)
			if tt.wantErr {
				assert.Error(t, err, "Validate should reject %s", tt.name)
				return
			}
			require.NoError(t, err, "Validate should accept the exported inventory")
		})
	}
}

// TestSpec_PublicAPI_SerialNumber enforces the documented validated,
// deterministic UUID v5 serial without prescribing its namespace or value.
func TestSpec_PublicAPI_SerialNumber(t *testing.T) {
	for _, kind := range []string{"sbom"} {
		t.Run(kind, func(t *testing.T) {
			data, err := bom.Export(specInput(kind))
			require.NoError(t, err, "the serial-number fixture should export")
			serial, err := bom.SerialNumber(data)
			require.NoError(t, err, "SerialNumber should accept exported inventory")
			assert.Regexp(t, `^urn:uuid:[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
				serial, "the serial should be a canonical UUID v5 URN")
			var document struct {
				Serial string `json:"serialNumber"`
			}
			require.NoError(t, json.Unmarshal(data, &document), "the serial-number fixture should decode")
			assert.Equal(t, document.Serial, serial, "SerialNumber should return the document serial")
			repeated, err := bom.Export(specInput(kind))
			require.NoError(t, err, "identical evidence should export again")
			repeatedSerial, err := bom.SerialNumber(repeated)
			require.NoError(t, err, "the repeated serial should validate")
			assert.Equal(t, serial, repeatedSerial, "identical evidence should have a deterministic serial")
		})
	}
	t.Run("invalid document", func(t *testing.T) {
		_, err := bom.SerialNumber([]byte("{}"))
		assert.Error(t, err, "SerialNumber should validate its input before returning a serial")
	})
}

// TestSpec_PublicAPI_CheckBinding enforces the Public API binding contract for
// exact lock bytes, the supplied workflow hash, and rejection of OBOMs.
func TestSpec_PublicAPI_CheckBinding(t *testing.T) {
	lock := []byte("specified workflow lock\n")
	workflowHash := strings.Repeat("a", 64)
	tests := []struct {
		name         string
		kind         string
		lock         []byte
		workflowHash string
		wantErr      bool
	}{
		{name: "matching SBOM", kind: "sbom", lock: lock, workflowHash: workflowHash},
		{name: "different lock bytes", kind: "sbom", lock: []byte("specified workflow lock"), workflowHash: workflowHash, wantErr: true},
		{name: "different workflow hash", kind: "sbom", lock: lock, workflowHash: strings.Repeat("b", 64), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := bom.Export(specInput(tt.kind))
			require.NoError(t, err, "the binding fixture should export")
			err = bom.CheckBinding(data, tt.lock, tt.workflowHash)
			if tt.wantErr {
				assert.Error(t, err, "CheckBinding should reject %s", tt.name)
				return
			}
			require.NoError(t, err, "CheckBinding should accept matching SBOM evidence")
		})
	}
}

func specInput(kind string) bom.Input {
	return bom.Input{
		Name:            "specified-workflow",
		Kind:            kind,
		LockSHA256:      bom.LockHash([]byte("specified workflow lock\n")),
		WorkflowHash:    strings.Repeat("a", 64),
		CompilerVersion: "v1.0.0",
		RunID:           "123",
	}
}

// SPEC_AMBIGUITY: The README does not define equivalence for reordered evidence,
// the reference encoding, UUID namespace, or exact error messages. Tests enforce
// identical-input determinism without prescribing these details.

// TestSpec_PublicAPI_AgBOMDigest enforces Public API / Functions: RFC 8785
// canonical JSON is hashed with SHA-256. The linked ACS document schema
// specifies lowercase hexadecimal digests for document seals.
func TestSpec_PublicAPI_AgBOMDigest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		input     string
		canonical string
	}{
		{
			name:      "object member ordering and whitespace",
			input:     ` { "z": 2, "a": 1 } `,
			canonical: `{"a":1,"z":2}`,
		},
		{
			name:      "nested members retain array order",
			input:     `{"items":[{"z":true,"a":null},3,2,1]}`,
			canonical: `{"items":[{"a":null,"z":true},3,2,1]}`,
		},
		{
			name:      "equivalent numeric spellings",
			input:     `{"small":0.0000010,"count":1.00,"negativeZero":-0}`,
			canonical: `{"count":1,"negativeZero":0,"small":0.000001}`,
		},
		{
			name:      "equivalent JSON string escapes",
			input:     `{"text":"\u0061\/b","label":"caf\u00e9"}`,
			canonical: `{"label":"café","text":"a/b"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := bom.AgBOMDigest(json.RawMessage(tt.input))
			require.NoError(t, err, "AgBOMDigest should accept the JSON object for %s", tt.name)
			want := sha256.Sum256([]byte(tt.canonical))
			assert.Equal(t, hex.EncodeToString(want[:]), got,
				"AgBOMDigest should hash the RFC 8785 canonical bytes for %s", tt.name)
		})
	}
}

// TestSpec_PublicAPI_ExportAgBOM enforces the README's seal-and-validate
// contract using documents constructed from its linked ACS schemas.
func TestSpec_PublicAPI_ExportAgBOM(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		canonical string
	}{
		{
			name:      "empty supplied inventory",
			canonical: `{"agbom_version":"0.1.0","agent":{"agent_id":"spec-agent"},"components":[]}`,
		},
		{
			name:      "caller supplied component order",
			canonical: `{"agbom_version":"0.1.0","agent":{"agent_id":"spec-agent"},"components":[{"id":"z","knowledge_source_fields":{"source_type":"other"},"name":"Z inventory","type":"knowledge_source"},{"id":"a","knowledge_source_fields":{"source_type":"other"},"name":"A inventory","type":"knowledge_source"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var document map[string]any
			require.NoError(t, json.Unmarshal([]byte(tt.canonical), &document), "the schema-derived input should decode")
			components, err := json.Marshal(document["components"])
			require.NoError(t, err, "the caller supplied component array should encode")

			data, err := bom.ExportAgBOM(document)
			require.NoError(t, err, "ExportAgBOM should seal the schema-valid %s", tt.name)
			require.NoError(t, bom.ValidateAgBOM(data), "ExportAgBOM output should pass native ACS validation")
			var sealed struct {
				Hash       string          `json:"agbom_hash"`
				Components json.RawMessage `json:"components"`
			}
			require.NoError(t, json.Unmarshal(data, &sealed), "the sealed ACS document should decode")
			want := sha256.Sum256([]byte(tt.canonical))
			assert.Equal(t, hex.EncodeToString(want[:]), sealed.Hash,
				"the document seal should hash the canonical object with agbom_hash removed")
			assert.JSONEq(t, string(components), string(sealed.Components),
				"export should preserve the caller supplied component inventory and array order")
		})
	}
	t.Run("schema invalid input", func(t *testing.T) {
		t.Parallel()
		_, err := bom.ExportAgBOM(map[string]any{"agbom_version": "0.1.0"})
		assert.Error(t, err, "ExportAgBOM should reject documents missing schema-required agent and components")
	})
}

// TestSpec_PublicAPI_ValidateAgBOM enforces schema validation and optional
// document-hash verification documented in Public API / Functions. The linked
// ACS document schema supplies the wire shape and hash calculation.
func TestSpec_PublicAPI_ValidateAgBOM(t *testing.T) {
	t.Parallel()
	const canonical = `{"agbom_version":"0.1.0","agent":{"agent_id":"spec-agent"},"components":[]}`
	digest := sha256.Sum256([]byte(canonical))
	hash := hex.EncodeToString(digest[:])
	sealed := `{"agbom_hash":"` + hash + `",` + canonical[1:]
	tests := []struct {
		name    string
		data    string
		wantErr bool
	}{
		{name: "schema valid without optional hash", data: canonical},
		{name: "independently sealed document", data: sealed},
		{name: "schema valid mutation invalidates seal", data: strings.Replace(sealed, "spec-agent", "changed-agent", 1), wantErr: true},
		{name: "incorrect document hash", data: strings.Replace(sealed, hash, strings.Repeat("0", 64), 1), wantErr: true},
		{name: "missing required agent identifier", data: `{"agbom_version":"0.1.0","agent":{},"components":[]}`, wantErr: true},
		{name: "missing required component inventory", data: `{"agbom_version":"0.1.0","agent":{"agent_id":"spec-agent"}}`, wantErr: true},
		{name: "malformed JSON", data: "{", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := bom.ValidateAgBOM([]byte(tt.data))
			if tt.wantErr {
				assert.Error(t, err, "ValidateAgBOM should reject %s", tt.name)
				return
			}
			require.NoError(t, err, "ValidateAgBOM should accept %s", tt.name)
		})
	}
}
