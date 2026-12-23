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

func TestRenderStepLeadingBlankLines(t *testing.T) {
	for _, tc := range []struct{ value, header string }{
		{"\nfirst", "|-"}, {"\n\nfirst\n", "|"}, {"\n first", "|2-"},
	} {
		step := RunStep{Run: "echo ok"}
		step.SetEnv("TEXT", Literal(tc.value))
		step.Run = "echo '|2'\necho done\n"
		fields, err := LowerStep(step, "", &Workflow{})
		if err != nil {
			t.Fatal(err)
		}
		text, err := RenderStep(step, fields)
		if err != nil {
			t.Fatal(err)
		}
		var decoded []struct {
			Env map[string]string
			Run string
		}
		if err := yaml.Unmarshal([]byte(text), &decoded); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, "TEXT: "+tc.header+"\n") || decoded[0].Env["TEXT"] != tc.value || decoded[0].Run != step.Run {
			t.Errorf("bad block layout or value for %q: %s", tc.value, text)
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
		{"with", "24", `"24"`},
		{"with", "3.10", `"3.10"`},
		{"with", "true", `"true"`},
		{"with", false, "false"},
		{"with", "{a,b}", `"{a,b}"`},
		{"run", `"tool" --flag`, `"\"tool\" --flag"`},
	} {
		node, err := stepScalar(tc.value, tc.field == "env")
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

func TestStepQuoteEscapes(t *testing.T) {
	for _, value := range []string{"\x00\a\b\t\n\v\f\r\x1b\x1f\x7f", "\u0085\u2028\u2029\U000e0001", `C:\bin\"quoted"`, "🔒"} {
		step := RunStep{Run: "echo ok"}
		step.SetEnv("LABEL", Literal(value))
		fields, err := LowerStep(step, "", &Workflow{})
		if err != nil {
			t.Fatal(err)
		}
		text, err := RenderStep(step, fields)
		if err != nil {
			t.Fatal(err)
		}
		var steps []struct{ Env map[string]string }
		if err := yaml.Unmarshal([]byte(text), &steps); err != nil {
			t.Fatal(err)
		}
		if got := steps[0].Env["LABEL"]; got != value {
			t.Errorf("decoded %q as %q", value, got)
		}
	}
}
