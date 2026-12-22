package actionrefs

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
