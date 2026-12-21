package workflow

import (
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/contentscan"
)

// Keep the workflow API available to callers migrating to contentscan.
type SecurityFindingCategory = contentscan.SecurityFindingCategory
type SecurityFinding = contentscan.SecurityFinding

const (
	CategoryUnicodeAbuse      = contentscan.CategoryUnicodeAbuse
	CategoryHiddenContent     = contentscan.CategoryHiddenContent
	CategoryObfuscatedLinks   = contentscan.CategoryObfuscatedLinks
	CategoryHTMLAbuse         = contentscan.CategoryHTMLAbuse
	CategoryEmbeddedFiles     = contentscan.CategoryEmbeddedFiles
	CategorySocialEngineering = contentscan.CategorySocialEngineering
)

// ScanMarkdownSecurity checks a Markdown body, preserving original line numbers.
func ScanMarkdownSecurity(content string) []SecurityFinding {
	return contentscan.ScanMarkdownSecurity(content)
}

// FormatSecurityFindings formats a list of findings into a human-readable error message
// filePath: the workflow file path to include in error messages
func FormatSecurityFindings(findings []SecurityFinding, filePath string) string {
	if len(findings) == 0 {
		return ""
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Security scan found %d issue(s) in workflow markdown:\n\n", len(findings))

	// Format each finding using formatCompilerErrorWithPosition for consistency
	for _, f := range findings {
		// Render through the shared finding representation so markdown security
		// findings use the same severity vocabulary as the scanner integrations.
		compilerErr := f.ToFinding(filePath).CompilerError()

		// Create a formatted error for this finding
		findingErr := formatCompilerErrorWithPosition(
			compilerErr.Position.File,
			compilerErr.Position.Line,
			compilerErr.Position.Column,
			compilerErr.Type,
			compilerErr.Message,
			nil,
		)

		// Append the formatted error to our output
		sb.WriteString(findingErr.Error())
		sb.WriteString("\n")
	}

	sb.WriteString("\nThis workflow contains potentially malicious content and cannot be added.")
	return sb.String()
}
