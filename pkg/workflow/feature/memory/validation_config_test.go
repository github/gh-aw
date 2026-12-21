package memory_test

import (
	"encoding/json"
	"testing"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseMemoryAllowedExtensions(t *testing.T) {
	tests := []struct {
		name    string
		config  map[string]any
		want    []string
		wantErr string
	}{
		{name: "missing", config: map[string]any{}},
		{name: "not a list", config: map[string]any{"allowed-extensions": ".json"}},
		{name: "valid and non-string entries", config: map[string]any{"allowed-extensions": []any{".json", 1, ".MD"}}, want: []string{".json", ".MD"}},
		{name: "invalid extension", config: map[string]any{"allowed-extensions": []any{".json", "txt"}}, wantErr: `invalid allowed-extension "txt"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := memory.ParseAllowedExtensions(test.config)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}
}

func TestParseMemoryValidationTimeoutMinutesRejectsFractionalValues(t *testing.T) {
	_, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"script":          "true",
			"timeout-minutes": 1.9,
		},
	}, "tools.cache-memory.validation")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be an integer number of minutes")
}

func TestParseMemoryValidationConfigWithJSONSchemas(t *testing.T) {
	config, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"json-schemas": []any{
				map[string]any{
					"file":   "state.json",
					"format": "json",
					"schema": map[string]any{
						"type":                 "object",
						"required":             []any{"version"},
						"additionalProperties": false,
						"properties": map[string]any{
							"version": map[string]any{"enum": []any{1, true, nil}},
						},
					},
				},
			},
		},
	}, "tools.repo-memory.validation")

	require.NoError(t, err)
	require.NotNil(t, config)
	require.Len(t, config.JSONSchemas, 1)
	assert.Equal(t, "state.json", config.JSONSchemas[0].File)
	assert.Equal(t, "json", config.JSONSchemas[0].Format)
	assert.Equal(t, 1, config.TimeoutMinutes)
}

func TestParseMemoryJSONSchemasRejectsInvalidDeclarations(t *testing.T) {
	valid := func(file, format string, schema map[string]any) map[string]any {
		return map[string]any{"file": file, "format": format, "schema": schema}
	}
	tests := []struct {
		name    string
		entries []any
		want    string
	}{
		{name: "empty declaration list", entries: []any{}, want: "non-empty list"},
		{name: "absolute path", entries: []any{valid("/state.json", "json", map[string]any{})}, want: "relative file path"},
		{name: "traversal path", entries: []any{valid("../state.json", "json", map[string]any{})}, want: "relative file path"},
		{name: "unsupported wildcard", entries: []any{valid("state?.json", "json", map[string]any{})}, want: "relative file path"},
		{name: "invalid format", entries: []any{valid("state.json", "yaml", map[string]any{})}, want: "format"},
		{name: "empty format", entries: []any{valid("state.json", "", map[string]any{})}, want: "format"},
		{name: "null format", entries: []any{map[string]any{"file": "state.json", "format": nil, "schema": map[string]any{}}}, want: "format"},
		{name: "unknown entry field", entries: []any{map[string]any{"file": "state.json", "format": "json", "schema": map[string]any{}, "optional": true}}, want: "unknown property"},
		{name: "unsupported keyword", entries: []any{valid("state.json", "json", map[string]any{"type": "string", "format": "date-time"})}, want: "unsupported schema keyword"},
		{name: "inexact integer enum", entries: []any{valid("state.json", "json", map[string]any{"enum": []any{uint64(9007199254740992)}})}, want: "exactly representable"},
		{name: "duplicate file", entries: []any{valid("state.json", "json", map[string]any{}), valid("state.json", "json", map[string]any{})}, want: "duplicate file target"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := memory.ParseValidationConfig(map[string]any{
				"validation": map[string]any{"json-schemas": test.entries},
			}, "tools.cache-memory.validation")
			require.Error(t, err)
			assert.Contains(t, err.Error(), test.want)
		})
	}
}

func TestParseMemoryJSONSchemasAcceptsWildcards(t *testing.T) {
	config, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"json-schemas": []any{
				map[string]any{"file": "events/**/*.jsonl", "format": "jsonl", "schema": map[string]any{"type": "object"}},
			},
		},
	}, "tools.repo-memory.validation")

	require.NoError(t, err)
	require.Len(t, config.JSONSchemas, 1)
	assert.Equal(t, "events/**/*.jsonl", config.JSONSchemas[0].File)
}

func TestParseMemoryJSONSchemasAcceptsInferredFormats(t *testing.T) {
	for _, file := range []string{"state.json", "events.jsonl", "events/**/*.json*"} {
		t.Run(file, func(t *testing.T) {
			cfg, err := memory.ParseValidationConfig(map[string]any{
				"validation": map[string]any{
					"json-schemas": []any{
						map[string]any{"file": file, "schema": map[string]any{"type": "object"}},
					},
				},
			}, "validation")
			require.NoError(t, err)
			schemas := cfg.JSONSchemas
			require.Len(t, schemas, 1)
			assert.Empty(t, schemas[0].Format)
			encoded, err := json.Marshal(schemas)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), `"format"`)
		})
	}
}

func TestParseMemoryJSONSchemasAcceptsOmittedFile(t *testing.T) {
	cfg, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"json-schemas": []any{
				map[string]any{"schema": map[string]any{"type": "object"}},
			},
		},
	}, "validation")
	require.NoError(t, err)
	schemas := cfg.JSONSchemas
	require.Len(t, schemas, 1)
	assert.Empty(t, schemas[0].File)
	assert.Empty(t, schemas[0].Format)
	encoded, err := json.Marshal(schemas)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"file"`)

	_, err = memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"json-schemas": []any{
				map[string]any{"format": "json", "schema": map[string]any{"type": "object"}},
			},
		},
	}, "validation")
	require.ErrorContains(t, err, "format cannot be set when file is omitted")

	_, err = memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"json-schemas": []any{
				map[string]any{"schema": map[string]any{"type": "object"}},
				map[string]any{"schema": map[string]any{"type": "object"}},
			},
		},
	}, "validation")
	require.ErrorContains(t, err, "duplicate file target")
}

