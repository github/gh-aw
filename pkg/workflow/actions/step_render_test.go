package actions

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestRenderStepMatchesFormattedEnvironment(t *testing.T) {
	const header = "name: test\njobs:\n  test:\n    steps:\n"
	for _, value := range []string{"Security Review Agent 🔒", `C:\temp\file`, `say "hello"`, `literal \U0001F512 and "🔒"`} {
		formatted, err := FormatStepSections(header + "      - name: Test\n        env:\n          LABEL: " + value + "\n        run: echo ok\n")
		if err != nil {
			t.Fatal(err)
		}
		step := RunStep{Run: "echo ok"}
		step.Name = "Test"
		step.SetEnv("LABEL", Literal(value))
		fields, err := LowerStep(step, "", &Workflow{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := RenderStep(step, fields)
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.TrimPrefix(formatted, header); got != want {
			t.Errorf("value %q: got %q, want %q", value, got, want)
		}
	}
}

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
