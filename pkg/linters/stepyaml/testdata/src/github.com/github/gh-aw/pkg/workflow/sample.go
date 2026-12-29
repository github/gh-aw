package workflow

import (
	"fmt"
	"strings"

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
	emit("# Generated. Example:\n      - name: Upload logs\n        uses: upload@v4\n") // want "instead of YAML: step" "instead of YAML: step"
	emit(fmt.Sprintf("%s- name: Upload logs\n%s  uses: upload@v4\n", indent, indent))   // want "instead of YAML: step" "instead of YAML: step"
	s := actions.RunStep{}
	s.Run = "cat <<EOF\n- name: example\nEOF"
	body := "cat <<EOF\n- name: example\nEOF"
	s.Run = body
	_ = s
	_ = actions.RunStep{Run: ("cat <<EOF\n- name: example\nEOF")}
	_ = actions.RunStep{Run: fmt.Sprintf("cat <<EOF\n- name: %s\nEOF", indent)}
	_ = actions.RunStep{Run: fmt.Sprint(actions.AuthoredStep(fields))}     // want "instead of YAML: AuthoredStep"
	emit("    secrets: inherit\n    with:\n")                              // want "instead of YAML: job" "instead of YAML: job"
	emit(indent + "steps:\n")                                              // want "instead of YAML: job"
	emit(indent + "env:\n")                                                // want "instead of YAML: job"
	emit(indent + "outputs:\n")                                            // want "instead of YAML: job"
	emit(fmt.Sprintf("%sneeds: build\n", indent))                          // want "instead of YAML: job"
	emit(strings.TrimPrefix("- name: Upload logs\n", "\n"))                // want "instead of YAML: step"
	_ = strings.Contains(fmt.Sprint(actions.AuthoredStep(fields)), "run:") // want "instead of YAML: AuthoredStep"
	script := "cat <<EOF\n- name: example\nEOF"
	_ = actions.RunStep{Run: script}
	mixed := "- name: mixed" // want "instead of YAML: step"
	_ = actions.RunStep{Run: mixed}
	emit(mixed)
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

func generate(lines []string, fields map[string]any) {
	var adapter jobsteps.External[[]string]
	adapter.Steps([][]string{lines})                                                 // want "instead of YAML: External.Steps"
	_ = adapter.Execution                                                            // want "instead of YAML: External.Execution"
	_ = jobsteps.RenderGeneratedStep                                                 // want "instead of YAML: map-to-step"
	_ = actions.WithAuthorText(actions.RunStep{Run: "echo ${{ github.workspace }}"}) // want "instead of YAML: WithAuthorText"
	//nolint:stepyaml
	jobsteps.Authored(fields)                    // want "actions.RunStep.*instead of YAML: Authored"
	_ = jobsteps.AuthoredSection                 // want "instead of YAML: AuthoredSection"
	_ = jobsteps.SourceStep                      // want "instead of YAML: SourceStep"
	_ = jobsteps.Indexed                         // want "instead of YAML: Indexed"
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
	_ = fmt.Errorf("invalid step:\n  - run: echo example")
	emit("on:\n  push:\n    branches: [main]")
	emit("          echo 'run: example'")
	emit("permissions: {}\n")
	_ = actions.RunStep{Run: "echo hello"}
}
