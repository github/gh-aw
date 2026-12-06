package cli

import (
	"errors"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/codemod"
)

var lspCodemodLog = logger.New("cli:codemod_lsp")

func getLSPToToolsCodemod() Codemod {
	return Codemod{
		ID:           "lsp-to-tools-lsp",
		Name:         "Move top-level lsp under tools.lsp.servers",
		Description:  "Moves legacy language server definitions to tools.lsp.servers and preserves agent access.",
		IntroducedIn: "1.5.0",
		Apply: func(content string, frontmatter map[string]any) (string, bool, error) {
			if _, exists := frontmatter["lsp"]; !exists {
				return content, false, nil
			}
			return codemod.Apply(content, func(f *codemod.Frontmatter) error {
				legacyPath := []string{"lsp"}
				legacy, exists := f.Lookup(legacyPath...)
				if !exists {
					return nil
				}
				if _, ok := legacy.(map[string]any); !ok {
					return errors.New("cannot migrate top-level lsp: expected a language server mapping")
				}
				if _, exists := f.Lookup("tools", "lsp"); exists {
					return errors.New("cannot migrate top-level lsp alongside tools.lsp; move the legacy server definitions to tools.lsp.servers manually")
				}
				lspCodemodLog.Print("Migrating top-level LSP server definitions")
				if err := f.Move(legacyPath, []string{"tools", "lsp", "servers"}); err != nil {
					return err
				}
				return f.Set([]string{"tools", "lsp", "agent"}, true)
			})
		},
	}
}
