package memory

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/github/gh-aw/pkg/constants"
)

// DefaultDriveDiskSize is the suggested drive size when creating a new drive.
const DefaultDriveDiskSize = "100M"

// driveDiskSizePattern matches the disk sizes accepted by the GitHub Drives
// checkout action: a number with an optional K, M, G, or T suffix (e.g. "100M").
var driveDiskSizePattern = regexp.MustCompile(`^[0-9]+[KMGT]?$`)

// DriveConfig holds configuration for tools.drive-memory.
type DriveConfig struct {
	Drives []DriveEntry `yaml:"drives,omitempty"`
}

// DriveEntry represents one persistent GitHub Drive.
type DriveEntry struct {
	ID                string            `yaml:"id"`
	DriveName         string            `yaml:"drive-name,omitempty"`
	Description       string            `yaml:"description,omitempty"`
	DiskSize          string            `yaml:"disk-size,omitempty"`
	Prefetch          bool              `yaml:"prefetch,omitempty"`
	RestoreOnly       bool              `yaml:"restore-only,omitempty"`
	AllowedExtensions []string          `yaml:"allowed-extensions,omitempty"`
	Validation        *ValidationConfig `yaml:"validation,omitempty"`
}

// DefaultDriveEntries returns the single default drive-memory entry.
func DefaultDriveEntries() []DriveEntry {
	return []DriveEntry{{
		ID:                "default",
		DriveName:         "default",
		AllowedExtensions: constants.DefaultAllowedMemoryExtensions,
	}}
}

func normalizeDriveDiskSize(diskSize string) string {
	return strings.ToUpper(strings.TrimSpace(diskSize))
}

func decodeDrive(raw any) (*DriveConfig, error) {
	config := &DriveConfig{}
	if raw == nil {
		config.Drives = DefaultDriveEntries()
		return config, nil
	}
	if enabled, ok := raw.(bool); ok {
		if enabled {
			config.Drives = DefaultDriveEntries()
		}
		return config, nil
	}
	if values, ok := raw.([]any); ok {
		entries, err := parseDriveEntries(values)
		if err != nil {
			return nil, err
		}
		config.Drives = entries
		return config, nil
	}
	if rawMap, ok := raw.(map[string]any); ok {
		entry, err := parseDriveEntry(rawMap, "default")
		if err != nil {
			return nil, err
		}
		config.Drives = []DriveEntry{entry}
		return config, nil
	}
	return nil, nil
}

func parseDriveEntries(values []any) ([]DriveEntry, error) {
	entries := make([]DriveEntry, 0, len(values))
	ids := make(map[string]struct{}, len(values))
	for _, value := range values {
		raw, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("tools.drive-memory array entries must be objects")
		}
		entry, err := parseDriveEntry(raw, "default")
		if err != nil {
			return nil, err
		}
		if _, exists := ids[entry.ID]; exists {
			return nil, fmt.Errorf("duplicate drive-memory id %q: each drive must have a unique id", entry.ID)
		}
		ids[entry.ID] = struct{}{}
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseDriveEntry(raw map[string]any, defaultID string) (DriveEntry, error) {
	entry := DriveEntry{
		ID:        defaultID,
		DriveName: defaultID,
	}
	if id, ok := raw["id"].(string); ok {
		if !IsValidCacheID(id) {
			return entry, fmt.Errorf("invalid drive-memory id %q: must contain only letters, digits, underscores, or hyphens (1-64 characters)", id)
		}
		entry.ID = id
		entry.DriveName = id
	}
	if driveName, ok := raw["drive-name"].(string); ok && driveName != "" {
		if !IsValidCacheID(driveName) {
			return entry, fmt.Errorf("invalid drive-memory drive-name %q: must contain only letters, digits, underscores, or hyphens (1-64 characters)", driveName)
		}
		entry.DriveName = driveName
	}
	if description, ok := raw["description"].(string); ok {
		entry.Description = description
	}
	if diskSize, ok := raw["disk-size"].(string); ok {
		diskSize = normalizeDriveDiskSize(diskSize)
		if diskSize != "" && !driveDiskSizePattern.MatchString(diskSize) {
			return entry, fmt.Errorf("invalid drive-memory disk-size %q: must be a number with an optional K, M, G, or T suffix (e.g. %q)", diskSize, DefaultDriveDiskSize)
		}
		entry.DiskSize = diskSize
	}
	if prefetch, ok := raw["prefetch"].(bool); ok {
		entry.Prefetch = prefetch
	}
	if restoreOnly, ok := raw["restore-only"].(bool); ok {
		entry.RestoreOnly = restoreOnly
	}
	allowedExtensions, err := ParseAllowedExtensions(raw)
	if err != nil {
		return entry, err
	}
	entry.AllowedExtensions = allowedExtensions
	validation, err := ParseValidationConfig(raw, "tools.drive-memory.validation")
	if err != nil {
		return entry, err
	}
	entry.Validation = validation
	if len(entry.AllowedExtensions) == 0 {
		entry.AllowedExtensions = constants.DefaultAllowedMemoryExtensions
	}
	if err := ValidateSchemaTargets(entry.Validation, entry.AllowedExtensions, nil, "tools.drive-memory.validation"); err != nil {
		return entry, err
	}
	return entry, nil
}
