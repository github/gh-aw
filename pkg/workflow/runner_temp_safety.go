package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func leadingSpaces(s string) int {
	return workflowyaml.LeadingSpaces(s)
}

func validateNoRunnerTempInExecutableBodies(yamlContent string) error {
	return workflowyaml.ValidateNoRunnerTempInExecutableBodies(yamlContent)
}

func rewriteShellActionCommands(line string) string {
	return workflowyaml.RewriteShellActionCommands(line)
}

func singleQuotedJS(s string) string {
	return workflowyaml.SingleQuotedJS(s)
}
