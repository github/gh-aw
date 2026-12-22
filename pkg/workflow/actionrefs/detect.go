package actionrefs

import (
	"strings"

	"github.com/github/gh-aw/pkg/logger"
)

var actionModeLog = logger.New("workflow:action_mode")

func Detect(version string, release bool, getenv func(string) string) ActionMode {
	actionModeLog.Printf("Detecting action mode: version=%s, isRelease=%v", version, release)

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
	if release {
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
	actionModeLog.Printf("Detected dev mode (default): isRelease=%v, ref=%s", release, githubRef)
	return ActionModeDev
}
