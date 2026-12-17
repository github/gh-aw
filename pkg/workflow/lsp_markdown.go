package workflow

import "github.com/github/gh-aw/pkg/constants"

const (
	markdownLSPVersion = "2026-02-08"
	markdownLSPBinDir  = constants.GhAwRootDirShell + "/engine-cli/markdown-lsp/bin"
)

func generateMarkdownLSPInstallStep(name string, isolated bool, pin *lspMarksmanPin) GitHubActionStep {
	binDir := markdownLSPBinDir
	if isolated {
		binDir = lspAnalysisDir + "/bin"
	}
	return generateMarksmanInstallStep(name, binDir, pin)
}

// generateMarksmanInstallStep downloads the pinned Marksman release into binDir after a per-platform SHA-256 check.
func generateMarksmanInstallStep(name, binDir string, pin *lspMarksmanPin) GitHubActionStep {
	version := markdownLSPVersion
	digests := map[string]string{
		"linux-x64":   "be5098e8213219269c47fc0d916a66fa31ce0602ec967475c722260aabf26087",
		"linux-arm64": "db8e124527f7f8048e3e6c91821b9c52ef173d92c01e47d221bf1337afd962fb",
		"macos":       "6a801c17b5ac0dba69787c5282b3b3bd416e66c96253fae098d311c6bbd1833b",
	}
	if pin != nil {
		version, digests = pin.Version, pin.SHA256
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
		`            Linux:x86_64) asset=marksman-linux-x64; digest=` + digests["linux-x64"] + ` ;;`,
		`            Linux:aarch64|Linux:arm64) asset=marksman-linux-arm64; digest=` + digests["linux-arm64"] + ` ;;`,
		`            Darwin:x86_64|Darwin:arm64) asset=marksman-macos; digest=` + digests["macos"] + ` ;;`,
		`            *) echo "Unsupported platform for the pinned Markdown LSP: $platform" >&2; exit 1 ;;`,
		`          esac`,
		`          if [[ -z "$digest" ]]; then echo "No Marksman SHA256 pin for $platform" >&2; exit 1; fi`,
		`          download="$(mktemp)"`,
		`          trap 'rm -f "$download"' EXIT`,
		`          curl --disable --proto '=https' --proto-redir '=https' -fsSL --max-time 120 \`,
		`            "https://github.com/artempyanykh/marksman/releases/download/` + version + `/$asset" -o "$download"`,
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

func prependMarkdownLSPPath(data *EngineRun, command string) string {
	if _, ok := NewLSPManager(data.EffectiveTools().LSP.AgentServers).servers["markdown"]; ok {
		return `export PATH="` + markdownLSPBinDir + `:$PATH" && ` + command
	}
	return command
}
