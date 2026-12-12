package workflow

import (
	"fmt"
	"os"

	"github.com/github/gh-aw/pkg/console"
	"github.com/github/gh-aw/pkg/parser"
	"github.com/github/gh-aw/pkg/workflow/feature/checkout"
)

func (c *Compiler) resolveCheckout(
	frontmatter map[string]any,
	workflowData *WorkflowData,
	importsResult *parser.ImportsResult,
) error {
	section, present := frontmatter[checkout.FieldName]
	mainCfg, err := checkout.Decode(section)
	if err != nil {
		return &frontmatterConfigError{
			field: checkout.FieldName,
			cause: fmt.Errorf("invalid checkout configuration: %w", err),
		}
	}
	// A present YAML null counts as explicit for pull_request_target auto-disable.
	mainCfg.Present = present

	var importedCfgs []checkout.Config
	if !mainCfg.Disabled {
		importedCfgs, err = decodeImportedSections(importsResult, checkout.FieldName, checkout.Decode)
		if err != nil {
			return fmt.Errorf("invalid imported checkout configuration: %w", err)
		}
	}

	resolved := checkout.Resolve(mainCfg, importedCfgs, checkout.Options{
		ContentsIsNone:        checkoutSkipDefaultFromPermissions(frontmatter["permissions"]),
		PullRequestTargetOnly: workflowData.IsPullRequestTarget,
	})

	if resolved.WarnSkipDefaultWithoutCheckouts {
		warningMsg := "permissions.contents: none skips the default workflow-repository checkout, " +
			"but no other checkout: entries are configured; the agent job will have no repository " +
			"checked out. Add a target checkout: entry, or set checkout: false to make the intent explicit."
		fmt.Fprintln(os.Stderr, console.FormatWarningMessage(warningMsg))
		c.IncrementWarningCount()
	}

	workflowData.Slices.Checkout = resolved
	// Keep WorkflowData checkout compatibility fields populated until 02b
	// switches downstream readers onto workflowData.Slices.Checkout.
	workflowData.CheckoutConfigs = resolved.Entries
	workflowData.CheckoutDisabled = resolved.Disabled
	workflowData.CheckoutExplicitlyDisabled = resolved.ExplicitlyDisabled
	workflowData.CheckoutSkipDefault = resolved.SkipDefault
	return nil
}
