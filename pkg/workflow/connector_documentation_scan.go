package workflow

import (
	"slices"

	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/contentscan"
)

func scanImportedMarkdownSecurity(content string) []contentscan.SecurityFinding {
	promptContent := parser.RemoveConnectorDocumentation(content)
	findings := contentscan.ScanMarkdownSecurity(promptContent)
	if promptContent == content {
		return findings
	}
	// Omitted documentation is never prompt input, but retain all source
	// security checks within it as well.
	for _, finding := range contentscan.ScanMarkdownSecurity(content) {
		if !slices.Contains(findings, finding) {
			findings = append(findings, finding)
		}
	}
	return findings
}
