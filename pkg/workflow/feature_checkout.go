package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/diagnostics"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func resolveCheckout(
	report *diagnostics.Reporter,
	frontmatter map[string]any,
	targetOnly bool,
	importsResult *parser.ImportsResult,
) (checkout.Resolved, error) {
	mainCfg, err := decodeSection(frontmatter, checkout.FieldName, checkout.Decode)
	if err != nil {
		return checkout.Resolved{}, &frontmatterConfigError{
			field: checkout.FieldName,
			cause: fmt.Errorf("invalid checkout configuration: %w", err),
		}
	}

	var importedCfgs []checkout.Config
	if !mainCfg.Disabled {
		importedCfgs, err = decodeImportedSections(importsResult, checkout.FieldName, checkout.Decode)
		if err != nil {
			return checkout.Resolved{}, fmt.Errorf("invalid imported checkout configuration: %w", err)
		}
	}

	resolved := checkout.Resolve(mainCfg, importedCfgs, checkout.Options{
		ContentsIsNone:        permissions.NewParserFromValue(frontmatter["permissions"]).ContentsIsNone(),
		PullRequestTargetOnly: targetOnly,
	})

	if resolved.WarnSkipDefaultWithoutCheckouts {
		warningMsg := "permissions.contents: none skips the default workflow-repository checkout, " +
			"but no other checkout: entries are configured; the agent job will have no repository " +
			"checked out. Add a target checkout: entry, or set checkout: false to make the intent explicit."
		report.Warning(console.FormatWarningMessage(warningMsg))
	}

	return resolved, nil
}
