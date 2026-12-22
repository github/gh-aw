package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

// GenerateWorkflowHeader generates the standard header comment for generated workflow files.
// It includes an optional ASCII art logo and instructions on how to regenerate the file.
//
// Parameters:
//   - sourceFile: The source file path (e.g., ".md" file) that generated this workflow, or empty if not applicable
//   - generatedBy: Description of what generated this file (e.g., "gh-aw", "pkg/workflow/maintenance_workflow.go")
//   - customInstructions: Optional additional instructions to display after the standard regeneration instructions
//   - logo: Whether to include the ASCII art logo (defaults to true when omitted)
func GenerateWorkflowHeader(sourceFile string, generatedBy string, customInstructions string, logo ...bool) string {
	return defaultCompilerBuild().workflowHeader(sourceFile, generatedBy, customInstructions, logo...)
}

var headerAsciiLogo = workflowyaml.Logo

func (b compilerBuild) workflowHeader(sourceFile, generatedBy, customInstructions string, logo ...bool) string {
	return b.headerBuild().Header(sourceFile, generatedBy, customInstructions, logo...)
}

func (b compilerBuild) headerBuild() workflowyaml.Build {
	return workflowyaml.Build{Version: b.version, Release: b.release}
}
