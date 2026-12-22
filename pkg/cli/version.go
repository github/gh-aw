package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/github/gh-aw/pkg/fileutil"
	"github.com/github/gh-aw/pkg/gitutil"
	"github.com/github/gh-aw/pkg/semverutil"
	"github.com/github/gh-aw/pkg/workflow"
	"github.com/github/gh-aw/pkg/workflow/repoconfig"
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

func updateUpgradeProjectVersion(version string) error {
	root, err := gitutil.FindGitRoot()
	if err != nil {
		return nil // No repository configuration outside a Git checkout.
	}
	path, content, err := upgradeProjectVersionFile(root, version)
	if err != nil || content == nil {
		return err
	}
	if err := writeFileAtomically(path, content); err != nil {
		return fmt.Errorf("updating %s: %w", workflow.RepoConfigFileName, err)
	}
	return nil
}

func upgradeProjectVersionFile(root, version string) (string, []byte, error) {
	version = semverutil.NormalizeGitDescribeSemver(version)
	if !semverutil.IsValid(version) {
		return "", nil, nil
	}
	path := filepath.Join(root, workflow.RepoConfigFileName)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("inspecting %s: %w", workflow.RepoConfigFileName, err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s must be a regular file", workflow.RepoConfigFileName)
	}
	if err := fileutil.ValidatePathWithinBase(root, path); err != nil {
		return "", nil, fmt.Errorf("validating %s: %w", workflow.RepoConfigFileName, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, fmt.Errorf("reading %s: %w", workflow.RepoConfigFileName, err)
	}
	var settings map[string]any
	if err := decodeProjectJSON(data, &settings); err != nil {
		return "", nil, fmt.Errorf("reading %s: %w", workflow.RepoConfigFileName, err)
	}
	value, configured := settings["gh_aw_version"]
	_, legacy := settings["compiler_version"]
	if !configured && !legacy {
		return "", nil, nil
	}
	constraint, _ := value.(string)
	if configured {
		if err := repoconfig.CheckCompilerVersion(constraint, nil); err != nil {
			return "", nil, err
		}
	}
	if repoconfig.CheckCompilerVersion(constraint, &version) == nil {
		if !legacy {
			return "", nil, nil
		}
	} else {
		settings["gh_aw_version"] = version
	}
	delete(settings, "compiler_version") // Migrate to the key recognized by the current schema.
	content, err := encodeProjectJSON(settings)
	if err != nil {
		return "", nil, err
	}
	if _, err := repoconfig.Parse(content); err != nil {
		return "", nil, fmt.Errorf("updating %s: %w", workflow.RepoConfigFileName, err)
	}
	return path, content, nil
}

// SetVersionInfo sets version information for the workflow package.
func SetVersionInfo(v string) {
	workflow.SetVersion(v)
}

// GetVersion returns the current version.
func GetVersion() string {
	return workflow.GetVersion()
}
