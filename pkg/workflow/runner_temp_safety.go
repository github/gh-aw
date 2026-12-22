package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func finalizeRunnerTempSafety(yamlContent string) (string, error) {
	return workflowyaml.FinalizeRunnerTempSafety(yamlContent)
}

func leadingSpaces(s string) int {
	return workflowyaml.LeadingSpaces(s)
}

func validateNoRunnerTempInExecutableBodies(yamlContent string) error {
	return workflowyaml.ValidateNoRunnerTempInExecutableBodies(yamlContent)
}

func rewriteRunnerTempInExecutableBodies(yamlContent string) string {
	return workflowyaml.RewriteRunnerTempInExecutableBodies(yamlContent)
}

func rewriteShellActionCommands(line string) string {
	return workflowyaml.RewriteShellActionCommands(line)
}

func singleQuotedJS(s string) string {
	return workflowyaml.SingleQuotedJS(s)
}
