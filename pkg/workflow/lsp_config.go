package workflow

import (
	"errors"

	"github.com/github/gh-aw/pkg/workflow/feature/lsp"
)

// LSPToolConfig configures language servers and their consumers under tools.lsp.
type LSPToolConfig = lsp.ToolConfig

// LSPStructuralDiffConfig enables structural diffs and configures evidence collection.
type LSPStructuralDiffConfig = lsp.StructuralDiffConfig

func resolveWorkflowLSP(frontmatter map[string]any, tools map[string]any) (lsp.Resolved, error) {
	rawLegacy, legacy := frontmatter[lsp.FieldName]
	rawTools, configured := tools[lsp.FieldName]
	cfg, err := lsp.Decode(lsp.Section{
		Legacy:    rawLegacy,
		HasLegacy: legacy,
		Tools:     rawTools,
		HasTools:  configured,
	})
	if err != nil {
		return lsp.Resolved{}, wrapLSPValidationError(err)
	}
	resolved, err := lsp.Resolve(cfg)
	if err != nil {
		return lsp.Resolved{}, wrapLSPValidationError(err)
	}
	return resolved, nil
}

func wrapLSPValidationError(err error) error {
	var ve *lsp.ValidationError
	if errors.As(err, &ve) {
		return NewValidationError(ve.Field, ve.Value, ve.Reason, ve.Suggestion)
	}
	return err
}
