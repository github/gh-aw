package workflow

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/github/gh-aw/pkg/constants"
	"github.com/github/gh-aw/pkg/logger"
	"github.com/github/gh-aw/pkg/workflow/maintenance"
)

// DisableDefaultActionFailureExpiryMarkersIfUnenforced disables implicit
// action-failure expiry markers in lockFiles when no maintenance workflow can
// be relied on to consume them. lockFiles must be the actual emitted lock
// file paths for the compiled workflows (not reconstructed from workflowDir),
// so that targets outside the default workflow directory are patched
// correctly. repoConfig may be nil.
//
// An explicit maintenance.action_failure_issue_expires in aw.json always
// opts a full directory compile into maintenance workflow generation (see
// IsActionFailureIssueExpiresExplicit), so this function leaves markers
// untouched whenever that is set, regardless of maintenance workflow state.
func DisableDefaultActionFailureExpiryMarkersIfUnenforced(lockFiles []string, workflowDir string, repoConfig *RepoConfig) {
	if repoConfig.IsActionFailureIssueExpiresExplicit() {
		return
	}
	if isActionFailureExpiryEnforced(workflowDir, repoConfig) {
		return
	}
	patchActionFailureExpiryMarkersInFiles(lockFiles)
}

// isActionFailureExpiryEnforced reports whether a maintenance workflow exists
// and is configured to run the close-expired-entities job that consumes the
// action-failure expiry marker. repoConfig may be nil.
func isActionFailureExpiryEnforced(workflowDir string, repoConfig *RepoConfig) bool {
	if repoConfig != nil && repoConfig.MaintenanceDisabled {
		return false
	}
	if _, err := os.Stat(filepath.Join(workflowDir, "agentics-maintenance.yml")); os.IsNotExist(err) {
		return false
	}
	if repoConfig != nil && repoConfig.Maintenance != nil && repoConfig.Maintenance.IsJobDisabled("close-expired-entities") {
		return false
	}
	return true
}

var actionFailureIssueExpiryLineRegex = regexp.MustCompile(`(?m)^(\s*GH_AW_ACTION_FAILURE_ISSUE_EXPIRES_HOURS:\s*")[1-9]\d*(")\s*$`)

// Disable markers when no maintenance workflow will enforce them.
func disableDefaultActionFailureExpiryMarkers(workflowDataList []maintenance.Input, workflowDir string) {
	var lockFiles []string
	for _, workflowData := range workflowDataList {
		if workflowData.WorkflowID == "" {
			continue
		}
		lockFiles = append(lockFiles, filepath.Join(workflowDir, workflowData.WorkflowID+".lock.yml"))
	}
	patchActionFailureExpiryMarkersInFiles(lockFiles)
}

// patchActionFailureExpiryMarkersInFiles disables the implicit action-failure
// expiry marker (see actionFailureIssueExpiryLineRegex) in each of the given
// lock files, in place. Missing files (e.g. from --no-emit compiles) are
// skipped without error.
func patchActionFailureExpiryMarkersInFiles(lockFiles []string) {
	for _, lockFile := range lockFiles {
		if lockFile == "" {
			continue
		}
		content, err := os.ReadFile(lockFile)
		if err != nil {
			// Lock file may not exist (e.g. --no-emit compiles); nothing to patch.
			continue
		}
		updated := actionFailureIssueExpiryLineRegex.ReplaceAllString(string(content), `${1}0${2}`)
		if updated == string(content) {
			continue
		}
		if err := os.WriteFile(lockFile, []byte(updated), constants.FilePermPublic); err != nil {
			maintenanceLog.Printf("Warning: failed to disable action-failure expiry marker in %s: %v", lockFile, err)
			continue
		}
		maintenanceLog.Printf("Disabled implicit action-failure expiry marker in %s (no maintenance workflow will enforce it)", lockFile)
	}
}

var maintenanceLog = logger.New("workflow:maintenance_workflow")
