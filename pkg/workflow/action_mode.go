package workflow

import (
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/actionrefs"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var actionModeLog = logger.New("workflow:action_mode")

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
	actionModeLog.Printf("Detecting action mode: version=%s, isRelease=%v", b.version, b.release)

	// Check for explicit override via environment variable
	if envMode := getenv("GH_AW_ACTION_MODE"); envMode != "" {
		mode := ActionMode(envMode)
		if mode.IsValid() {
			actionModeLog.Printf("Using action mode from environment override: %s", mode)
			return mode
		}
		actionModeLog.Printf("Invalid action mode in environment: %s, falling back to auto-detection", envMode)
	}

	// Check if this binary was built as a release using the release flag
	// This flag is set at build time via -X linker flag and does not rely on version string heuristics
	if b.release {
		actionModeLog.Printf("Detected action mode from build flag (isReleaseBuild=true)")
		return ActionModeAction
	}

	// Check GitHub Actions context for additional hints
	githubRef := getenv("GITHUB_REF")
	githubEventName := getenv("GITHUB_EVENT_NAME")
	actionModeLog.Printf("GitHub context: ref=%s, event=%s", githubRef, githubEventName)

	// Conditions that return ActionModeAction from GitHub Actions context:
	// 1. Running on a release branch (refs/heads/release*)
	// 2. Running on a release tag (refs/tags/*)
	// 3. Running on a release event
	if strings.HasPrefix(githubRef, "refs/heads/release") ||
		strings.HasPrefix(githubRef, "refs/tags/") ||
		githubEventName == "release" {
		actionModeLog.Printf("Detected action mode from GitHub context: ref=%s, event=%s", githubRef, githubEventName)
		return ActionModeAction
	}

	// Default to dev mode for all other cases:
	// 1. Running on a PR (refs/pull/*)
	// 2. Running locally (no GITHUB_REF)
	// 3. Running on any other branch (including main)
	// 4. Non-release builds (isReleaseBuild=false)
	actionModeLog.Printf("Detected dev mode (default): isRelease=%v, ref=%s", b.release, githubRef)
	return ActionModeDev
}
