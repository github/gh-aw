package workflow

import (
	"errors"
	"fmt"
	"strings"

	"github.com/github/gh-aw/pkg/workflow/feature/memory"
)

const (
	defaultDriveMemoryDir       = "/tmp/gh-aw/drive-memory"
	driveMemoryDirPrefix        = "/tmp/gh-aw/drive-memory-"
	defaultDriveMemoryMountPath = ".gh-aw-drive-memory"
	driveMemoryMountPathPrefix  = ".gh-aw-drive-memory-"
)

// DriveMemoryConfig holds configuration for drive-memory functionality.
type DriveMemoryConfig = memory.DriveConfig

// DriveMemoryEntry represents one persistent GitHub Drive.
type DriveMemoryEntry = memory.DriveEntry

func driveMemoryDirFor(id string) string {
	if id == "" || id == "default" {
		return defaultDriveMemoryDir
	}
	if !memory.IsValidCacheID(id) {
		return driveMemoryDirPrefix + memoryValidationStepID("invalid", id)
	}
	return driveMemoryDirPrefix + id
}

func driveMemoryMountPathFor(id string) string {
	if id == "" || id == "default" {
		return defaultDriveMemoryMountPath
	}
	if !memory.IsValidCacheID(id) {
		return driveMemoryMountPathPrefix + memoryValidationStepID("invalid", id)
	}
	return driveMemoryMountPathPrefix + id
}

func driveMemoryValidationStepID(id string) string {
	return memoryValidationStepID("validate_drive_memory", id)
}

func driveMemoryBaselineFilenameFor(id string) string {
	safeID := id
	if !memory.IsValidCacheID(safeID) {
		safeID = memoryValidationStepID("invalid", id)
	}
	return fmt.Sprintf("drive-memory-baseline-%s.sha256", safeID)
}

func driveMemoryBaselinePathFor(id string) string {
	return tmpSafePrefix + driveMemoryBaselineFilenameFor(id)
}

func driveHasValidationStep(drive DriveMemoryEntry) bool {
	return len(drive.AllowedExtensions) > 0 || drive.Validation != nil
}

func validateDriveMemoryRuntime(data *WorkflowData) error {
	if data == nil || data.effectiveTools().Memory.Drive == nil || len(data.effectiveTools().Memory.Drive.Drives) == 0 {
		return nil
	}
	if data.Container != "" {
		return errors.New("tools.drive-memory requires the ubuntu-latest host runner and cannot be used with a job container")
	}
	if runsOn := strings.TrimSpace(data.RunsOn); runsOn != "" && runsOn != "runs-on: ubuntu-latest" {
		return errors.New("tools.drive-memory requires runs-on: ubuntu-latest during the GitHub Drives private preview")
	}
	for jobName, rawJob := range data.Jobs {
		job, ok := rawJob.(map[string]any)
		if !ok {
			continue
		}
		restoreMemory, _ := job["restore-memory"].(bool)
		if !restoreMemory {
			continue
		}
		if container, exists := job["container"]; exists && container != nil {
			return fmt.Errorf("jobs.%s.restore-memory cannot use drive-memory with a job container", jobName)
		}
		if runsOn, exists := job["runs-on"]; exists && runsOn != "ubuntu-latest" {
			return fmt.Errorf("jobs.%s.restore-memory requires runs-on: ubuntu-latest when drive-memory is configured", jobName)
		}
	}
	return nil
}