func TestParseMemoryValidationConfigRejectsUnknownFieldsAndMissingValidation(t *testing.T) {
	_, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{"script": "true", "unknown": true},
	}, "tools.drive-memory.validation")
	require.ErrorContains(t, err, "unknown property")

	_, err = memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{"timeout-minutes": 1},
	}, "tools.drive-memory.validation")
	require.ErrorContains(t, err, "script or a non-empty json-schemas list")
}

func TestValidateMemorySchemaTargetsHonorsFilePolicies(t *testing.T) {
	config := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: "data/state.json", Format: "json", Schema: map[string]any{}}}}
	require.NoError(t, memory.ValidateSchemaTargets(config, []string{".JSON"}, []string{"data/**"}, "tools.repo-memory.validation"))
	require.ErrorContains(t, memory.ValidateSchemaTargets(config, []string{".md"}, nil, "tools.repo-memory.validation"), "allowed-extensions")
	require.ErrorContains(t, memory.ValidateSchemaTargets(config, nil, []string{"*.json"}, "tools.repo-memory.validation"), "file-glob")

	globConfig := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: "data/**/*.json", Format: "json", Schema: map[string]any{}}}}
	require.NoError(t, memory.ValidateSchemaTargets(globConfig, []string{".json"}, []string{"data/**"}, "tools.repo-memory.validation"))

	allJSONConfig := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{Schema: map[string]any{}}}}
	require.NoError(t, memory.ValidateSchemaTargets(allJSONConfig, []string{".json", ".jsonl"}, []string{"data/**"}, "tools.repo-memory.validation"))
}

func TestMemorySchemaFileMatchesGlob(t *testing.T) {
	for _, file := range []string{"state.json", "nested/state.json", "nested/deep/state.json"} {
		cfg := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: file, Schema: map[string]any{}}}}
		require.NoError(t, memory.ValidateSchemaTargets(cfg, nil, []string{"**/*.json"}, "validation"), file)
	}
	cfg := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: "state.jsonl", Schema: map[string]any{}}}}
	require.ErrorContains(t, memory.ValidateSchemaTargets(cfg, nil, []string{"**/*.json"}, "validation"), "file-glob")

	// A ** glued to a name is not a whole segment, so it keeps requiring the "/".
	glued := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: "eventsfoo.json", Schema: map[string]any{}}}}
	require.ErrorContains(t, memory.ValidateSchemaTargets(glued, nil, []string{"events**/*.json"}, "validation"), "file-glob")
	nested := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: "events/a/state.json", Schema: map[string]any{}}}}
	require.NoError(t, memory.ValidateSchemaTargets(nested, nil, []string{"events**/*.json"}, "validation"))

	// Non-ASCII literals survive the byte-wise escaping.
	unicode := &memory.ValidationConfig{JSONSchemas: []memory.JSONSchemaConfig{{File: "données/état.json", Schema: map[string]any{}}}}
	require.NoError(t, memory.ValidateSchemaTargets(unicode, nil, []string{"données/**/état.json"}, "validation"))
	require.ErrorContains(t, memory.ValidateSchemaTargets(unicode, nil, []string{"donnees/**/*.json"}, "validation"), "file-glob")
}

func TestParseMemoryValidationTimeoutMinutesRejectsOutOfRangeFloat(t *testing.T) {
	_, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"script":          "true",
			"timeout-minutes": 6.0,
		},
	}, "tools.cache-memory.validation")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be between 1 and 5 minutes")
}

func TestParseMemoryValidationConfigRejectsTimeout(t *testing.T) {
	_, err := memory.ParseValidationConfig(map[string]any{
		"validation": map[string]any{
			"script":  "console.log('validate')",
			"timeout": 2,
		},
	}, "tools.cache-memory.validation")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "has been renamed to tools.cache-memory.validation.timeout-minutes")
}
