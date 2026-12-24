package workflow

import (
	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
)

const (
	rustLSPDir     = constants.GhAwRootDirShell + "/lsp-mcp/rust"
	rustLSPVersion = "2026-11-30"
	// GitHub release asset digest, verified against rust-lang/rust-analyzer tag
	// ba291236b586462d48adc87b4744e1499f68212b.
	rustLSPSHA256 = "15adb90cfe2abc96b96806de31f644e3230cc47e632c3da9af1912d0f53f1ba7"
)

// generateRustLSPInstallStep provisions only the trusted standalone server, not a Rust toolchain.
func generateRustLSPInstallStep() actions.RunStep {
	return pinnedLSPInstall("Install pinned read-only Rust LSP", `bash "`+SetupActionDestinationShell+`/install_rust_lsp.sh" `+rustLSPVersion+" "+rustLSPSHA256, 5)
}
