package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/actions"
	"github.com/github/gh-aw/pkg/workflow/jobsteps"
)

type GitHubActionStep []string
type legacy = GitHubActionStep
type raw = actions.RawStep
type compilation struct{}

func (*compilation) renderStepFromMap(map[string]any) {}

func emit(string) {}

func ConvertStepToYAML(map[string]any)           {}
func convertStepToYAML(map[string]any, []string) {}

func fragments(indent string, fields map[string]any) {
	emit(indent + "needs: build\n") // want "instead of YAML: job"
	emit(indent + "services:\n")    // want "instead of YAML: job"
	ConvertStepToYAML(fields)       // want "instead of YAML: map-to-step"
	convert := convertStepToYAML    // want "instead of YAML: map-to-step"
	convert(fields, nil)
	var step raw
	step.Fields = fields // want "instead of YAML: RawStep"
	ptr := new(actions.RawStep)
	ptr.Fields = fields // want "instead of YAML: RawStep"
	_ = actions.RunStep{Run: "cat <<EOF\n- name: example\nEOF"}
}

func duplicate() {
	emit("- name: Upload logs")
	emit("- name: Upload logs") // want "instead of YAML: step"
}

func generate(lines []string, fields map[string]any) {
	render := new(compilation).renderStepFromMap // want "instead of YAML: renderStepFromMap"
	render(fields)
	//nolint:stepyaml
	emit("      - na" + "me: Generated")                         // want "instead of YAML: step"
	emit("    runs-on: linux\n    steps:\n        run: echo ok") // want "instead of YAML: job" "instead of YAML: job" "instead of YAML: step"
	_ = legacy(lines)                                            // want "instead of YAML: GitHubActionStep"
	_ = legacy{lines[0]}                                         // want "instead of YAML: GitHubActionStep"
	_ = raw{Fields: fields}                                      // want "instead of YAML: RawStep"
	alias := actions.AuthoredStep                                // want "instead of YAML: AuthoredStep"
	_ = alias(fields)
	jobsteps.LegacyText(lines, nil) // want "instead of YAML: LegacyText"
	emit("on:\n  push:\n    branches: [main]")
	emit("          echo 'run: example'")
	emit("permissions: {}\n")
	_ = actions.RunStep{Run: "echo hello"}
}
