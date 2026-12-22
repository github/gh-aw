package workflow

import (
	"os"

	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

type ActionMode = actionrefs.ActionMode

const (
	ActionModeDev     = actionrefs.ActionModeDev
	ActionModeRelease = actionrefs.ActionModeRelease
	ActionModeScript  = actionrefs.ActionModeScript
	ActionModeAction  = actionrefs.ActionModeAction
)

// DetectActionMode determines the appropriate action mode based on the release flag.
// Returns ActionModeAction if this binary was built as a release (controlled by the
// isReleaseBuild flag set via -X linker flag at build time), or when running in a
// GitHub Actions release context (release tags, release branches, or release events).
// Returns ActionModeDev for all other cases (PRs, feature branches, local development).
// Can be overridden with GH_AW_ACTION_MODE environment variable.
// The version parameter is kept for backward compatibility but is no longer used for detection.
func DetectActionMode(version string) ActionMode {
	return detectActionMode(version, os.Getenv)
}

// detectActionMode is the testable core of DetectActionMode. It accepts an explicit
// compilerenv.EnvGetter so callers can provide env values without relying on process env.
func detectActionMode(version string, getenv compilerenv.EnvGetter) ActionMode {
	return compilerBuild{version: version, release: IsRelease()}.detectActionMode(getenv)
}

func (b compilerBuild) detectActionMode(getenv compilerenv.EnvGetter) ActionMode {
	return actionrefs.Detect(b.version, b.release, getenv)
}
