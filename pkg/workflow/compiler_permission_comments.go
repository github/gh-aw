package workflow

import (
	"github.com/github/gh-aw/pkg/workflow/workflowyaml"
)

func documentPermissionComments(content, frontmatter string) (string, error) {
	return workflowyaml.DocumentPermissionComments(content, frontmatter)
}

func formatWorkflow(content, frontmatter string) (string, error) {
	return workflowyaml.FormatWorkflow(content, frontmatter)
}
