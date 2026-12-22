package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/github/gh-aw/pkg/workflow"
)

const (
	orgUpgradeVersionMatchStatus = "skipped: compiler version matches"
	orgUpgradeNoWorkflowsStatus  = "skipped: no workflow Markdown files"
)

func upgradeRepoMatchesVersion(preview orgRepoPreview, target string) bool {
	target = normalizeDisplayVersion(target)
	if target == "" || preview.TotalWorkflows == 0 || len(preview.CurrentVersions) == 0 ||
		preview.UnknownVersionLocks > 0 || preview.MissingWorkflowLocks > 0 || preview.NeedsVersionUpdate {
		return false
	}
	for _, version := range preview.CurrentVersions {
		if normalizeDisplayVersion(version) != target {
			return false
		}
	}
	return true
}

func extractCompilerVersionsFromWorkflowsDir(directory string) ([]string, int, error) {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, 0, err
	}
	var versions []string
	unknown := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".lock.yml") {
			continue
		}
		version, err := readCompilerVersionFromLockHeader(filepath.Join(directory, entry.Name()))
		if err != nil {
			return nil, 0, fmt.Errorf("reading %s: %w", entry.Name(), err)
		}
		if version == "" {
			unknown++
		} else {
			versions = append(versions, version)
		}
	}
	slices.Sort(versions)
	return slices.Compact(versions), unknown, nil
}

// Read the comment header from the existing checkout, without per-file API calls
// or loading the generated workflow body.
func readCompilerVersionFromLockHeader(path string) (string, error) {
	metadata, err := readLockMetadataFromHeader(path)
	if err != nil || metadata == nil {
		return "", err
	}
	return normalizeDisplayVersion(metadata.CompilerVersion), nil
}

func readLockMetadataFromHeader(path string) (metadata *workflow.LockMetadata, err error) {
	return workflow.ReadLockMetadataFromHeader(path)
}

func formatUpgradeCompilerVersions(preview orgRepoPreview) string {
	var versions []string
	for _, version := range preview.CurrentVersions {
		if normalized := normalizeDisplayVersion(version); normalized != "" {
			versions = append(versions, normalized)
		}
	}
	slices.Sort(versions)
	versions = slices.Compact(versions)
	if preview.UnknownVersionLocks > 0 {
		versions = append(versions, fmt.Sprintf("unknown (%d lock file(s))", preview.UnknownVersionLocks))
	}
	if preview.MissingWorkflowLocks > 0 {
		versions = append(versions, fmt.Sprintf("uncompiled (%d workflow(s))", preview.MissingWorkflowLocks))
	}
	if len(versions) == 0 {
		return "unknown"
	}
	return strings.Join(versions, ", ")
}
