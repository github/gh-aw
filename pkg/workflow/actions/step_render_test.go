package actions

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestGeneratedStepScalarQuotes(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
		want  string
	}{
		{"env", "24", `"24"`},
		{"env", "${{ inputs.version }}", "${{ inputs.version }}"},
		{"with", "24", "'24'"},
		{"with", "3.10", "'3.10'"},
		{"with", "true", "'true'"},
		{"with", false, "false"},
		{"with", "{a,b}", `"{a,b}"`},
		{"run", `"tool" --flag`, `'"tool" --flag'`},
	} {
		node, err := stepScalar(tc.value, tc.field)
		if err != nil {
			t.Fatal(err)
		}
		got, err := yaml.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want+"\n" {
			t.Errorf("%s %v: got %q, want %q", tc.field, tc.value, got, tc.want)
		}
	}
}
