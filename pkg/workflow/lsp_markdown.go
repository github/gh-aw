package workflow

import "github.com/github/gh-aw/pkg/constants"

const (
	markdownLSPVersion = "2026-02-08"
	markdownLSPBinDir  = constants.GhAwRootDirShell + "/engine-cli/markdown-lsp/bin"
)

func generateMarkdownLSPInstallStep(name string, isolated bool) GitHubActionStep {
	binDir := markdownLSPBinDir
	if isolated {
		binDir = lspAnalysisDir + "/bin"
	}
	return GitHubActionStep{
		"      - name: " + name,
		"        shell: bash --noprofile --norc -eo pipefail {0}",
		"        timeout-minutes: 3",
		"        env:",
		"          BASH_ENV: ''",
		"        run: |",
		`          set -euo pipefail`,
		`          platform="$(uname -s):$(uname -m)"`,
		`          case "$platform" in`,
		`            Linux:x86_64) asset=marksman-linux-x64; digest=be5098e8213219269c47fc0d916a66fa31ce0602ec967475c722260aabf26087 ;;`,
		`            Linux:aarch64|Linux:arm64) asset=marksman-linux-arm64; digest=db8e124527f7f8048e3e6c91821b9c52ef173d92c01e47d221bf1337afd962fb ;;`,
		`            Darwin:x86_64|Darwin:arm64) asset=marksman-macos; digest=6a801c17b5ac0dba69787c5282b3b3bd416e66c96253fae098d311c6bbd1833b ;;`,
		`            *) echo "Unsupported platform for the pinned Markdown LSP: $platform" >&2; exit 1 ;;`,
		`          esac`,
		`          download="$(mktemp)"`,
		`          trap 'rm -f "$download"' EXIT`,
		`          curl --disable --proto '=https' --proto-redir '=https' -fsSL --max-time 120 \`,
		`            "https://github.com/artempyanykh/marksman/releases/download/` + markdownLSPVersion + `/$asset" -o "$download"`,
		`          if [[ "$platform" == Darwin:* ]]; then`,
		`            actual="$(shasum -a 256 "$download")"`,
		`          else`,
		`            actual="$(sha256sum "$download")"`,
		`          fi`,
		`          if [[ "${actual%% *}" != "$digest" ]]; then`,
		`            echo "Trusted SHA256 verification failed for Marksman; refusing installation" >&2`,
		`            exit 1`,
		`          fi`,
		`          mkdir -p "` + binDir + `"`,
		`          install -m 0755 "$download" "` + binDir + `/marksman"`,
	}
}

func prependMarkdownLSPPath(data *WorkflowData, command string) string {
	if _, ok := NewLSPManager(data.LSP).servers["markdown"]; ok {
		return `export PATH="` + markdownLSPBinDir + `:$PATH" && ` + command
	}
	return command
}
