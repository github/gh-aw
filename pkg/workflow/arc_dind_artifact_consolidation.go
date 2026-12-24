package workflow

import (
	"fmt"
	"path"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/workflow/actions"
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
func generateArcDindArtifactConsolidationStep(extraCopies ...arcDindArtifactCopy) actions.RunStep {
	arcDindLog.Print("Generating ARC/DinD artifact consolidation step")
	// Merge /tmp/gh-aw/ into ${RUNNER_TEMP}/gh-aw/ without clobbering existing
	// files (firewall logs already there). /tmp/gh-aw is agent-writable, so the
	// copy never follows symlinks, never replaces existing files, and never adds
	// files to the trusted actions directory that later host steps load.
	var script strings.Builder
	script.WriteString(fmt.Sprintf("# Consolidate %s into %s for single-root artifact upload\n", constants.TmpGhAwDirSlash, constants.GhAwRootDirShell))
	script.WriteString(fmt.Sprintf("bash %q tree --no-clobber --exclude actions %s %q || true\n", safeCopyScriptPath, constants.TmpGhAwDir, constants.GhAwRootDirShell))
	for _, copy := range extraCopies {
		source := path.Join(constants.GhAwRootDirShell, copy.sourcePath)
		target := path.Join(constants.GhAwRootDirShell, copy.targetPath)
		tmpTarget := path.Join(constants.TmpGhAwDir, copy.targetPath)
		script.WriteString(fmt.Sprintf("bash %q file %q %q || true\n", safeCopyScriptPath, source, target))
		script.WriteString(fmt.Sprintf("bash %q file %q %q || true\n", safeCopyScriptPath, source, tmpTarget))
	}
	step := actions.RunStep{Shell: "bash", Run: script.String()}
	step.Name = "Consolidate artifacts for ARC/DinD"
	step.If = actions.Context("always()")
	return step
}
