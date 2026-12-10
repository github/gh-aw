package connectors

import (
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

func TestValidateTriggerConfigDeclaration(t *testing.T) {
	t.Parallel()
	valid := configSchemaTrigger(map[string]any{"type": "object"})
	require.NoError(t, validateTriggerConfigDeclaration(valid))
	require.NoError(t, validateTriggerConfigDeclaration(Trigger{}))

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
}
