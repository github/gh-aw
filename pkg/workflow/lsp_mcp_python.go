package workflow

import (
	"fmt"

	"github.com/github/gh-aw/pkg/constants"
)

const (
	pythonLSPMCPDir = constants.GhAwRootDirShell + "/lsp-mcp/python"
	// This digest is for the default Pyright 1.1.399 release in lspInstallSpecs.
	pythonLSPMCPArchiveSHA512 = "ae8600a5c39412b68e736813657d39dbf730fc0679ad01a4746ff60ed535fcaca17cff82e731c396f393db8a9180f5c30e487be80bc5c2ae6ab99d5231a86aef"
)

func pythonLSPMCPInstallSteps(_ *WorkflowData) []GitHubActionStep {
	version := lspInstallSpecs["python"].NpmPackageVersions["pyright"]
	archive := "pyright-" + version + ".tgz"
	step := GitHubActionStep{
		"      - name: Install Python LSP MCP dependencies",
		"        shell: bash",
		"        run: |",
		`          mkdir -p "` + pythonLSPMCPDir + `"`,
		`          cd "` + pythonLSPMCPDir + `"`,
		fmt.Sprintf(`          npm pack --ignore-scripts --silent pyright@%s`, version),
		fmt.Sprintf(`          printf '%%s  %%s\n' %s %s | sha512sum -c -`, pythonLSPMCPArchiveSHA512, archive),
		fmt.Sprintf(`          npm install -g --prefix "%s" --offline --omit=optional --ignore-scripts --no-audit --no-fund "./%s"`, pythonLSPMCPDir, archive),
	}
	return []GitHubActionStep{appendNpmLSPInstallPolicy(step, false, true)}
}

func pythonLSPMCPMounts(_ *WorkflowData) []string {
	return []string{pythonLSPMCPDir + ":/pyright:ro"}
}
