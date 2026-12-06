package workflow

import "github.com/github/gh-aw/pkg/constants"

const (
	rustLSPDir     = constants.GhAwRootDirShell + "/lsp-mcp/rust"
	rustLSPVersion = "2026-11-30"
	// GitHub release asset digest, verified against rust-lang/rust-analyzer tag
	// ba291236b586462d48adc87b4744e1499f68212b.
	rustLSPSHA256 = "15adb90cfe2abc96b96806de31f644e3230cc47e632c3da9af1912d0f53f1ba7"
)

// generateRustLSPInstallStep provisions only the trusted standalone server, not a Rust toolchain.
func generateRustLSPInstallStep() GitHubActionStep {
	return GitHubActionStep{
		"      - name: Install pinned read-only Rust LSP",
		"        shell: bash --noprofile --norc -eo pipefail {0}",
		"        env:",
		"          BASH_ENV: ''",
		`        run: bash "` + SetupActionDestinationShell + `/install_rust_lsp.sh" ` + rustLSPVersion + " " + rustLSPSHA256,
		"        timeout-minutes: 5",
	}
}
