package workflow

import "github.com/github/gh-aw/pkg/workflow/feature/lsp"

// LSPInstallPins overrides trusted built-in assets, independently of native server commands.
type LSPInstallPins = lsp.InstallPins

type lspReleasePin = lsp.ReleasePin

type lspMarksmanPin = lsp.MarksmanPin

func (data *WorkflowData) isolatedLSPImage() string {
	if pin := data.effectiveTools().LSP.Pins.Image; pin != nil {
		return "node:" + pin.Version + "@sha256:" + pin.SHA256
	}
	return isolatedLSPImage
}
