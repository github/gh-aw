//go:build !integration

package actions

import (
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestRenderStepScannerCommentRequiresPin(t *testing.T) {
	for _, ref := range []string{"v1", strings.Repeat("g", 40), strings.Repeat("a", 40) + " # v1"} {
		fields := map[string]any{"name": "Setup", "uses": "astral-sh/setup-uv@" + ref}
		text, err := RenderStep(AuthoredStep(fields), fields)
		if err != nil || strings.Contains(text, "zizmor: ignore") != strings.Contains(ref, " # v1") {
			t.Fatalf("rendering %s: %q, error %v", ref, text, err)
		}
	}
}

func TestRenderStepAuthoredBooleanCondition(t *testing.T) {
	fields := map[string]any{"if": false, "run": "echo skipped"}
	text, err := RenderStep(AuthoredStep(fields), fields)
	if err != nil || !strings.Contains(text, "if: false") {
		t.Fatalf("rendered %q, error %v", text, err)
	}
}

func TestRenderStepMatchesFormattedEnvironment(t *testing.T) {
	for _, value := range []string{"Security Review Agent 🔒", `C:\temp\file`, `say "hello"`, `literal \U0001F512 and "🔒"`} {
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
		if want := "      - name: Test\n        env:\n          LABEL: " + strconv.Quote(value) + "\n        run: echo ok\n"; got != want {
			t.Errorf("value %q: got %q, want %q", value, got, want)
		}
	}
}

func TestRenderStepAuthorScriptBlock(t *testing.T) {
	step := WithAuthorText(RunStep{Run: "echo '${{ github.ref }}'\n    \necho 📦\n"})
	fields, err := LowerStep(step, "", &Workflow{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := RenderStep(step, fields)
	if err != nil {
		t.Fatal(err)
	}
	var decoded []struct{ Run string }
	if err := yaml.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "run: |\n") || decoded[0].Run != step.Run {
		t.Fatalf("expected a literal script preserving whitespace, got %q", got)
	}
}

func TestRenderStepBlockEnvironment(t *testing.T) {
	step := RunStep{Run: "echo ok"}
	step.Name = "Prompt"
	step.SeparateLeadingBlocks = true
	step.SetBlockEnv("NOTES", "\nnotice\n")
	step.SetBlockEnv("STATUS", "📦\nready")
	step.SetBlockEnv("INDENTED", "\n  indented\n\n")
	fields, err := LowerStep(step, "", &Workflow{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := RenderStep(step, fields)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "NOTES: |\n\n            notice\n\n          STATUS: |-\n            📦\n            ready\n") {
		t.Fatalf("unexpected block layout:\n%s", got)
	}
	var decoded []struct{ Env map[string]string }
	if err := yaml.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatal(err)
	}
	for key, want := range fields["env"].(map[string]any) {
		if decoded[0].Env[key] != want {
			t.Errorf("%s: got %q, want %q", key, decoded[0].Env[key], want)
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
		{"env", "first\nsecond", `"first\nsecond"`},
		{"env", "${{ inputs.version }}", "${{ inputs.version }}"},
		{"with", "24", `"24"`},
		{"with", "3.10", `"3.10"`},
		{"with", "yes", `"yes"`},
		{"with", "1:20", `"1:20"`},
		{"with", "a #2", `"a #2"`},
		{"with", "a: b", `"a: b"`},
		{"with", "?", `"?"`},
		{"with", "a\u0085b", `"a\u0085b"`},
		{"with", "a\u2028b", `"a\u2028b"`},
		{"with", "a\u2029b", `"a\u2029b"`},
		{"with", "", `""`},
		{"with", "true", `"true"`},
		{"with", false, "false"},
		{"with", "{a,b}", `"{a,b}"`},
		{"run", `"tool" --flag`, `"\"tool\" --flag"`},
		{"run", "check https://example.org/#docs", "check https://example.org/#docs"},
		{"run", `rm -f -- "$file"`, `rm -f -- "$file"`},
		{"run", `echo -- a: b`, `"echo -- a: b"`},
		{"run", `- command`, `"- command"`},
	} {
		fields := map[string]any{tc.field: tc.value}
		if tc.field != "run" {
			fields[tc.field] = map[string]any{"key": tc.value}
		}
		got, err := RenderStep(RunStep{Run: "echo ok"}, fields)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(got, ": "+tc.want+"\n") {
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
