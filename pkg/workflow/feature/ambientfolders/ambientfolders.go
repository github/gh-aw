// Package ambientfolders owns decoding, import merging, path normalization,
// and validation for top-level ambient-folders settings.
package ambientfolders

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var folderPattern = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// Config holds normalized workspace-relative folder paths configured under
// top-level ambient-folders. Its zero value means no ambient folders are configured.
type Config struct {
	Folders []string
}

// Decode decodes, validates, normalizes, and deduplicates an ambient-folders
// frontmatter section. A nil or empty list returns the zero Config.
func Decode(section any) (Config, error) {
	if section == nil {
		return Config{}, nil
	}
	var raw []string
	switch values := section.(type) {
	case []any:
		raw = make([]string, 0, len(values))
		for _, value := range values {
			folder, ok := value.(string)
			if !ok {
				return Config{}, errors.New("ambient-folders entry has an unsupported type, expected a string folder path. Example: ambient-folders: [docs, src/lib]")
			}
			raw = append(raw, folder)
		}
	case []string:
		raw = values
	default:
		return Config{}, errors.New("ambient-folders has an unsupported type, expected an array of folder path strings. Example: ambient-folders: [docs, src/lib]")
	}
	normalized, err := normalizeFolders(raw)
	if err != nil {
		return Config{}, err
	}
	return Config{Folders: normalized}, nil
}

// Resolve merges imported ambient folders first (in import order) followed by
// the main workflow's ambient folders, normalizing, validating, and
// deduplicating while preserving first-seen order.
func Resolve(main Config, imports []Config) (Config, error) {
	total := len(main.Folders)
	for _, imp := range imports {
		total += len(imp.Folders)
	}
	if total == 0 {
		return Config{}, nil
	}
	merged := make([]string, 0, total)
	for _, imp := range imports {
		merged = append(merged, imp.Folders...)
	}
	merged = append(merged, main.Folders...)
	normalized, err := normalizeFolders(merged)
	if err != nil {
		return Config{}, err
	}
	return Config{Folders: normalized}, nil
}

func normalizeFolders(folders []string) ([]string, error) {
	if len(folders) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(folders))
	normalized := make([]string, 0, len(folders))
	for _, folder := range folders {
		value := strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
		if value == "" {
			return nil, errors.New("ambient-folders entry is empty, expected a non-empty relative folder path. Example: ambient-folders: [docs, src/lib]")
		}
		clean := filepath.ToSlash(filepath.Clean(value))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(value) || strings.HasPrefix(value, "/") {
			return nil, fmt.Errorf("ambient-folders entry %q is not a relative path within the repository, expected a relative folder path without '..' or a leading '/'. Example: ambient-folders: [docs, src/lib]", folder)
		}
		if !folderPattern.MatchString(clean) {
			return nil, fmt.Errorf("ambient-folders entry %q contains unsupported characters, expected only letters, digits, '.', '_', '-', and '/'. Example: ambient-folders: [docs, src/lib]", folder)
		}
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = struct{}{}
		normalized = append(normalized, clean)
	}
	return normalized, nil
}
