package workflow

import (
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// safeCopyScriptPath is the symlink-safe copy helper deployed by the setup
// action. Host steps must use it instead of cp whenever the source or the
// destination is writable by the agent.
const safeCopyScriptPath = constants.GhAwRootDirShell + "/actions/safe_copy.sh"

type arcDindArtifactCopy struct {
	sourcePath string
	targetPath string
}

// generateArcDindArtifactConsolidationStep emits a workflow step that copies files
// from /tmp/gh-aw/ to ${{ runner.temp }}/gh-aw/ and stages extra files from shared
// paths so the artifact upload has a single root directory.
func (c *compilerInputs) generateArcDindArtifactConsolidationStep(yaml *strings.Builder, extraCopies ...arcDindArtifactCopy) {
	arcDindLog.Print("Generating ARC/DinD artifact consolidation step")
	yaml.WriteString("      - name: Consolidate artifacts for ARC/DinD\n")
	yaml.WriteString("        if: always()\n")
	yaml.WriteString("        shell: bash\n")
	yaml.WriteString("        run: |\n")
	// Merge /tmp/gh-aw/ into ${RUNNER_TEMP}/gh-aw/ without clobbering existing
	// files (firewall logs already there). /tmp/gh-aw is agent-writable, so the
	// copy never follows symlinks, never replaces existing files, and never adds
	// files to the trusted actions directory that later host steps load.
	writeArcDindArtifactLine(yaml, "          # Consolidate %s into %s for single-root artifact upload\n", constants.TmpGhAwDirSlash, constants.GhAwRootDirShell)
	writeArcDindArtifactLine(yaml, "          bash %q tree --no-clobber --exclude actions %s %q || true\n", safeCopyScriptPath, constants.TmpGhAwDir, constants.GhAwRootDirShell)
	for _, copy := range extraCopies {
		source := path.Join(constants.GhAwRootDirShell, copy.sourcePath)
		target := path.Join(constants.GhAwRootDirShell, copy.targetPath)
		tmpTarget := path.Join(constants.TmpGhAwDir, copy.targetPath)
		writeArcDindArtifactLine(yaml, "          bash %q file %q %q || true\n", safeCopyScriptPath, source, target)
		writeArcDindArtifactLine(yaml, "          bash %q file %q %q || true\n", safeCopyScriptPath, source, tmpTarget)
	}
}

func writeArcDindArtifactLine(yaml *strings.Builder, format string, args ...any) {
	if _, err := fmt.Fprintf(yaml, format, args...); err != nil {
		arcDindLog.Printf("Failed to write ARC/DinD artifact line: %v", err)
	}
}
