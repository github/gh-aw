package workflow

import (
	"os"
	"strings"

	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/compilerenv"
)

var actionModeLog = logger.New("workflow:action_mode")

// ActionMode defines how JavaScript is embedded in workflow steps
type ActionMode string

const (
	// ActionModeDev references custom actions using local paths (development mode, default)
	ActionModeDev ActionMode = "dev"

	// ActionModeRelease references custom actions using SHA-pinned remote paths (release mode)
	ActionModeRelease ActionMode = "release"

	// ActionModeScript runs setup.sh script from checked-out .github folder instead of using action steps
	ActionModeScript ActionMode = "script"

	// ActionModeAction references custom actions from the github/gh-aw-actions repository using the same release version
	ActionModeAction ActionMode = "action"
)

// String returns the string representation of the action mode
func (m ActionMode) String() string {
	return string(m)
}

// IsValid checks if the action mode is valid
func (m ActionMode) IsValid() bool {
	return m == ActionModeDev || m == ActionModeRelease || m == ActionModeScript || m == ActionModeAction
}

// IsDev returns true if the action mode is development mode
func (m ActionMode) IsDev() bool {
	return m == ActionModeDev
}

// IsRelease returns true if the action mode is release mode
func (m ActionMode) IsRelease() bool {
	return m == ActionModeRelease
}

// IsScript returns true if the action mode is script mode
func (m ActionMode) IsScript() bool {
	return m == ActionModeScript
}

// IsAction returns true if the action mode is action mode (uses github/gh-aw-actions repo)
func (m ActionMode) IsAction() bool {
	return m == ActionModeAction
}

// UsesExternalActions returns true (always true since inline mode was removed)
func (m ActionMode) UsesExternalActions() bool {
	return true
}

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

// GetActionModeFromWorkflowData extracts the ActionMode from WorkflowData, defaulting to dev mode if nil
func GetActionModeFromWorkflowData(workflowData *WorkflowData) ActionMode {
	if workflowData != nil {
		return workflowData.ActionMode
	}
	return ActionModeDev
}
