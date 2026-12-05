//go:build !integration

package bom_test

import (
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
	for _, kind := range []string{"sbom", "obom"} {
		t.Run(kind, func(t *testing.T) {
			in := specInput(kind)
			state := "declared"
			if kind == "obom" {
				state = "observed"
			}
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
				assert.Equal(t, "incomplete", composition.Aggregate, "both inventory kinds should declare incomplete composition")
			}
		})
	}
}

// TestSpec_PublicAPI_ExportKind enforces the Input type's documented kind set.
func TestSpec_PublicAPI_ExportKind(t *testing.T) {
	for _, kind := range []string{"", "unsupported"} {
		t.Run("invalid kind="+kind, func(t *testing.T) {
			_, err := bom.Export(specInput(kind))
			assert.Error(t, err, "Input.Kind must be sbom or obom")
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
	for _, kind := range []string{"sbom", "obom"} {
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
		{name: "OBOM with matching evidence", kind: "obom", lock: lock, workflowHash: workflowHash, wantErr: true},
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

// TestSpec_DesignDecision_MissingLockEvidence enforces Inventory and
// determinism: an OBOM without a lock digest needs a Missing explanation and
// cannot pass binding validation.
func TestSpec_DesignDecision_MissingLockEvidence(t *testing.T) {
	tests := []struct {
		name    string
		missing []string
		wantErr bool
	}{
		{name: "unexplained missing lock", wantErr: true},
		{name: "explained missing lock", missing: []string{"Lock evidence was not supplied."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := specInput("obom")
			in.LockSHA256 = ""
			in.Missing = tt.missing
			data, err := bom.Export(in)
			if tt.wantErr {
				assert.Error(t, err, "an OBOM with no lock digest requires a missing-evidence explanation")
				return
			}
			require.NoError(t, err, "an explained missing lock should permit OBOM export")
			require.NoError(t, bom.Validate(data), "an OBOM with explained missing evidence should remain valid")
			var document struct {
				Metadata struct {
					Properties []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"properties"`
				} `json:"metadata"`
			}
			require.NoError(t, json.Unmarshal(data, &document), "the exported OBOM should decode")
			assert.Contains(t, document.Metadata.Properties, struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			}{Name: "gh-aw:missing", Value: tt.missing[0]},
				"the supplied missing-evidence explanation should be preserved")
			assert.Error(t, bom.CheckBinding(data, []byte("specified workflow lock\n"), in.WorkflowHash),
				"an OBOM without a lock digest cannot pass CheckBinding")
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
