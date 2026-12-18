package cli

import (
	"encoding/json"
	"fmt"

	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow"
)

// UpdateProjectVersion replaces the old requirement without enforcing it first.
func UpdateProjectVersion(constraint string) error {
	root, err := gitutil.FindGitRoot()
	if err != nil {
		return fmt.Errorf("cannot update %s: %w", workflow.RepoConfigFileName, err)
	}
	if constraint == "current" {
		constraint = semverutil.NormalizeGitDescribeSemver(GetVersion())
	}
	if !semverutil.IsValid(GetVersion()) {
		return fmt.Errorf("cannot update gh_aw_version with unversioned build %q. Install a versioned gh aw release", GetVersion())
	}
	if err := workflow.CheckCompilerVersion(constraint); err != nil {
		return err
	}
	content, err := json.Marshal(map[string]string{"gh_aw_version": constraint})
	if err != nil {
		return fmt.Errorf("cannot encode gh_aw_version: %w", err)
	}
	return mergeProjectFile(root, "--update-gh-aw-version", content, nil)
}

// SetVersionInfo sets version information for the workflow package.
func SetVersionInfo(v string) {
	workflow.SetVersion(v)
}

// GetVersion returns the current version.
func GetVersion() string {
	return workflow.GetVersion()
}
