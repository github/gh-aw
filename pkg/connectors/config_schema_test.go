package connectors

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func configSchemaTrigger(schema map[string]any) Trigger {
	return Trigger{ConfigSchema: schema, Remediation: "Fix the trigger configuration."}
}

func TestTriggerValidateConfigReportsSafeViolations(t *testing.T) {
	t.Parallel()
	trigger := configSchemaTrigger(map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []any{"project"},
		"properties": map[string]any{
			"project":  map[string]any{"type": "string", "pattern": "^[A-Z]+$"},
			"severity": map[string]any{"enum": []any{"low", "high"}},
			"limit":    map[string]any{"type": "integer", "minimum": 1},
		},
	})
	violations, err := trigger.ValidateConfig(map[string]any{
		"project": "secret-token-value", "severity": "critical-secret", "limit": 0, "zeta": 1, "alpha": 2,
	})
	require.NoError(t, err)
	byKeyword := map[string]ConfigViolation{}
	for _, violation := range violations {
		byKeyword[violation.Keyword] = violation
		require.NotContains(t, violation.Message, "secret", "messages must not echo instance values")
	}
	require.Equal(t, []string{"project"}, byKeyword["pattern"].Path)
	require.Equal(t, "/properties/project/pattern", byKeyword["pattern"].SchemaPath)
	require.Contains(t, byKeyword["enum"].Message, `"low"`)
	require.Equal(t, []string{"alpha", "zeta"}, byKeyword["additionalProperties"].Properties)
	require.Contains(t, byKeyword, "minimum")

	violations, err = trigger.ValidateConfig(map[string]any{"project": "OPS", "limit": 2})
	require.NoError(t, err)
	require.Empty(t, violations)

	violations, err = Trigger{}.ValidateConfig(map[string]any{"anything": true})
	require.NoError(t, err)
	require.Nil(t, violations, "triggers without configSchema keep legacy behavior")
}

func TestTriggerValidateConfigCapsViolations(t *testing.T) {
	t.Parallel()
	properties := map[string]any{}
	value := map[string]any{}
	for index := range MaxTriggerConfigViolations + 8 {
		name := "p" + strings.Repeat("x", index)
		properties[name] = map[string]any{"type": "string"}
		value[name] = index
	}
	violations, err := configSchemaTrigger(map[string]any{"type": "object", "properties": properties}).ValidateConfig(value)
	require.NoError(t, err)
	require.Len(t, violations, MaxTriggerConfigViolations)
}

func TestTriggerValidateConfigBoundsValidationWork(t *testing.T) {
	t.Parallel()
	branches := make([]any, maxTriggerConfigBranchesPerApplicator+1)
	for index := range branches {
		branches[index] = map[string]any{"type": "string"}
	}
	_, err := configSchemaTrigger(map[string]any{"anyOf": branches}).ValidateConfig("value")
	require.ErrorContains(t, err, "applicator branch limit")

	value := any("leaf")
	for range maxTriggerConfigValueDepth + 1 {
		value = []any{value}
	}
	_, err = configSchemaTrigger(map[string]any{"type": "array"}).ValidateConfig(value)
	require.ErrorContains(t, err, "complexity limit")

	properties := map[string]any{}
	for index := range 100 {
		properties[strings.Repeat("x", index+1)] = map[string]any{"type": "string"}
	}
	valueObject := map[string]any{}
	for index := range 200 {
		valueObject[strings.Repeat("y", index+1)] = "value"
	}
	_, err = configSchemaTrigger(map[string]any{"type": "object", "properties": properties}).ValidateConfig(valueObject)
	require.ErrorContains(t, err, "work limit")
}

func TestValidateTriggerConfigDeclaration(t *testing.T) {
	t.Parallel()
	valid := configSchemaTrigger(map[string]any{"type": "object"})
	require.NoError(t, validateTriggerConfigDeclaration(valid))
	require.NoError(t, validateTriggerConfigDeclaration(Trigger{}))

	for name, schema := range map[string]map[string]any{
		"root dialect": {"$schema": "http://json-schema.org/draft-07/schema#", "type": "object"},
		"embedded dialect": {
			"$defs": map[string]any{
				"legacy": map[string]any{
					"$id":     "https://example.com/legacy",
					"$schema": "http://json-schema.org/draft-07/schema#",
				},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, err := compileTriggerConfigSchema(schema)
			require.ErrorContains(t, err, "only JSON Schema draft 2020-12")
		})
	}

	for name, tc := range map[string]struct {
		trigger Trigger
		want    string
	}{
		"remote ref":            {configSchemaTrigger(map[string]any{"$ref": "https://example.com/schema.json"}), "must be local"},
		"invalid schema":        {configSchemaTrigger(map[string]any{"type": 7}), "configSchema is invalid"},
		"remediation alone":     {Trigger{Remediation: "Fix it."}, "remediation requires configSchema"},
		"remediation expr":      {Trigger{ConfigSchema: map[string]any{}, Remediation: "Use ${{ secrets.X }}"}, "must not contain GitHub Actions expressions"},
		"remediation too large": {Trigger{ConfigSchema: map[string]any{}, Remediation: strings.Repeat("a", MaxTriggerRemediationBytes+1)}, "remediation exceeds"},
		"config alone":          {Trigger{Config: map[string]any{"a": "b"}}, "config requires configSchema"},
		"config expr":           {Trigger{ConfigSchema: map[string]any{}, Config: map[string]any{"a": "${{ inputs.a }}"}}, "literals"},
		"schema too large":      {configSchemaTrigger(map[string]any{"description": strings.Repeat("a", MaxTriggerConfigSchemaBytes)}), "exceeds"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.ErrorContains(t, validateTriggerConfigDeclaration(tc.trigger), tc.want)
		})
	}

	spec := &ConnectorSpec{Triggers: map[string]Trigger{
		"issue-created": {
			ConfigSchema: map[string]any{"type": "object"},
			Config:       map[string]any{"project": "ENG"},
		},
	}}
	require.ErrorContains(t, spec.ValidateDeclaration(), "config is compiler-generated")
}

func TestLoadSpecRejectsAuthoredTriggerConfig(t *testing.T) {
	t.Parallel()
	spec, err := LoadSpec("testdata/example.yaml")
	require.NoError(t, err)
	trigger := spec.Triggers["issue-created"]
	trigger.ConfigSchema = map[string]any{"type": "object"}
	trigger.Config = map[string]any{"project": "ENG"}
	spec.Triggers["issue-created"] = trigger
	data, err := json.Marshal(spec)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "spec.json")
	require.NoError(t, os.WriteFile(path, data, 0600))
	_, err = LoadSpec(path)
	require.ErrorContains(t, err, "config is compiler-generated")
}
