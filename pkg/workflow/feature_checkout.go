package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
	"github.com/github/gh-aw/pkg/workflow/permissions"
)

func (c *Compiler) resolveCheckout(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	mainCfg, err := decodeSection(frontmatter, checkout.FieldName, checkout.Decode)
	if err != nil {
		return &frontmatterConfigError{
			field: checkout.FieldName,
			cause: fmt.Errorf("invalid checkout configuration: %w", err),
		}
	}

	var importedCfgs []checkout.Config
	if !mainCfg.Disabled {
		importedCfgs, err = decodeImportedSections(importsResult, checkout.FieldName, checkout.Decode)
		if err != nil {
			return fmt.Errorf("invalid imported checkout configuration: %w", err)
		}
	}

	resolved := checkout.Resolve(mainCfg, importedCfgs, checkout.Options{
		ContentsIsNone:        permissions.NewParserFromValue(frontmatter["permissions"]).ContentsIsNone(),
		PullRequestTargetOnly: workflowData.Triggers.PullRequestTargetOnly(),
	})

	if resolved.WarnSkipDefaultWithoutCheckouts {
		warningMsg := "permissions.contents: none skips the default workflow-repository checkout, " +
			"but no other checkout: entries are configured; the agent job will have no repository " +
			"checked out. Add a target checkout: entry, or set checkout: false to make the intent explicit."
		c.emitCountedWarning(console.FormatWarningMessage(warningMsg))
	}

	workflowData.Checkout = resolved
	return nil
}
