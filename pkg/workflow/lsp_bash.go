package workflow

import (
	"crypto/sha256"
	"fmt"

	"github.com/github/gh-aw/actions/setup"
)

// Use the pinned server directly. Disable workspace scans and external tools,
// and deny Node child processes and filesystem access outside the package.
var bashLSPAnalysisArgs = []string{
	"-i", "HOME=/tmp", "PATH=/tmp",
	"BACKGROUND_ANALYSIS_MAX_FILES=0", "EXPLAINSHELL_ENDPOINT=", "SHELLCHECK_PATH=", "SHFMT_PATH=",
	"/usr/local/bin/node", "--permission", "--allow-fs-read=/tools/bash-lsp",
	"/tools/bash-lsp/node_modules/bash-language-server/out/cli.js", "start",
}

func generateBashLSPAnalysisInstallStep(stepName string) GitHubActionStep {
	return appendNpmLSPInstallPolicy(GitHubActionStep{
		"      - name: " + stepName,
		"        shell: bash",
		"        run: |",
		fmt.Sprintf(`          bash "%s/install_bash_lsp_analysis.sh" %x %x`, SetupActionDestinationShell,
			sha256.Sum256(setup.BashLSPManifest), sha256.Sum256(setup.BashLSPLock)),
	}, false, true)
}
