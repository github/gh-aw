package bom

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mutateDocument(t *testing.T, data []byte, change func(map[string]any)) []byte {
	t.Helper()
	var d map[string]any
	require.NoError(t, json.Unmarshal(data, &d))
	change(d)
	result, err := json.Marshal(d)
	require.NoError(t, err)
	return result
}

func TestValidateOfficialSchema(t *testing.T) {
	valid := mustExport(t, sampleInput())
	tests := map[string]func(map[string]any){
		"wrong spec":   func(d map[string]any) { d["specVersion"] = "1.6" },
		"wrong format": func(d map[string]any) { d["bomFormat"] = "ASBOM" },
		"extra field":  func(d map[string]any) { d["invented"] = true },
		"bad component": func(d map[string]any) {
			d["components"] = []any{map[string]any{"name": "x", "type": "action"}}
		},
		"missing component type": func(d map[string]any) {
			d["components"] = []any{map[string]any{"name": "x"}}
		},
		"invalid composition": func(d map[string]any) {
			d["compositions"] = []any{map[string]any{"aggregate": "probably-complete"}}
		},
		"invalid service endpoints": func(d map[string]any) {
			d["services"] = []any{map[string]any{"name": "x", "endpoints": 42}}
		},
		"invalid SPDX license": func(d map[string]any) {
			d["components"] = []any{map[string]any{"name": "x", "type": "library", "licenses": []any{
				map[string]any{"license": map[string]any{"id": "NOT-A-REAL-LICENSE"}},
			}}}
		},
		"invalid referenced signature": func(d map[string]any) {
			d["signature"] = map[string]any{"algorithm": "invented", "value": "abc"}
		},
		"invalid crypto algorithm": func(d map[string]any) {
			d["components"] = []any{map[string]any{
				"name": "cipher", "type": "cryptographic-asset",
				"cryptoProperties": map[string]any{
					"assetType": "algorithm", "algorithmProperties": map[string]any{"algorithmFamily": "NOT-REAL"},
				},
			}}
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			require.Error(t, Validate(mutateDocument(t, valid, change)), "official schema violation accepted")
		})
	}
	for _, bad := range []string{"null", "[]", "{}", "{", string(valid) + "{}"} {
		require.Error(t, Validate([]byte(bad)), "invalid document accepted: %s", bad)
	}
	// Validation covers the full schema, not just the exporter's narrow subset.
	enriched := mutateDocument(t, valid, func(d map[string]any) {
		d["components"] = []any{map[string]any{
			"name": "licensed", "type": "library", "licenses": []any{
				map[string]any{"license": map[string]any{"id": "Apache-2.0"}},
			},
		}}
	})
	require.NoError(t, Validate(enriched))
}

func TestCheckBinding(t *testing.T) {
	in := sampleInput()
	data := mustExport(t, in)
	require.Error(t, CheckBinding(data, []byte("wrong lock"), in.WorkflowHash), "wrong lock accepted")
	require.Error(t, CheckBinding(data, []byte("lock\n"), "wrong hash"), "wrong workflow accepted")
	for _, change := range []func(map[string]any){
		func(d map[string]any) { delete(d, "metadata") },
		func(d map[string]any) {
			root := d["metadata"].(map[string]any)["component"].(map[string]any)
			delete(root, "hashes")
		},
		func(d map[string]any) {
			root := d["metadata"].(map[string]any)["component"].(map[string]any)
			root["hashes"] = append(root["hashes"].([]any), root["hashes"].([]any)...)
		},
		func(d map[string]any) {
			root := d["metadata"].(map[string]any)["component"].(map[string]any)
			delete(root, "properties")
		},
		func(d map[string]any) {
			root := d["metadata"].(map[string]any)["component"].(map[string]any)
			root["properties"] = append(root["properties"].([]any), root["properties"].([]any)...)
		},
		func(d map[string]any) {
			root := d["metadata"].(map[string]any)["component"].(map[string]any)
			root["properties"] = []any{map[string]any{"name": "gh-aw:workflow-hash", "value": in.WorkflowHash}}
		},
		func(d map[string]any) {
			root := d["metadata"].(map[string]any)["component"].(map[string]any)
			root["properties"] = []any{
				map[string]any{"name": "gh-aw:kind", "value": "obom"},
				map[string]any{"name": "gh-aw:workflow-hash", "value": in.WorkflowHash},
			}
		},
	} {
		require.Error(t, CheckBinding(mutateDocument(t, data, change), []byte("lock\n"), in.WorkflowHash), "missing or ambiguous binding accepted")
	}
	require.Error(t, CheckBinding([]byte("invalid"), nil, ""), "invalid document accepted")
}

func TestSerialNumber(t *testing.T) {
	valid := mustExport(t, sampleInput())
	for _, serial := range []string{"", "not-a-uuid", "12345678-1234-5234-8234-123456789abc"} {
		data := mutateDocument(t, valid, func(d map[string]any) {
			if serial == "" {
				delete(d, "serialNumber")
			} else {
				d["serialNumber"] = serial
			}
		})
		_, err := SerialNumber(data)
		require.Error(t, err, "missing or invalid serial accepted")
	}
}

func TestValidationErrorsDoNotEchoSecrets(t *testing.T) {
	data := `{"bomFormat":"secret-token","specVersion":"1.7","secret":"password"}`
	err := Validate([]byte(data))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret-token")
	assert.NotContains(t, err.Error(), "password")
}

func TestOfflineSchemas(t *testing.T) {
	_, err := (offlineLoader{}).Load("https://example.com/not-embedded.schema.json")
	require.Error(t, err, "external schema loading must be disabled")
	for _, path := range []string{"schema/bom-1.7.schema.json", "schema/spdx.schema.json", "schema/jsf-0.82.schema.json", "schema/cryptography-defs.schema.json"} {
		_, err := schemas.ReadFile(path)
		require.NoError(t, err, path)
	}
}

func TestExternalSchemaHintDoesNotLoadNetwork(t *testing.T) {
	data := mutateDocument(t, mustExport(t, sampleInput()), func(d map[string]any) {
		d["$schema"] = "https://example.invalid/never-fetch-this.schema.json"
	})
	assert.NoError(t, Validate(data), "document schema hints must not replace the embedded validation schema")
}
